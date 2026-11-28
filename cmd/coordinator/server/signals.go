//go:build !js

package server

import (
	"os"
	"syscall"
)

// stopSignals are the signals the coordinator handles: the two that stop it, and
// SIGUSR1, which dumps its goroutines and keeps it running.
var stopSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGUSR1}

func isDumpSignal(s os.Signal) bool { return s == syscall.SIGUSR1 }
