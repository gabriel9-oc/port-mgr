//go:build darwin

package ss

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

type Entry struct {
	LocalAddress string
	PID          int
	ProcessName  string
	FD           int
}

// lsof output pattern: COMMAND PID USER FD TYPE DEVICE SIZE/OFF NODE NAME
// Example: php 54934 jamie 7u IPv6 0xaef9baaadab07403 0t0 TCP [::1]:8080 (LISTEN)
var lsofLineRe = regexp.MustCompile(`^(\S+)\s+(\d+)\s+\S+\s+(\d+)\w?\s+IPv[46]\s+\S+\s+\S+\s+TCP\s+(\S+)\s+\(LISTEN\)`)

func Scan(ctx context.Context) ([]Entry, error) {
	// Use full path for lsof on macOS
	cmd := exec.CommandContext(ctx, "/usr/sbin/lsof", "-i", "-P", "-n")
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("lsof failed: %w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, err
	}

	entries := []Entry{}
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.Contains(line, "LISTEN") {
			continue
		}

		// Parse lsof output
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}

		// Find LISTEN entries
		if fields[len(fields)-1] != "(LISTEN)" {
			continue
		}

		processName := fields[0]
		pid, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}

		// Parse FD (e.g., "7u" -> 7)
		fdStr := strings.TrimRight(fields[3], "uwrWR")
		fd, _ := strconv.Atoi(fdStr)

		// Name field is second to last (e.g., "[::1]:8080" or "*:3306")
		localAddr := fields[len(fields)-2]

		entries = append(entries, Entry{
			LocalAddress: localAddr,
			PID:          pid,
			ProcessName:  processName,
			FD:           fd,
		})
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}
