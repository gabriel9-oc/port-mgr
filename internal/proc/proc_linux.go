//go:build linux

package proc

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var (
	dockerScopeRe  = regexp.MustCompile(`docker-([0-9a-f]{12,64})\.scope`)
	dockerPathRe   = regexp.MustCompile(`/docker/([0-9a-f]{12,64})`)
	containersPath = regexp.MustCompile(`/containers/([0-9a-f]{12,64})`)
)

// SocketInode resolves a socket inode from /proc/<pid>/fd/<fd>.
func SocketInode(pid, fd int) (int64, error) {
	if pid <= 0 || fd <= 0 {
		return 0, nil
	}
	link := fmt.Sprintf("/proc/%d/fd/%d", pid, fd)
	target, err := os.Readlink(link)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	if !strings.HasPrefix(target, "socket:[") {
		return 0, fmt.Errorf("not a socket: %s", target)
	}
	inodeStr := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
	inode, err := strconv.ParseInt(inodeStr, 10, 64)
	if err != nil {
		return 0, err
	}
	return inode, nil
}

// DockerContainerID returns the container ID if the PID belongs to a Docker cgroup.
func DockerContainerID(pid int) (string, bool, error) {
	if pid <= 0 {
		return "", false, nil
	}
	path := fmt.Sprintf("/proc/%d/cgroup", pid)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		if match := dockerScopeRe.FindStringSubmatch(line); len(match) == 2 {
			return match[1], true, nil
		}
		if match := dockerPathRe.FindStringSubmatch(line); len(match) == 2 {
			return match[1], true, nil
		}
		if match := containersPath.FindStringSubmatch(line); len(match) == 2 {
			return match[1], true, nil
		}
	}
	return "", false, nil
}
