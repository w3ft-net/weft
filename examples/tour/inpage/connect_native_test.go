//go:build !js

package inpage

import (
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/w3ft-net/weft/backends/logs/live"
	"github.com/w3ft-net/weft/ext/backends/logs/postgres"
)

// dsnEnv names the Postgres the stack's shard keeps its logs in, any server whose
// user can create schemas. Without it the test is skipped.
const dsnEnv = "WEFT_TEST_POSTGRES_DSN"

// connect opens the shard a schema of its own, dropped when t ends.
func connect(t *testing.T) postgres.Connect {
	dsn := os.Getenv(dsnEnv)
	if dsn == "" {
		t.Skipf("%s is not set", dsnEnv)
	}
	return func(live.OpenParams) (*sql.DB, error) {
		schema := fmt.Sprintf("t_%x", rand.Uint64())
		cfg, err := pgx.ParseConfig(dsn)
		if err != nil {
			return nil, err
		}
		admin := stdlib.OpenDB(*cfg)
		defer admin.Close()
		if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
			return nil, err
		}
		t.Cleanup(func() {
			a := stdlib.OpenDB(*cfg)
			defer a.Close()
			a.Exec("DROP SCHEMA " + schema + " CASCADE")
		})
		cfg.RuntimeParams["search_path"] = schema
		return stdlib.OpenDB(*cfg), nil
	}
}
