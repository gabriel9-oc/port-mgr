# Port Manager

A lightweight tool for monitoring TCP ports in use on your system. Works on **Linux** and **macOS**. Perfect for managing development environments with multiple Docker containers.

Supports both a web-based UI and command-line interface for quick port queries.

## Features

- 🌐 **Web-based interface** - Clean, modern UI accessible from any browser
- 💻 **CLI mode** - Quick port queries without starting a server
- 🍎 **Cross-platform** - Works on Linux and macOS
- 🐳 **Docker-aware** - Automatically detects and displays Docker container names
- ⚡ **Continuous monitoring** - Scans listening TCP ports every second in the background
- 📊 **JSON API** - Programmatic access to port information
- 🔒 **Conflict prevention** - Know which ports are in use before starting new services
- 🚀 **Zero dependencies** - Single binary with no database required

## Screenshots

The web interface displays:
- Port number and bind address
- Protocol (tcp/tcp6)
- Source (Docker/System)
- Process name
- Docker container name (if applicable)
- Process ID

## Installation

### Prerequisites

- Go 1.19 or later
- **Linux**: `ss` command available (usually pre-installed)
- **macOS**: `lsof` command available (pre-installed)
- Root/sudo access (required to scan all processes)
- Docker (optional, for container name detection)

### Build from Source

```bash
git clone https://github.com/yourusername/port-mgr.git
cd port-mgr
go mod download
go build -o portmgr ./cmd/portmgr
```

### Install Binary

```bash
sudo cp portmgr /usr/local/bin/
sudo chmod +x /usr/local/bin/portmgr
```

## Usage

### Run Manually

```bash
# Default port (8100)
sudo portmgr

# Custom port
sudo portmgr -port 9000

# Or with environment variable
sudo PORT=9000 portmgr
```

### Access the Interface

- **Web UI**: http://localhost:8100
- **JSON API**: http://localhost:8100/json

### Run as Systemd Service

1. **Copy the service file:**

```bash
sudo cp portmgr.service /etc/systemd/system/
```

2. **Enable and start the service:**

```bash
sudo systemctl daemon-reload
sudo systemctl enable portmgr
sudo systemctl start portmgr
```

3. **Check status:**

```bash
sudo systemctl status portmgr
```

4. **View logs:**

```bash
sudo journalctl -u portmgr -f
```

5. **Managing the service:**

```bash
# Restart service
sudo systemctl restart portmgr

# Stop service
sudo systemctl stop portmgr

# Disable auto-start at boot
sudo systemctl disable portmgr
```

## Configuration

### Command-line Flags

**Server mode:**
- `-port` - HTTP server port (default: 8100)

**CLI mode (no server):**
- `-list`, `-l` - List all listening ports and exit
- `-check <port>`, `-c <port>` - Check if a specific port is in use
- `-query <term>`, `-q <term>` - Filter ports by process name, port, or address
- `-json`, `-j` - Output as JSON (use with -list, -check, or -query)

**Examples:**
```bash
# List all ports
portmgr -list

# Check if port 8080 is in use
portmgr -check 8080

# Find all nginx processes
portmgr -query nginx

# List all ports as JSON
portmgr -l -j

# Quick check with short flags
portmgr -c 3000
```

### Environment Variables

- `PORT` - HTTP server port (default: 8100)

## API Reference

### GET `/`

Returns HTML web interface with a table of all listening ports.

### GET `/json` or `/api/ports`

Returns JSON with port information.

**Response:**
```json
{
  "listeners": [
    {
      "Protocol": "tcp",
      "BindAddress": "0.0.0.0",
      "Port": 8080,
      "PID": 1234,
      "ProcessName": "docker-proxy",
      "SocketInode": 98765,
      "Source": "docker",
      "DockerContainerName": "my-container"
    }
  ],
  "last_scan": "2026-02-16T16:38:45Z",
  "count": 1,
  "scanned_at": 1708101525
}
```

## How It Works

1. **Port Scanning**: Uses `ss -H -tlnp` to discover all listening TCP sockets
2. **Process Detection**: Reads `/proc` filesystem to identify processes
3. **Docker Detection**: 
   - Checks process cgroups for Docker container IDs
   - Detects `docker-proxy` processes
   - Queries Docker API for container names
4. **Deduplication**: Ensures each port/address/protocol combination appears once
5. **Web Serving**: Provides real-time data via HTTP with AJAX refresh

## Architecture

```
port-mgr/
├── cmd/
│   └── portmgr/
│       └── main.go          # HTTP server & main logic
├── internal/
│   ├── docker/
│   │   ├── detect.go        # Container detection
│   │   └── docker.go        # Docker API client
│   ├── model/
│   │   └── model.go         # Data structures
│   ├── normalize/
│   │   └── normalize.go     # Address normalization
│   ├── proc/
│   │   └── proc.go          # /proc filesystem access
│   └── ss/
│       └── ss.go            # Socket scanning
├── go.mod
├── portmgr.service          # Systemd service file
└── README.md
```

## Development

### Run in Development Mode

```bash
go run ./cmd/portmgr -port 8100
```

### Build

```bash
go build -o portmgr ./cmd/portmgr
```

### Dependencies

- Standard library only (no external Go dependencies)
- System requirements: `ss` command, `/proc` filesystem access

## Troubleshooting

**Q: Why do I need sudo?**  
A: The `ss -tlnp` command and `/proc` filesystem require elevated privileges to see all processes.

**Q: Docker containers not showing names?**  
A: Ensure the Docker socket is accessible at `/var/run/docker.sock` and you have permissions to read it.

**Q: Service won't start?**  
A: Check logs with `sudo journalctl -u portmgr -xe` and ensure the binary is at `/usr/local/bin/portmgr`.

**Q: Port already in use?**  
A: Change the port with `-port` flag or `PORT` environment variable.

## License

MIT License - See LICENSE file for details

## Contributing

Contributions welcome! Please feel free to submit a Pull Request.

## Author

Your Name - [@yourusername](https://github.com/yourusername)
