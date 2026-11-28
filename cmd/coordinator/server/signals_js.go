//go:build js

package server

import (
	"os"
	"syscall"
)

// stopSignals are the signals the coordinator handles. A browser has no
// SIGUSR1.
var stopSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM}

func isDumpSignal(os.Signal) bool { return false }
