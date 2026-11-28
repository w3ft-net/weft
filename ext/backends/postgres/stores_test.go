package postgres

import (
	"flag"
	"testing"

	"github.com/w3ft-net/weft/deployment"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
)

// Every store opens over one database, twice: a second process opening the same
// database finds its tables and changes nothing.
func TestOpenBackend_EveryStoreOverOneDatabaseTwice(t *testing.T) {
	db := pgdbtest.DB(t)
	for range 2 {
		s, err := OpenBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		if s.Sources == nil || s.Crons == nil || s.Bins == nil || s.Tokens == nil || s.Dashboards == nil || s.Tmp == nil ||
			s.Ingest == nil || s.Notices == nil || s.Login == nil || s.Coord == nil || s.Shards == nil || s.DLQ == nil || s.History == nil {
			t.Fatalf("a store is missing: %+v", s)
		}
	}
}

func TestRegisteredAsABackend(t *testing.T) {
	fs := flag.NewFlagSet("x", flag.ContinueOnError)
	open := deployment.BackendFlags(fs)
	if err := fs.Parse([]string{"--backend=postgres"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := open(""); err == nil {
		t.Fatal("opened with no DSN")
	}
}
