package platform

import (
	"os"
	"syscall"
)

// Signal numbers Reel forwards to the tools it supervises.
const (
	SIGINT  = syscall.SIGINT
	SIGTERM = syscall.SIGTERM
	SIGKILL = syscall.SIGKILL
	SIGUSR2 = syscall.SIGUSR2
)

// Signal sends sig to pid.
func Signal(pid int, sig syscall.Signal) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return process.Signal(sig) == nil
}
