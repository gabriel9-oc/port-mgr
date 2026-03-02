//go:build linux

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

var procRe = regexp.MustCompile(`\("([^"]+)",pid=(\d+)(?:,fd=(\d+))?`)

func Scan(ctx context.Context) ([]Entry, error) {
	cmd := exec.CommandContext(ctx, "ss", "-H", "-tlnp")
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("ss failed: %w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, err
	}

	entries := []Entry{}
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}

		stateIdx := 0
		localIdx := 3
		processIdx := 5
		if fields[0] == "tcp" || fields[0] == "tcp6" {
			stateIdx = 1
			localIdx = 4
			processIdx = 6
		}

		if stateIdx >= len(fields) {
			continue
		}
		state := fields[stateIdx]
		if state != "LISTEN" {
			continue
		}
		if localIdx >= len(fields) {
			continue
		}
		local := fields[localIdx]

		processField := ""
		if processIdx < len(fields) {
			processField = fields[processIdx]
		} else if len(fields) >= 5 {
			processField = fields[len(fields)-1]
		}

		name, pid, fd := parseProcess(processField)
		entries = append(entries, Entry{
			LocalAddress: local,
			PID:          pid,
			ProcessName:  name,
			FD:           fd,
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return entries, nil
}

func parseProcess(field string) (string, int, int) {
	if field == "" {
		return "", 0, 0
	}
	match := procRe.FindStringSubmatch(field)
	if len(match) < 3 {
		return "", 0, 0
	}
	name := match[1]
	pid, _ := strconv.Atoi(match[2])
	fd := 0
	if len(match) >= 4 && match[3] != "" {
		fd, _ = strconv.Atoi(match[3])
	}
	return name, pid, fd
}
