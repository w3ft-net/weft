// Package stack is the tour's deployment: one group, no sign-in (every visitor
// is the one guest), SQLite for every store, and git for the record of tracked
// files, all on this machine. The tour's api and coordinator open it over the
// same files.
package stack

import (
	"database/sql"

	shellcore "github.com/graybeardcorp/warp/pkg/shell"
	"github.com/w3ft-net/weft/alerting"
	"github.com/w3ft-net/weft/backends/history/gitrepo"
	"github.com/w3ft-net/weft/binscript"
	"github.com/w3ft-net/weft/cronauthor"
	"github.com/w3ft-net/weft/dashboard"
	"github.com/w3ft-net/weft/deployment"
	"github.com/w3ft-net/weft/ext/backends/sqlite"
	"github.com/w3ft-net/weft/ext/backends/sqlite/sqlitedb"
	"github.com/w3ft-net/weft/identity/open"
	"github.com/w3ft-net/weft/mounts"
)

// DefaultPath is the SQLite database opened when no path is given.
const DefaultPath = "weft.db"

// Local is the open deployment, with the parts of it the coordinator's own
// backends and commands are built over.
type Local struct {
	*deployment.Deployment
	// DB is the database every store shares, for a deployment that keeps a table
	// of its own beside them.
	DB *sql.DB
	// Stores is every store the one database holds.
	Stores *sqlite.Stores
	// History is the git repository that records tracked files.
	History *gitrepo.Store
}

// Open opens the SQLite database at path (DefaultPath when empty) and the git
// repository at path + ".history", and returns the deployment over them. The
// returned func closes both. The api and the coordinator open the same files; the
// repository serialises their commits across processes.
func Open(path string) (*Local, func(), error) {
	if path == "" {
		path = DefaultPath
	}
	sdb, err := sqlitedb.Open(path)
	if err != nil {
		return nil, nil, err
	}
	stores, err := sqlite.Open(sdb)
	if err != nil {
		sdb.Close()
		return nil, nil, err
	}
	hist, err := gitrepo.Open(gitrepo.Config{Dir: path + ".history"})
	if err != nil {
		sdb.Close()
		return nil, nil, err
	}
	d := &deployment.Deployment{
		Authn:  deployment.Authn{API: guest{}, GRPC: guestServer{}},
		Access: open.Access(),
		Backends: deployment.Backends{
			Tokens:         stores.Tokens,
			Sources:        stores.Sources,
			Crons:          stores.Crons,
			Bins:           stores.Bins,
			Dashboards:     stores.Dashboards,
			Notify:         stores.Notify,
			IngestFailures: stores.Ingest,
		},
		Mounts: &mounts.Backends{
			Sources:    stores.Sources,
			BinService: binscript.Service{Bins: stores.Bins, Crons: stores.Crons, Sources: stores.Sources},
			Notify:     stores.Notify,
			CronAuthor: cronauthor.Service{Crons: stores.Crons, Sources: stores.Sources, Bins: stores.Bins,
				Readers: dashboard.Readers(stores.Dashboards)},
			Tmp:     stores.Tmp,
			History: hist,
			EtcExtensions: func(c mounts.Config) []shellcore.Mount {
				return []shellcore.Mount{mounts.Dashboards(c, stores.Dashboards)}
			},
			CronRenamed: mounts.DashboardCronRenamed(stores.Dashboards),
		},
		AlertTargets: []alerting.AlertTarget{alerting.EmailTarget{SMTP: alerting.SMTPFromEnv()}},
	}
	return &Local{Deployment: d, DB: sdb, Stores: stores, History: hist}, func() { hist.Close(); sdb.Close() }, nil
}
