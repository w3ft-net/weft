//go:build !js

package config

import (
	"os"
	"syscall"
)

// reloadSignals are the signals that make Watch reload at once.
var reloadSignals = []os.Signal{syscall.SIGHUP}
