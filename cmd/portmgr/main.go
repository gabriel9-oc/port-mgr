package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"

	"port-mgr/internal/docker"
	"port-mgr/internal/model"
	"port-mgr/internal/normalize"
	"port-mgr/internal/proc"
	"port-mgr/internal/ss"
)

type candidate struct {
	Protocol          string
	BindAddress       string
	Port              int
	PID               int
	ProcessName       string
	SocketInode       int64
	DockerCandidate   bool
	DockerContainerID string
}

type Server struct {
	mu        sync.RWMutex
	listeners []model.Listener
	lastScan  time.Time
	resolver  *docker.Resolver
}

type config struct {
	Port      int
	List      bool
	Check     int
	JsonOut   bool
	Query     string
}

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)

	cfg := loadConfig()

	srv := &Server{
		resolver: docker.NewResolver("/var/run/docker.sock", 5*time.Second),
	}

	// CLI mode: list all ports
	if cfg.List {
		runListCommand(srv, cfg.JsonOut)
		return
	}

	// CLI mode: check specific port
	if cfg.Check > 0 {
		runCheckCommand(srv, cfg.Check, cfg.JsonOut)
		return
	}

	// CLI mode: query/filter ports
	if cfg.Query != "" {
		runQueryCommand(srv, cfg.Query, cfg.JsonOut)
		return
	}

	// Server mode
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Background scanner
	go srv.scanLoop(ctx)

	// HTTP server
	mux := http.NewServeMux()
	mux.HandleFunc("/", srv.handleHTML)
	mux.HandleFunc("/json", srv.handleJSON)
	mux.HandleFunc("/api/ports", srv.handleJSON) // alias

	httpSrv := &http.Server{
		Addr:    fmt.Sprintf(":%d", cfg.Port),
		Handler: mux,
	}

	go func() {
		log.Printf("Starting web server on http://localhost:%d", cfg.Port)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP server shutdown error: %v", err)
	}
}

func loadConfig() config {
	defaultPort := getenvInt("PORT", 8100)

	var (
		port    = flag.Int("port", defaultPort, "HTTP server port")
		list    = flag.Bool("list", false, "List all listening ports and exit")
		check   = flag.Int("check", 0, "Check if a specific port is in use")
		jsonOut = flag.Bool("json", false, "Output as JSON (for -list or -check)")
		query   = flag.String("query", "", "Filter ports by process name, port, or address")
	)
	
	// Short aliases
	flag.BoolVar(list, "l", false, "Alias for -list")
	flag.IntVar(check, "c", 0, "Alias for -check")
	flag.BoolVar(jsonOut, "j", false, "Alias for -json")
	flag.StringVar(query, "q", "", "Alias for -query")
	
	flag.Parse()

	return config{
		Port:    *port,
		List:    *list,
		Check:   *check,
		JsonOut: *jsonOut,
		Query:   *query,
	}
}

func runListCommand(srv *Server, jsonOut bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	listeners, err := srv.scanOnce(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error scanning ports: %v\n", err)
		os.Exit(1)
	}

	if jsonOut {
		outputJSON(listeners)
	} else {
		outputTable(listeners)
	}
}

func runCheckCommand(srv *Server, port int, jsonOut bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	listeners, err := srv.scanOnce(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error scanning ports: %v\n", err)
		os.Exit(1)
	}

	var matches []model.Listener
	for _, l := range listeners {
		if l.Port == port {
			matches = append(matches, l)
		}
	}

	if jsonOut {
		result := map[string]interface{}{
			"port":     port,
			"in_use":   len(matches) > 0,
			"count":    len(matches),
			"listeners": matches,
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.Encode(result)
	} else {
		if len(matches) == 0 {
			fmt.Printf("Port %d is available\n", port)
			os.Exit(0)
		} else {
			fmt.Printf("Port %d is in use:\n", port)
			outputTable(matches)
			os.Exit(1)
		}
	}
}

func runQueryCommand(srv *Server, query string, jsonOut bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	listeners, err := srv.scanOnce(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error scanning ports: %v\n", err)
		os.Exit(1)
	}

	query = strings.ToLower(query)
	var matches []model.Listener
	for _, l := range listeners {
		// Match against port number, process name, bind address, or container name
		portStr := strconv.Itoa(l.Port)
		containerName := ""
		if l.DockerContainerName != nil {
			containerName = strings.ToLower(*l.DockerContainerName)
		}
		
		if strings.Contains(portStr, query) ||
			strings.Contains(strings.ToLower(l.ProcessName), query) ||
			strings.Contains(strings.ToLower(l.BindAddress), query) ||
			strings.Contains(containerName, query) {
			matches = append(matches, l)
		}
	}

	if jsonOut {
		outputJSON(matches)
	} else {
		if len(matches) == 0 {
			fmt.Printf("No ports matching '%s'\n", query)
		} else {
			fmt.Printf("Ports matching '%s':\n", query)
			outputTable(matches)
		}
	}
}

func outputJSON(listeners []model.Listener) {
	result := map[string]interface{}{
		"listeners":  listeners,
		"count":      len(listeners),
		"scanned_at": time.Now().Unix(),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(result)
}

func outputTable(listeners []model.Listener) {
	if len(listeners) == 0 {
		fmt.Println("No listening ports found")
		return
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PORT\tADDRESS\tPROTOCOL\tPROCESS\tPID\tSOURCE\tCONTAINER")
	fmt.Fprintln(w, "----\t-------\t--------\t-------\t---\t------\t---------")
	
	for _, l := range listeners {
		container := "-"
		if l.DockerContainerName != nil {
			container = *l.DockerContainerName
		}
		pid := "-"
		if l.PID > 0 {
			pid = strconv.Itoa(l.PID)
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n",
			l.Port, l.BindAddress, l.Protocol, l.ProcessName, pid, l.Source, container)
	}
	w.Flush()
}

func (s *Server) scanLoop(ctx context.Context) {
	// Initial scan
	s.performScan(ctx)

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			s.performScan(ctx)
		case <-ctx.Done():
			return
		}
	}
}

func (s *Server) performScan(ctx context.Context) {
	scanCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	listeners, err := s.scanOnce(scanCtx)
	if err != nil {
		log.Printf("scan error: %v", err)
		return
	}

	s.mu.Lock()
	s.listeners = listeners
	s.lastScan = time.Now()
	s.mu.Unlock()
}

func (s *Server) getListeners() ([]model.Listener, time.Time) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Make a copy to avoid race conditions
	listeners := make([]model.Listener, len(s.listeners))
	copy(listeners, s.listeners)

	return listeners, s.lastScan
}

func (s *Server) scanOnce(ctx context.Context) ([]model.Listener, error) {
	entries, err := ss.Scan(ctx)
	if err != nil {
		return nil, err
	}

	candidates := make([]candidate, 0, len(entries))
	requiresDocker := false

	for _, e := range entries {
		norm, err := normalize.LocalAddress(e.LocalAddress)
		if err != nil {
			log.Printf("normalize skip %q: %v", e.LocalAddress, err)
			continue
		}

		inode, err := proc.SocketInode(e.PID, e.FD)
		if err != nil {
			log.Printf("inode lookup failed pid=%d fd=%d: %v", e.PID, e.FD, err)
		}

		detection, err := docker.Detect(e.PID, e.ProcessName)
		if err != nil {
			log.Printf("docker detect failed pid=%d: %v", e.PID, err)
		}

		cand := candidate{
			Protocol:          norm.Protocol,
			BindAddress:       norm.BindAddress,
			Port:              norm.Port,
			PID:               e.PID,
			ProcessName:       e.ProcessName,
			SocketInode:       inode,
			DockerCandidate:   detection.IsDocker,
			DockerContainerID: detection.ContainerID,
		}
		if cand.DockerCandidate {
			requiresDocker = true
		}
		candidates = append(candidates, cand)
	}

	var portMap map[docker.PortKey]string
	var idMap map[string]string
	if requiresDocker {
		portMap, idMap, err = s.resolver.Mappings(ctx)
		if err != nil {
			log.Printf("docker mapping failed: %v", err)
		}
	}

	seenDocker := make(map[string]struct{})
	listeners := make(map[model.Key]model.Listener)

	for _, c := range candidates {
		listener := model.Listener{
			Protocol:    c.Protocol,
			BindAddress: c.BindAddress,
			Port:        c.Port,
			PID:         c.PID,
			ProcessName: c.ProcessName,
			SocketInode: c.SocketInode,
			Source:      "system",
		}

		if c.DockerCandidate {
			listener.Source = "docker"
			listener.ProcessName = "docker"

			name := ""
			if portMap != nil {
				if n, ok := portMap[docker.PortKey{Protocol: c.Protocol, BindAddress: c.BindAddress, Port: c.Port}]; ok {
					name = n
				}
			}
			if name == "" && c.DockerContainerID != "" && idMap != nil {
				if n, ok := idMap[c.DockerContainerID]; ok {
					name = n
				}
			}
			if name != "" {
				listener.DockerContainerName = &name
			}

			dedupKey := fmt.Sprintf("%s|%s|%d|%s", listener.Protocol, listener.BindAddress, listener.Port, name)
			if _, exists := seenDocker[dedupKey]; exists {
				continue
			}
			seenDocker[dedupKey] = struct{}{}
		}

		key := model.Key{Protocol: listener.Protocol, BindAddress: listener.BindAddress, Port: listener.Port}
		if _, exists := listeners[key]; !exists {
			listeners[key] = listener
		}
	}

	list := make([]model.Listener, 0, len(listeners))
	for _, l := range listeners {
		list = append(list, l)
	}

	// Sort by port for consistent display
	sort.Slice(list, func(i, j int) bool {
		if list[i].Port != list[j].Port {
			return list[i].Port < list[j].Port
		}
		if list[i].BindAddress != list[j].BindAddress {
			return list[i].BindAddress < list[j].BindAddress
		}
		return list[i].Protocol < list[j].Protocol
	})

	return list, nil
}

func (s *Server) handleJSON(w http.ResponseWriter, r *http.Request) {
	listeners, lastScan := s.getListeners()

	response := map[string]interface{}{
		"listeners":  listeners,
		"last_scan":  lastScan.Format(time.RFC3339),
		"count":      len(listeners),
		"scanned_at": lastScan.Unix(),
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		log.Printf("JSON encode error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

func (s *Server) handleHTML(w http.ResponseWriter, r *http.Request) {
	listeners, lastScan := s.getListeners()

	data := struct {
		Listeners []model.Listener
		LastScan  string
		Count     int
	}{
		Listeners: listeners,
		LastScan:  lastScan.Format("2006-01-02 15:04:05 UTC"),
		Count:     len(listeners),
	}

	tmpl := template.Must(template.New("index").Parse(htmlTemplate))
	if err := tmpl.Execute(w, data); err != nil {
		log.Printf("Template execute error: %v", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

const htmlTemplate = `<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Port Manager</title>
    <style>
        * { margin: 0; padding: 0; box-sizing: border-box; }
        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Oxygen, Ubuntu, sans-serif;
            background: #f5f5f5;
            padding: 20px;
        }
        .container {
            max-width: 1400px;
            margin: 0 auto;
            background: white;
            border-radius: 8px;
            box-shadow: 0 2px 4px rgba(0,0,0,0.1);
            padding: 30px;
        }
        h1 {
            color: #333;
            margin-bottom: 10px;
            font-size: 28px;
        }
        .meta {
            color: #666;
            margin-bottom: 25px;
            font-size: 14px;
        }
        .meta a {
            color: #0066cc;
            text-decoration: none;
            margin-left: 15px;
        }
        .meta a:hover { text-decoration: underline; }
        table {
            width: 100%;
            border-collapse: collapse;
            margin-top: 10px;
        }
        th {
            background: #f8f9fa;
            padding: 12px;
            text-align: left;
            font-weight: 600;
            color: #333;
            border-bottom: 2px solid #dee2e6;
            font-size: 13px;
            text-transform: uppercase;
            letter-spacing: 0.5px;
        }
        td {
            padding: 12px;
            border-bottom: 1px solid #e9ecef;
            color: #495057;
        }
        tr:hover {
            background: #f8f9fa;
        }
        .port {
            font-weight: 600;
            color: #0066cc;
            font-size: 16px;
        }
        .docker {
            background: #2496ed;
            color: white;
            padding: 3px 8px;
            border-radius: 3px;
            font-size: 11px;
            font-weight: 600;
            display: inline-block;
        }
        .system {
            background: #28a745;
            color: white;
            padding: 3px 8px;
            border-radius: 3px;
            font-size: 11px;
            font-weight: 600;
            display: inline-block;
        }
        .container-name {
            font-family: 'Courier New', monospace;
            background: #e7f3ff;
            padding: 2px 6px;
            border-radius: 3px;
            font-size: 13px;
            color: #004085;
        }
        .protocol {
            font-family: 'Courier New', monospace;
            background: #e9ecef;
            padding: 2px 6px;
            border-radius: 3px;
            font-size: 12px;
        }
        .empty {
            text-align: center;
            padding: 40px;
            color: #999;
        }
        .refresh {
            display: inline-block;
            background: #0066cc;
            color: white;
            padding: 8px 16px;
            border-radius: 4px;
            text-decoration: none;
            font-size: 14px;
            margin-left: 10px;
        }
        .refresh:hover {
            background: #0052a3;
        }
        .refresh-btn {
            background: #0066cc;
            color: white;
            padding: 8px 16px;
            border: none;
            border-radius: 4px;
            font-size: 14px;
            cursor: pointer;
            margin-left: 10px;
        }
        .refresh-btn:hover {
            background: #0052a3;
        }
        .refresh-btn:active {
            background: #003d7a;
        }
    </style>
    <script>
        function refreshData() {
            fetch('/json')
                .then(response => response.json())
                .then(data => {
                    // Update count and last scan time
                    document.getElementById('port-count').textContent = data.count;
                    document.getElementById('last-scan').textContent = formatDate(data.last_scan);
                    
                    // Update table
                    const tbody = document.querySelector('tbody');
                    if (data.listeners && data.listeners.length > 0) {
                        tbody.innerHTML = data.listeners.map(l => {
                            const containerName = l.DockerContainerName 
                                ? '<span class="container-name">' + escapeHtml(l.DockerContainerName) + '</span>'
                                : '-';
                            const sourceTag = l.Source === 'docker' 
                                ? '<span class="docker">DOCKER</span>'
                                : '<span class="system">SYSTEM</span>';
                            const pid = l.PID > 0 ? l.PID : '-';
                            
                            return '<tr>' +
                                '<td class="port">' + l.Port + '</td>' +
                                '<td>' + escapeHtml(l.BindAddress) + '</td>' +
                                '<td><span class="protocol">' + escapeHtml(l.Protocol) + '</span></td>' +
                                '<td>' + sourceTag + '</td>' +
                                '<td>' + escapeHtml(l.ProcessName) + '</td>' +
                                '<td>' + containerName + '</td>' +
                                '<td>' + pid + '</td>' +
                                '</tr>';
                        }).join('');
                        document.querySelector('.empty')?.remove();
                    } else {
                        tbody.innerHTML = '';
                        if (!document.querySelector('.empty')) {
                            const table = document.querySelector('table');
                            const emptyDiv = document.createElement('div');
                            emptyDiv.className = 'empty';
                            emptyDiv.textContent = 'No listening ports found';
                            table.parentNode.insertBefore(emptyDiv, table.nextSibling);
                            table.style.display = 'none';
                        }
                    }
                })
                .catch(err => console.error('Refresh failed:', err));
        }
        
        function formatDate(dateStr) {
            const date = new Date(dateStr);
            return date.toISOString().replace('T', ' ').substring(0, 19) + ' UTC';
        }
        
        function escapeHtml(text) {
            const div = document.createElement('div');
            div.textContent = text;
            return div.innerHTML;
        }
    </script>
</head>
<body>
    <div class="container">
        <h1>🔌 Port Manager</h1>
        <div class="meta">
            <strong id="port-count">{{.Count}}</strong> listening ports
            · Last scan: <span id="last-scan">{{.LastScan}}</span>
            <a href="/json">JSON API</a>
            <button onclick="refreshData()" class="refresh-btn">↻ Refresh</button>
        </div>
        
        {{if .Listeners}}
        <table>
            <thead>
                <tr>
                    <th>Port</th>
                    <th>Bind Address</th>
                    <th>Protocol</th>
                    <th>Source</th>
                    <th>Process</th>
                    <th>Container</th>
                    <th>PID</th>
                </tr>
            </thead>
            <tbody>
                {{range .Listeners}}
                <tr>
                    <td class="port">{{.Port}}</td>
                    <td>{{.BindAddress}}</td>
                    <td><span class="protocol">{{.Protocol}}</span></td>
                    <td>
                        {{if eq .Source "docker"}}<span class="docker">DOCKER</span>{{else}}<span class="system">SYSTEM</span>{{end}}
                    </td>
                    <td>{{.ProcessName}}</td>
                    <td>
                        {{if .DockerContainerName}}<span class="container-name">{{.DockerContainerName}}</span>{{else}}-{{end}}
                    </td>
                    <td>{{if gt .PID 0}}{{.PID}}{{else}}-{{end}}</td>
                </tr>
                {{end}}
            </tbody>
        </table>
        {{else}}
        <div class="empty">No listening ports found</div>
        {{end}}
    </div>
</body>
</html>
`

func getenv(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func getenvInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}
