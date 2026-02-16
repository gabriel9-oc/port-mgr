package docker

import "port-mgr/internal/proc"

type Detection struct {
	IsDocker    bool
	ContainerID string
}

func Detect(pid int, processName string) (Detection, error) {
	if processName == "docker-proxy" {
		return Detection{IsDocker: true}, nil
	}
	id, ok, err := proc.DockerContainerID(pid)
	if err != nil {
		return Detection{}, err
	}
	if ok {
		return Detection{IsDocker: true, ContainerID: id}, nil
	}
	return Detection{IsDocker: false}, nil
}
