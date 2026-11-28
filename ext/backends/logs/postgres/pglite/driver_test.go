//go:build js

package pglite

import (
	"context"
	"syscall/js"
	"testing"
	"time"

	"github.com/w3ft-net/weft/backends/logs/live"
	"github.com/w3ft-net/weft/backends/logs/live/livetest"
	"github.com/w3ft-net/weft/ext/backends/logs/postgres"
)

// These run under node with PGlite loaded: see jstest/exec.js.
func open() js.Value { return js.Global().Get("weftOpenDatabase") }

func TestDriver_PassesTheConformanceSuite(t *testing.T) {
	livetest.RunDriver(t, postgres.Driver(Connect(open())), livetest.Spec{SelectAll: "SELECT raw, ts FROM logs ORDER BY ts"})
}

func TestConn_ValuesRoundTrip(t *testing.T) {
	db, err := Connect(open())(live.OpenParams{ID: "values"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, "CREATE TABLE t (n BIGINT, f DOUBLE PRECISION, ts TIMESTAMP, b BOOLEAN, s TEXT, j JSON); CREATE INDEX ON t (n)"); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 11, 28, 12, 30, 45, 123456000, time.UTC)
	res, err := db.ExecContext(ctx, "INSERT INTO t VALUES (CAST($1 AS BIGINT), 1.5, $2, true, $3, CAST($4 AS JSON)), (NULL, NULL, NULL, NULL, NULL, NULL)",
		"9007199254740993", when, "héllo", `{"a":1}`)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 2 {
		t.Errorf("RowsAffected = %d, want 2", n)
	}
	var n int64
	var f float64
	var ts time.Time
	var b bool
	var s, j string
	if err := db.QueryRowContext(ctx, "SELECT n, f, ts, b, s, j FROM t WHERE n IS NOT NULL").Scan(&n, &f, &ts, &b, &s, &j); err != nil {
		t.Fatal(err)
	}
	if n != 9007199254740993 || f != 1.5 || !ts.Equal(when) || !b || s != "héllo" || j != `{"a":1}` {
		t.Errorf("got %d %v %v %v %q %q", n, f, ts, b, s, j)
	}
	var cnt int64
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM t").Scan(&cnt); err != nil || cnt != 2 {
		t.Errorf("count = %d, %v", cnt, err)
	}
}

func TestTx_RollbackUndoesAndCommitKeeps(t *testing.T) {
	db, err := Connect(open())(live.OpenParams{ID: "tx"})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	db.ExecContext(ctx, "CREATE TABLE t (a TEXT)")
	count := func() int64 {
		var n int64
		db.QueryRowContext(ctx, "SELECT count(*) FROM t").Scan(&n)
		return n
	}
	tx, _ := db.BeginTx(ctx, nil)
	tx.ExecContext(ctx, "INSERT INTO t VALUES ($1)", "x")
	tx.Rollback()
	if count() != 0 {
		t.Error("rollback kept the row")
	}
	tx, _ = db.BeginTx(ctx, nil)
	tx.ExecContext(ctx, "INSERT INTO t VALUES ($1)", "x")
	if err := tx.Commit(); err != nil || count() != 1 {
		t.Errorf("commit: %v, count %d", err, count())
	}
}

func TestErrorsCarryPostgresMessage(t *testing.T) {
	db, _ := Connect(open())(live.OpenParams{ID: "err"})
	defer db.Close()
	_, err := db.Exec("SELECT * FROM nope")
	if err == nil || !contains(err.Error(), "nope") {
		t.Errorf("err = %v", err)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
