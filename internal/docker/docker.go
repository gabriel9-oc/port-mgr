package docker

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type PortKey struct {
	Protocol    string
	BindAddress string
	Port        int
}

type Resolver struct {
	socketPath    string
	client        *http.Client
	cacheDuration time.Duration

	mu         sync.Mutex
	cacheUntil time.Time
	portMap    map[PortKey]string
	idMap      map[string]string
}

func NewResolver(socketPath string, cacheDuration time.Duration) *Resolver {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
		},
	}
	return &Resolver{
		socketPath:    socketPath,
		client:        &http.Client{Transport: transport},
		cacheDuration: cacheDuration,
	}
}

func (r *Resolver) Mappings(ctx context.Context) (map[PortKey]string, map[string]string, error) {
	r.mu.Lock()
	if time.Now().Before(r.cacheUntil) && r.portMap != nil && r.idMap != nil {
		portMap := r.portMap
		idMap := r.idMap
		r.mu.Unlock()
		return portMap, idMap, nil
	}
	r.mu.Unlock()

	portMap, idMap, err := r.fetch(ctx)
	if err != nil {
		return nil, nil, err
	}

	r.mu.Lock()
	r.portMap = portMap
	r.idMap = idMap
	r.cacheUntil = time.Now().Add(r.cacheDuration)
	r.mu.Unlock()

	return portMap, idMap, nil
}

type containerSummary struct {
	ID    string   `json:"Id"`
	Names []string `json:"Names"`
	Ports []struct {
		IP          string `json:"IP"`
		PrivatePort int    `json:"PrivatePort"`
		PublicPort  int    `json:"PublicPort"`
		Type        string `json:"Type"`
	} `json:"Ports"`
}

func (r *Resolver) fetch(ctx context.Context) (map[PortKey]string, map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/containers/json?all=1", nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("docker API status %s", resp.Status)
	}

	var containers []containerSummary
	if err := json.NewDecoder(resp.Body).Decode(&containers); err != nil {
		return nil, nil, err
	}

	portMap := make(map[PortKey]string)
	idMap := make(map[string]string)

	for _, c := range containers {
		name := containerName(c.Names, c.ID)
		if c.ID != "" {
			idMap[c.ID] = name
		}
		for _, p := range c.Ports {
			if p.PublicPort == 0 {
				continue
			}
			if strings.ToLower(p.Type) != "tcp" {
				continue
			}
			ip := p.IP
			if ip == "" {
				ip = "0.0.0.0"
			}
			protocol := "tcp"
			if isIPv6(ip) {
				protocol = "tcp6"
			}
			key := PortKey{
				Protocol:    protocol,
				BindAddress: ip,
				Port:        p.PublicPort,
			}
			portMap[key] = name
		}
	}

	return portMap, idMap, nil
}

func containerName(names []string, fallback string) string {
	if len(names) == 0 {
		return fallback
	}
	name := strings.TrimPrefix(names[0], "/")
	if name == "" {
		return fallback
	}
	return name
}

func isIPv6(addr string) bool {
	ip := net.ParseIP(addr)
	if ip == nil {
		return strings.Contains(addr, ":")
	}
	return ip.To4() == nil
}
