package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w3ft-net/weft/backends/logs/dialect"
	"github.com/w3ft-net/weft/backends/logs/live"
	pb "github.com/w3ft-net/weft/proto/weftpb"
	"github.com/w3ft-net/weft/shape"
	"github.com/w3ft-net/weft/shard"
)

// Connect opens the database a store keeps its logs in. It is how a build says
// where Postgres is: pgx's database/sql driver for a server, a driver over
// PGlite in a browser. The store runs plain SQL over the connection and knows
// nothing of either.
type Connect func(live.OpenParams) (*sql.DB, error)

// Driver is the live store on Postgres, registered as "postgres". A build
// registers it with the dialect, before it reads its flags:
//
//	dialect.Register(postgres.Dialect)
//	live.Register(postgres.Driver(connect))
func Driver(connect Connect) live.Driver { return driver{connect} }

type driver struct{ connect Connect }

func (driver) Name() string             { return "postgres" }
func (driver) Dialect() dialect.Dialect { return Dialect }

func (d driver) Open(p live.OpenParams) (live.Store, error) {
	db, err := d.connect(p)
	if err != nil {
		return nil, fmt.Errorf("postgres store %s: %w", p.ID, err)
	}
	s := &store{id: p.ID, db: db, layout: p.Layout.OrLegacy(), facts: shard.NewFieldClassifier()}
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, createDDL(s.layout)); err != nil {
		db.Close()
		return nil, fmt.Errorf("postgres store %s: create the logs table: %w", p.ID, err)
	}
	var n int64
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM logs").Scan(&n); err != nil {
		db.Close()
		return nil, fmt.Errorf("postgres store %s: count rows: %w", p.ID, err)
	}
	s.rows.Store(n)
	// The classifier has seen none of the rows a store reopens with, and they are
	// never rescanned: it keeps no facts about them rather than guess.
	if n > 0 {
		s.facts.Disable(fmt.Sprintf("no saved facts for the %d rows already here", n))
	}
	return s, nil
}

type store struct {
	id     string
	db     *sql.DB
	layout shape.Layout
	rows   atomic.Int64
	qstats queryStats
	// facts learns which awk fields hold only numbers, from every row ingested.
	facts *shard.FieldClassifier
}

var _ live.FieldFactSource = (*store)(nil)

func (s *store) FieldFacts() []live.FieldFact { return s.facts.Pending() }
func (s *store) AckFieldFacts(epoch uint64)   { s.facts.Ack(epoch) }
func (s *store) FlushFieldFacts()             { s.facts.Drain() }

func (s *store) Layout() shape.Layout { return s.layout }

// Checkpoint is nothing: Postgres has committed what was ingested.
func (s *store) Checkpoint(context.Context) error { return nil }

func (s *store) Close() error {
	s.facts.Stop()
	return s.db.Close()
}

func (s *store) RowCount() int64 { return s.rows.Load() }

func (s *store) OpenTiming() string { return "" }

// Archive is refused: this store keeps its logs where it ran and has no
// archive format to write.
func (s *store) Archive(context.Context, string) (string, []live.PartitionStat, error) {
	return "", nil, errors.New("the postgres store does not archive")
}

// DiskUsage is the logs table with its indexes, best effort: a failed read is
// zero. There is no WAL or spill directory to count.
func (s *store) DiskUsage() live.DiskUsage {
	var n sql.NullInt64
	s.db.QueryRow("SELECT pg_total_relation_size('logs')").Scan(&n)
	return live.DiskUsage{DataBytes: n.Int64}
}

// QueryContextTable runs the planner's SQL. The table hint is ignored: there is
// one table.
func (s *store) QueryContextTable(ctx context.Context, _, query string, args ...any) ([]*pb.ResultRow, error) {
	start := time.Now()
	sqlRows, err := s.db.QueryContext(ctx, numberParams(query), textArgs(args)...)
	if err != nil {
		s.qstats.record(time.Since(start), 0, err)
		return nil, fmt.Errorf("query shard %s: %w", s.id, err)
	}
	defer sqlRows.Close()
	rows, scanErr := shard.ScanResultRows(sqlRows)
	s.qstats.record(time.Since(start), len(rows), scanErr)
	return rows, scanErr
}

// textArgs are args as the text they travel as; the dialect casts each
// parameter from TEXT.
func textArgs(args []any) []any {
	out := make([]any, len(args))
	for i, a := range args {
		if s, ok := a.(string); ok {
			out[i] = s
		} else {
			out[i] = fmt.Sprint(a)
		}
	}
	return out
}

// numberParams turns the `?` placeholders into $1, $2, ... in order. A `?` in a
// string literal or a quoted name is text: a regex like colou?r keeps it.
func numberParams(query string) string {
	var b strings.Builder
	n := 0
	var quote byte // the quote that is open, or 0
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch {
		case quote != 0:
			b.WriteByte(c)
			if c == quote {
				if i+1 < len(query) && query[i+1] == quote { // a doubled quote is inside the literal
					i++
					b.WriteByte(quote)
				} else {
					quote = 0
				}
			}
		case c == '\'' || c == '"':
			quote = c
			b.WriteByte(c)
		case c == '?':
			n++
			fmt.Fprintf(&b, "$%d", n)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// queryStats accumulates what QueryStatsSnapshot reports and resets.
type queryStats struct {
	mu                sync.Mutex
	count, errs, rows int64
	sumMs, maxMs      float64
}

func (q *queryStats) record(d time.Duration, rows int, err error) {
	ms := float64(d) / float64(time.Millisecond)
	q.mu.Lock()
	defer q.mu.Unlock()
	q.count++
	q.rows += int64(rows)
	q.sumMs += ms
	q.maxMs = max(q.maxMs, ms)
	if err != nil {
		q.errs++
	}
}

func (s *store) QueryStatsSnapshot() live.QueryStatsSnapshot {
	q := &s.qstats
	q.mu.Lock()
	defer q.mu.Unlock()
	snap := live.QueryStatsSnapshot{Count: q.count, Errors: q.errs, Rows: q.rows, MaxMs: q.maxMs}
	if q.count > 0 {
		snap.MeanMs = q.sumMs / float64(q.count)
	}
	q.count, q.errs, q.rows, q.sumMs, q.maxMs = 0, 0, 0, 0, 0
	return snap
}
