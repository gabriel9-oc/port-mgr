package model

type Key struct {
	Protocol    string
	BindAddress string
	Port        int
}

type Listener struct {
	Protocol            string
	BindAddress         string
	Port                int
	PID                 int
	ProcessName         string
	SocketInode         int64
	Source              string
	DockerContainerName *string
}
