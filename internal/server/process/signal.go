package process

import (
	"os"
	"syscall"
)

// Signal channel for initiating the server shutdown.
var Signal = make(chan os.Signal)

// Restart gracefully stops the server, which then exits with status 75 so that
// the process that started it, e.g. the container's startup script, starts it again.
func Restart() {
	Signal <- syscall.SIGUSR1
}

// Shutdown gracefully stops the server.
func Shutdown() {
	Signal <- syscall.SIGTERM
}
