// Package pgdbtest gives a test its own empty schema on a real Postgres.
package pgdbtest

import (
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w3ft-net/weft/ext/backends/postgres/pgdb"
)

var seq atomic.Int64

// DB is a database whose search_path is a schema made for this test and
// dropped with it. WEFT_TEST_DSN names the server; without it, a Postgres on
// the local socket. The test is skipped if none answers.
func DB(t *testing.T) *pgdb.DB {
	t.Helper()
	base := os.Getenv("WEFT_TEST_DSN")
	if base == "" {
		base = "postgres://localhost/postgres?host=/tmp&sslmode=disable"
	}
	admin, err := pgdb.Open(base)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	schema := fmt.Sprintf("weft_t_%d_%d", time.Now().UnixNano()%1e9, seq.Add(1))
	if _, err := admin.Exec(`CREATE SCHEMA ` + schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := pgdb.Open(u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = admin.DB.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
		admin.Close()
	})
	return db
}
