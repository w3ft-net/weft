package sqlite

import (
	"flag"

	"github.com/w3ft-net/weft/backends/history/gitrepo"
	"github.com/w3ft-net/weft/deployment"
	"github.com/w3ft-net/weft/ext/backends/sqlite/sqlitedb"
)

// DefaultPath is the database opened when no path is given.
const DefaultPath = "weft.db"

func init() {
	deployment.RegisterBackend(deployment.Backend{
		Name:  "sqlite",
		Flags: func(*flag.FlagSet) deployment.OpenFunc { return OpenBackend },
	})
}

// OpenBackend opens the SQLite database at path (DefaultPath when empty) and the
// git repository at path + ".history" that records tracked files. The func it
// returns closes both. The api and the coordinator open the same files; the
// repository serialises their commits across processes.
func OpenBackend(path string) (*deployment.Stores, func(), error) {
	if path == "" {
		path = DefaultPath
	}
	db, err := sqlitedb.Open(path)
	if err != nil {
		return nil, nil, err
	}
	s, err := Open(db)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	hist, err := gitrepo.Open(gitrepo.Config{Dir: path + ".history"})
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	return &deployment.Stores{
		Sources: s.Sources, Crons: s.Crons, Bins: s.Bins, Tokens: s.Tokens, Dashboards: s.Dashboards,
		Tmp: s.Tmp, Ingest: s.Ingest, Notify: s.Notify, Notices: s.Notices, Login: s.Login,
		Coord: s.Coord, Shards: s.Shards, DLQ: s.DLQ, History: hist,
	}, func() { hist.Close(); db.Close() }, nil
}
