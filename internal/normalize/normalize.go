package normalize

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

type Result struct {
	Protocol    string
	BindAddress string
	Port        int
}

// LocalAddress normalizes the ss local address into the kernel conflict key
// components (protocol, bind_address, port).
func LocalAddress(local string) (Result, error) {
	addr, portStr, err := splitAddrPort(local)
	if err != nil {
		return Result{}, err
	}

	addr = normalizeBindAddress(addr)
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return Result{}, fmt.Errorf("invalid port %q: %w", portStr, err)
	}

	protocol := "tcp"
	if isIPv6(addr) {
		protocol = "tcp6"
	}

	return Result{
		Protocol:    strings.ToLower(protocol),
		BindAddress: addr,
		Port:        port,
	}, nil
}

func splitAddrPort(local string) (string, string, error) {
	if strings.HasPrefix(local, "[") {
		idx := strings.LastIndex(local, "]")
		if idx == -1 {
			return "", "", fmt.Errorf("invalid address %q", local)
		}
		addr := local[1:idx]
		rest := local[idx+1:]
		if !strings.HasPrefix(rest, ":") {
			return "", "", fmt.Errorf("invalid address %q", local)
		}
		return addr, rest[1:], nil
	}

	idx := strings.LastIndex(local, ":")
	if idx == -1 {
		return "", "", fmt.Errorf("invalid address %q", local)
	}
	addr := local[:idx]
	port := local[idx+1:]
	return addr, port, nil
}

func normalizeBindAddress(addr string) string {
	switch addr {
	case "*":
		return "0.0.0.0"
	case "":
		return "0.0.0.0"
	default:
		return addr
	}
}

func isIPv6(addr string) bool {
	ip := net.ParseIP(addr)
	if ip == nil {
		return strings.Contains(addr, ":")
	}
	return ip.To4() == nil
}
