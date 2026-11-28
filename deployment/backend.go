package deployment

import (
	"flag"
	"fmt"
	"sort"
	"strings"

	"github.com/w3ft-net/weft/backends/bin"
	"github.com/w3ft-net/weft/backends/coordination"
	"github.com/w3ft-net/weft/backends/cron"
	"github.com/w3ft-net/weft/backends/dashboard"
	"github.com/w3ft-net/weft/backends/dlq"
	"github.com/w3ft-net/weft/backends/history"
	"github.com/w3ft-net/weft/backends/ingestfail"
	"github.com/w3ft-net/weft/backends/login"
	"github.com/w3ft-net/weft/backends/notice"
	"github.com/w3ft-net/weft/backends/shardstore"
	"github.com/w3ft-net/weft/backends/source"
	"github.com/w3ft-net/weft/backends/tmp"
	"github.com/w3ft-net/weft/backends/token"
	"github.com/w3ft-net/weft/notifycfg"
)

// Stores is every domain store of one backend: where a deployment keeps its
// control-plane state. A backend (SQLite, Postgres) fills all of it.
type Stores struct {
	Sources    source.Store
	Crons      cron.Store
	Bins       bin.Store
	Tokens     token.Store
	Dashboards dashboard.Store
	Tmp        tmp.Store
	Ingest     ingestfail.Store
	Notify     notifycfg.Service
	Notices    notice.Store
	Login      login.Store
	// Coord, Shards and DLQ are the coordinator's own.
	Coord  coordination.Coordination
	Shards shardstore.Store
	DLQ    dlq.Store
	// History records tracked files.
	History history.Store
}

// OpenFunc opens a backend over dsn (--db-dsn, or DB_DSN): a SQLite path, a
// Postgres URL, whatever the backend takes. The func returned closes it.
type OpenFunc func(dsn string) (*Stores, func(), error)

// Backend is one way to keep the stores. Flags defines the backend's own flags
// on fs, under whatever names it likes, and returns the function that opens it
// once they are parsed.
type Backend struct {
	Name  string
	Flags func(fs *flag.FlagSet) OpenFunc
}

var backends = map[string]Backend{}

// RegisterBackend makes a backend selectable with --backend. A build links the
// backends it offers by importing them; call it from init. A repeated name
// panics, as does a repeated flag name when BackendFlags defines it.
func RegisterBackend(b Backend) {
	if _, dup := backends[b.Name]; dup {
		panic("deployment: backend " + b.Name + " registered twice")
	}
	backends[b.Name] = b
}

// BackendFlags defines --backend and the flags of every registered backend on
// fs, and returns the function that opens the selected one. Call the function
// after fs is parsed. With one backend linked, --backend defaults to it. With
// none linked (a deployment that opens its own stores) it defines nothing and
// returns nil.
func BackendFlags(fs *flag.FlagSet) OpenFunc {
	if len(backends) == 0 {
		return nil
	}
	names := make([]string, 0, len(backends))
	for n := range backends {
		names = append(names, n)
	}
	sort.Strings(names)
	def := ""
	if len(names) == 1 {
		def = names[0]
	}
	choice := fs.String("backend", def, "where the control-plane state lives: "+strings.Join(names, ", "))
	opens := map[string]OpenFunc{}
	for _, n := range names {
		opens[n] = backends[n].Flags(fs)
	}
	return func(dsn string) (*Stores, func(), error) {
		open, ok := opens[*choice]
		if !ok {
			return nil, nil, fmt.Errorf("--backend=%q: want one of %s", *choice, strings.Join(names, ", "))
		}
		return open(dsn)
	}
}
