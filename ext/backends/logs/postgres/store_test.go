package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/w3ft-net/weft/backends/logs/live"
	"github.com/w3ft-net/weft/backends/logs/live/livetest"
	"github.com/w3ft-net/weft/planner"
	pb "github.com/w3ft-net/weft/proto/weftpb"
	"github.com/w3ft-net/weft/shape"
	"github.com/w3ft-net/weft/shape/shapetest"
)

// dsnEnv names the Postgres the store tests run against, any server whose
// user can create schemas. Without it they are skipped.
const dsnEnv = "WEFT_TEST_POSTGRES_DSN"

var ctx = context.Background()

// connect opens each store its own schema, so cases never see one another's
// rows, and drops them when t ends.
func connect(t *testing.T) Connect {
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

func open(t *testing.T, layout shape.Layout) live.Store {
	t.Helper()
	s, err := Driver(connect(t)).Open(live.OpenParams{ID: "pg-test", Layout: layout})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestDriver_PassesTheConformanceSuite(t *testing.T) {
	livetest.RunDriver(t, Driver(connect(t)), livetest.Spec{SelectAll: "SELECT raw, ts FROM logs ORDER BY ts"})
}

func TestNumberParams(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a = ? AND b = ?", "a = $1 AND b = $2"},
		{"raw ~ 'colou?r' AND a = ?", "raw ~ 'colou?r' AND a = $1"},
		{"raw ~ 'it''s?' AND a = ?", "raw ~ 'it''s?' AND a = $1"},
		{`"odd?name" = ?`, `"odd?name" = $1`},
		{"no params", "no params"},
	} {
		if got := numberParams(c.in); got != c.want {
			t.Errorf("numberParams(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func lines(raws ...string) []*pb.LogRow {
	rows := make([]*pb.LogRow, len(raws))
	for i, raw := range raws {
		rows[i] = &pb.LogRow{Raw: raw, TsUnixNs: time.Date(2026, 11, 28, 12, 0, i, 123456000, time.UTC).UnixNano(), Namespace: "acme", Service: "api", Kind: "main"}
	}
	return rows
}

func raws(t *testing.T, s live.Store, query string, args ...any) []string {
	t.Helper()
	rows, err := s.QueryContextTable(ctx, "", query, args...)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, r.Raw)
	}
	return out
}

// The SQL the planner writes for the pipelines this dialect pushes, run on the
// store, answers as the pipelines do.
func TestPlannedSQLRunsOnTheStore(t *testing.T) {
	planner.SetDialects(planner.Dialects{Live: Dialect, Archive: Dialect})
	t.Cleanup(func() { planner.SetDialects(planner.Dialects{}) })

	s := open(t, shape.NewLayout())
	if err := s.IngestBatch(ctx, live.Batch{Rows: lines("GET /a 200", "GET /b timeout", "POST /c Timeout", "GET /d 500"), PartitionValues: []string{}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		pipeline string
		want     []string
	}{
		{"grep timeout", []string{"GET /b timeout"}},
		{"grep -i timeout", []string{"GET /b timeout", "POST /c Timeout"}},
		{"grep 'GET /[ab]'", []string{"GET /a 200", "GET /b timeout"}},
	} {
		p, err := planner.Plan("cat /log/acme/api/main.log | "+c.pipeline, shapetest.Group(1), "", time.Time{}, time.Time{})
		if err != nil {
			t.Fatalf("%s: %v", c.pipeline, err)
		}
		if len(p.ComputeStages) != 0 {
			t.Errorf("%s: left %v to compute", c.pipeline, p.ComputeStages)
		}
		if got := raws(t, s, p.DirectShardSQL, p.Args...); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.pipeline, got, c.want)
		}
	}
}

// What was ingested comes back as it went in: the timestamp to the
// microsecond, the fields as awk splits the line, the event.
func TestIngest_RowsRoundTrip(t *testing.T) {
	s := open(t, shape.NewLayout())
	r := lines("a  b\tc")[0]
	r.EventId, r.LineNo = "3f2b7a60-1c3e-4b51-9d52-0f8a5f1e7c11", 4
	r.PayloadJson = []byte(`{"b": 1,  "a": "x"}`)
	if err := s.IngestBatch(ctx, live.Batch{Rows: []*pb.LogRow{r}, PartitionValues: []string{}}, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := s.QueryContextTable(ctx, "", "SELECT raw, ts, CAST(event_id AS TEXT) AS event_id, line_no, fields[2] AS field_2 FROM logs")
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows %v, err %v", rows, err)
	}
	got := rows[0]
	if got.TsUnixNs != r.TsUnixNs || got.EventId != r.EventId || got.LineNo != 4 || len(got.Fields) != 1 || got.Fields[0] != "b" {
		t.Errorf("round trip: %+v, want ts %d event %s line 4 field_2 b", got, r.TsUnixNs, r.EventId)
	}
	if p := raws(t, s, "SELECT CAST(payload AS TEXT), ts FROM logs"); !slices.Equal(p, []string{`{"b": 1,  "a": "x"}`}) {
		t.Errorf("payload came back as %q, not byte for byte", p)
	}
}

// A line Postgres cannot hold is stored with the bytes it cannot hold removed,
// instead of failing the batch it arrived in.
func TestIngest_NULAndInvalidUTF8AreCleaned(t *testing.T) {
	s := open(t, shape.NewLayout())
	if err := s.IngestBatch(ctx, live.Batch{Rows: lines("a\x00b", "c\xffd"), PartitionValues: []string{}}, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := raws(t, s, "SELECT raw, ts FROM logs ORDER BY ts"), []string{"ab", "c�d"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

type failures struct{ n, reset int }

func (f *failures) RecordIngestFailure(string) (int, int) { f.n++; return f.n, 3 }
func (f *failures) ResetIngestFailures(string)            { f.reset++ }

// A batch is stored whole or not at all, and a failure is the recorder's.
func TestIngest_ABatchIsStoredWholeOrNotAtAll(t *testing.T) {
	s := open(t, shape.NewLayout())
	bad := lines("good", "bad")
	bad[1].PayloadJson = []byte("{not json")
	rec := &failures{}
	if err := s.IngestBatch(ctx, live.Batch{Rows: bad, PartitionValues: []string{}}, rec); err == nil {
		t.Fatal("a batch with invalid JSON was stored")
	}
	if rec.n != 1 || rec.reset != 0 {
		t.Errorf("recorder heard %d failures and %d resets, want 1 and 0", rec.n, rec.reset)
	}
	if got := raws(t, s, "SELECT raw, ts FROM logs"); len(got) != 0 || s.RowCount() != 0 {
		t.Errorf("the good row of a refused batch was stored: %q, count %d", got, s.RowCount())
	}
}

// A layout's partition columns are stored typed, a batch carries their values,
// and one that does not is refused.
func TestIngest_PartitionColumns(t *testing.T) {
	layout := shape.NewLayout(
		shape.LayoutColumn{Name: "group_id", Type: shape.TypeInt64, Role: shape.RolePartition},
		shape.LayoutColumn{Name: "region_name", Type: shape.TypeString, Role: shape.RolePartition},
	)
	s := open(t, layout)
	if err := s.IngestBatch(ctx, live.Batch{Rows: lines("x"), PartitionValues: []string{"7", "eu"}}, nil); err != nil {
		t.Fatal(err)
	}
	if got := raws(t, s, "SELECT raw, ts FROM logs WHERE group_id = CAST(? AS BIGINT) AND region_name = ?", "7", "eu"); !slices.Equal(got, []string{"x"}) {
		t.Errorf("partition read back as %q", got)
	}
	if err := s.IngestBatch(ctx, live.Batch{Rows: lines("y")}, nil); err == nil {
		t.Error("a batch with no partition values was stored under a layout that needs them")
	}
	if err := s.IngestBatch(ctx, live.Batch{Rows: lines("y"), PartitionValues: []string{"seven", "eu"}}, nil); err == nil {
		t.Error("a non-numeric value was stored in a BIGINT partition column")
	}
}

func TestArchiveIsRefused(t *testing.T) {
	if _, _, err := open(t, shape.NewLayout()).Archive(ctx, "s3://x"); err == nil {
		t.Error("the store archived")
	}
}

// The classifier sees every row the store writes, so what it learns about a
// source is about rows it saw: a field that is a number on every line is reported
// as one.
func TestIngest_FeedsTheFieldClassifier(t *testing.T) {
	s := open(t, shape.NewLayout())
	src, ok := s.(live.FieldFactSource)
	if !ok {
		t.Fatal("the store keeps no field facts")
	}
	var raws []string
	for i := 0; i < 5000; i++ {
		raws = append(raws, fmt.Sprintf("GET %d", i))
	}
	if err := s.IngestBatch(ctx, live.Batch{Rows: lines(raws...), PartitionValues: []string{}}, nil); err != nil {
		t.Fatal(err)
	}
	src.FlushFieldFacts()
	if len(src.FieldFacts()) == 0 {
		t.Error("the classifier learned nothing from 5000 rows whose second field is always a number")
	}
}
