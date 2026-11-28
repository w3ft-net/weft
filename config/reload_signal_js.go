//go:build js

package config

import "os"

// reloadSignals is empty: a browser has no signals, so Watch reloads on its
// interval only.
var reloadSignals []os.Signal
