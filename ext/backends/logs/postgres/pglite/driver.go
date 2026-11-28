//go:build js

// Package pglite is a database/sql driver over PGlite, Postgres compiled to
// WebAssembly and running in the same page as this program. With it the
// Postgres log store (the parent package) keeps a shard's logs in the browser.
//
// The page hands over one function, which opens a database:
//
//	globalThis.weftOpenDatabase = (id) => PGlite.create("idb://weft-" + id)
//
// It may return the PGlite or a promise of it. Each store opens its own.
package pglite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/w3ft-net/weft/backends/logs/live"
	"github.com/w3ft-net/weft/ext/backends/logs/postgres"
)

// Connect is the postgres.Connect for a page: open is the JS function above.
func Connect(open js.Value) postgres.Connect {
	return func(p live.OpenParams) (*sql.DB, error) {
		inst, err := await(context.Background(), open.Invoke(p.ID))
		if err != nil {
			return nil, fmt.Errorf("open pglite: %w", err)
		}
		// PGlite is one session: a transaction is BEGIN and COMMIT on it, so
		// there must be exactly one connection for them to share.
		db := sql.OpenDB(&connector{inst: inst})
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
		return db, nil
	}
}

// connector hands out one connection over the PGlite it was given and closes
// the PGlite when the sql.DB closes.
type connector struct{ inst js.Value }

func (c *connector) Connect(context.Context) (driver.Conn, error) { return &conn{c.inst}, nil }
func (c *connector) Driver() driver.Driver                        { return drv{} }
func (c *connector) Close() error {
	_, err := await(context.Background(), c.inst.Call("close"))
	return err
}

type drv struct{}

func (drv) Open(string) (driver.Conn, error) {
	return nil, errors.New("pglite: open a database through Connect")
}

// conn is not closed with the connection: the PGlite outlives it, so a
// database/sql that drops an idle connection loses no data.
type conn struct{ inst js.Value }

func (c *conn) Close() error { return nil }

func (c *conn) Prepare(q string) (driver.Stmt, error) { return &stmt{c, q}, nil }

func (c *conn) Begin() (driver.Tx, error) { return c.BeginTx(context.Background(), driver.TxOptions{}) }

func (c *conn) BeginTx(ctx context.Context, _ driver.TxOptions) (driver.Tx, error) {
	if _, err := c.exec(ctx, "BEGIN"); err != nil {
		return nil, err
	}
	return tx{c}, nil
}

func (c *conn) Ping(ctx context.Context) error {
	_, err := c.exec(ctx, "SELECT 1")
	return err
}

func (c *conn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	return c.exec(ctx, q, args...)
}

func (c *conn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	res, err := c.run(ctx, q, args)
	if err != nil {
		return nil, err
	}
	return newRows(res), nil
}

type tx struct{ c *conn }

func (t tx) Commit() error   { _, err := t.c.exec(context.Background(), "COMMIT"); return err }
func (t tx) Rollback() error { _, err := t.c.exec(context.Background(), "ROLLBACK"); return err }

type stmt struct {
	c *conn
	q string
}

func (s *stmt) Close() error  { return nil }
func (s *stmt) NumInput() int { return -1 }
func (s *stmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.c.exec(context.Background(), s.q, named(args)...)
}
func (s *stmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.c.QueryContext(context.Background(), s.q, named(args))
}

func named(args []driver.Value) []driver.NamedValue {
	out := make([]driver.NamedValue, len(args))
	for i, a := range args {
		out[i] = driver.NamedValue{Ordinal: i + 1, Value: a}
	}
	return out
}

type result int64

func (result) LastInsertId() (int64, error) { return 0, errors.New("pglite: no LastInsertId") }
func (r result) RowsAffected() (int64, error) { return int64(r), nil }

// exec runs a statement and reports the rows it changed. With no arguments it
// may be several statements, as a schema is; with arguments it is one.
func (c *conn) exec(ctx context.Context, q string, args ...driver.NamedValue) (driver.Result, error) {
	if len(args) == 0 {
		results, err := await(ctx, c.inst.Call("exec", q))
		if err != nil {
			return nil, err
		}
		n := 0
		for i := 0; i < results.Length(); i++ {
			n += results.Index(i).Get("affectedRows").Int()
		}
		return result(n), nil
	}
	res, err := c.run(ctx, q, args)
	if err != nil {
		return nil, err
	}
	return result(res.Get("affectedRows").Int()), nil
}

// textual are the types PGlite hands back as the text Postgres wrote, so Go
// parses them (a JS Number cannot hold a bigint, and a Date has lost the
// microseconds and the zone).
var textual = []int{20, 1082, 1114, 1184, 1700, 114, 3802}

func (c *conn) run(ctx context.Context, q string, args []driver.NamedValue) (js.Value, error) {
	params := js.Global().Get("Array").New()
	for _, a := range args {
		params.Call("push", jsValue(a.Value))
	}
	return await(ctx, c.inst.Call("query", q, params, queryOptions()))
}

// queryOptions asks for rows as arrays, with the textual types left as text.
func queryOptions() js.Value {
	identity := js.Global().Get("Function").New("v", "return v")
	parsers := js.Global().Get("Object").New()
	for _, oid := range textual {
		parsers.Set(strconv.Itoa(oid), identity)
	}
	opts := js.Global().Get("Object").New()
	opts.Set("rowMode", "array")
	opts.Set("parsers", parsers)
	return opts
}

func jsValue(v driver.Value) any {
	switch v := v.(type) {
	case nil:
		return nil
	case int64:
		if v > math.MaxInt32 || v < math.MinInt32 {
			return strconv.FormatInt(v, 10)
		}
		return v
	case []byte:
		a := js.Global().Get("Uint8Array").New(len(v))
		js.CopyBytesToJS(a, v)
		return a
	case time.Time:
		return v.UTC().Format("2006-01-02 15:04:05.999999")
	default:
		return v
	}
}

// await waits for a promise, or takes the value of anything else.
func await(ctx context.Context, p js.Value) (js.Value, error) {
	if p.Type() != js.TypeObject || p.Get("then").Type() != js.TypeFunction {
		return p, nil
	}
	type out struct {
		v   js.Value
		err error
	}
	done := make(chan out, 1)
	ok := js.FuncOf(func(_ js.Value, a []js.Value) any {
		v := js.Undefined()
		if len(a) > 0 {
			v = a[0]
		}
		done <- out{v: v}
		return nil
	})
	bad := js.FuncOf(func(_ js.Value, a []js.Value) any {
		done <- out{err: jsError(a)}
		return nil
	})
	defer ok.Release()
	defer bad.Release()
	p.Call("then", ok, bad)
	select {
	case o := <-done:
		return o.v, o.err
	case <-ctx.Done():
		return js.Undefined(), ctx.Err()
	}
}

func jsError(a []js.Value) error {
	if len(a) == 0 {
		return errors.New("pglite: rejected")
	}
	if m := a[0].Get("message"); m.Type() == js.TypeString {
		return errors.New(m.String())
	}
	return errors.New(a[0].String())
}

type rows struct {
	cols []string
	oids []int
	data js.Value
	i    int
}

func newRows(res js.Value) *rows {
	fields := res.Get("fields")
	r := &rows{data: res.Get("rows")}
	for i := 0; i < fields.Length(); i++ {
		r.cols = append(r.cols, fields.Index(i).Get("name").String())
		r.oids = append(r.oids, fields.Index(i).Get("dataTypeID").Int())
	}
	return r
}

func (r *rows) Columns() []string { return r.cols }
func (r *rows) Close() error      { return nil }

func (r *rows) Next(dest []driver.Value) error {
	if r.i >= r.data.Length() {
		return io.EOF
	}
	row := r.data.Index(r.i)
	r.i++
	for i := range dest {
		v, err := goValue(row.Index(i), r.oids[i])
		if err != nil {
			return fmt.Errorf("column %s: %w", r.cols[i], err)
		}
		dest[i] = v
	}
	return nil
}

func goValue(v js.Value, oid int) (driver.Value, error) {
	switch v.Type() {
	case js.TypeNull, js.TypeUndefined:
		return nil, nil
	case js.TypeBoolean:
		return v.Bool(), nil
	case js.TypeNumber:
		f := v.Float()
		switch oid {
		case 700, 701:
			return f, nil
		}
		if f == math.Trunc(f) {
			return int64(f), nil
		}
		return f, nil
	case js.TypeString:
		s := v.String()
		switch oid {
		case 20:
			return strconv.ParseInt(s, 10, 64)
		case 1082, 1114, 1184:
			return parseTime(s)
		}
		return s, nil
	}
	if v.InstanceOf(js.Global().Get("Uint8Array")) {
		b := make([]byte, v.Get("length").Int())
		js.CopyBytesToGo(b, v)
		return b, nil
	}
	// An array or object (an array column): its JSON.
	return js.Global().Get("JSON").Call("stringify", v).String(), nil
}

var timeLayouts = []string{
	"2006-01-02 15:04:05.999999",
	"2006-01-02 15:04:05.999999Z07",
	"2006-01-02 15:04:05.999999Z07:00",
	"2006-01-02",
}

// parseTime reads a Postgres timestamp, date or timestamptz as UTC.
func parseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, l := range timeLayouts {
		if t, err := time.ParseInLocation(l, s, time.UTC); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("pglite: unreadable time %q", s)
}
