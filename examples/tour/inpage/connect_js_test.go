//go:build js

package inpage

import (
	"syscall/js"
	"testing"

	"github.com/w3ft-net/weft/ext/backends/logs/postgres"
	"github.com/w3ft-net/weft/ext/backends/logs/postgres/pglite"
)

// connect is PGlite, which the test's node wrapper provides: see
// ext/backends/logs/postgres/pglite/jstest/exec.js.
func connect(*testing.T) postgres.Connect {
	return pglite.Connect(js.Global().Get("weftOpenDatabase"))
}
