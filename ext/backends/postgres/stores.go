package postgres

import (
	"flag"
	"fmt"

	"github.com/w3ft-net/weft/backends/mem"
	"github.com/w3ft-net/weft/deployment"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdb"
	"github.com/w3ft-net/weft/notifycfg"
)

func init() {
	deployment.RegisterBackend(deployment.Backend{
		Name: "postgres",
		Flags: func(fs *flag.FlagSet) deployment.OpenFunc {
			maxConns := fs.Int("pg-max-conns", 10, "postgres backend: most connections this process holds open")
			target := fs.Int("default-bucket-target", 2, "postgres backend: shards the seeded default bucket keeps ingesting at once")
			return func(dsn string) (*deployment.Stores, func(), error) {
				if dsn == "" {
					return nil, nil, fmt.Errorf("--backend=postgres needs --db-dsn (or DB_DSN): a Postgres URL")
				}
				db, err := pgdb.Open(dsn)
				if err != nil {
					return nil, nil, err
				}
				db.SetMaxOpenConns(*maxConns)
				stores, err := OpenBackend(db, WithDefaultBucketTarget(*target))
				if err != nil {
					db.Close()
					return nil, nil, err
				}
				return stores, func() { db.Close() }, nil
			}
		},
	})
}

// OpenBackend makes each store's tables in db, which they share, and returns
// them. db comes from pgdb.Open and is the caller's to close.
func OpenBackend(db *pgdb.DB, opts ...ShardOption) (*deployment.Stores, error) {
	var s deployment.Stores
	var err error
	// The source store first: tokens and crons refer to its namespaces.
	if s.Sources, err = NewSourceBackend(db); err != nil {
		return nil, err
	}
	if s.Crons, err = NewCronBackend(db); err != nil {
		return nil, err
	}
	if s.Bins, err = NewBinBackend(db); err != nil {
		return nil, err
	}
	if s.Notices, err = NewNoticeBackend(db); err != nil {
		return nil, err
	}
	if s.Tokens, err = NewTokenBackend(db); err != nil {
		return nil, err
	}
	if s.Tmp, err = NewTmpBackend(db); err != nil {
		return nil, err
	}
	if s.Ingest, err = NewIngestFailBackend(db); err != nil {
		return nil, err
	}
	if s.Coord, err = NewCoordinationBackend(db); err != nil {
		return nil, err
	}
	if s.Shards, err = NewShardBackend(db, opts...); err != nil {
		return nil, err
	}
	s.DLQ = mem.NewDLQ()
	if s.Login, err = NewLoginBackend(db); err != nil {
		return nil, err
	}
	if s.Dashboards, err = NewDashboardBackend(db); err != nil {
		return nil, err
	}
	notify, err := NewNotifyBackend(db)
	if err != nil {
		return nil, err
	}
	s.Notify = notifycfg.Service{Aliases: notify, Secrets: notify}
	if s.History, err = NewHistoryBackend(db); err != nil {
		return nil, err
	}
	return &s, nil
}
