//go:build darwin

package proc

// SocketInode is not available on macOS (no /proc filesystem).
// Returns 0 as macOS doesn't expose socket inodes via procfs.
func SocketInode(pid, fd int) (int64, error) {
	return 0, nil
}

// DockerContainerID attempts to detect if a process belongs to a Docker container.
// On macOS, Docker runs in a VM, so we can't use cgroups directly.
// Returns false - container detection is handled differently on macOS.
func DockerContainerID(pid int) (string, bool, error) {
	return "", false, nil
}
