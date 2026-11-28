package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/w3ft-net/weft/backends/logs/live"
	pb "github.com/w3ft-net/weft/proto/weftpb"
	"github.com/w3ft-net/weft/shape"
	"github.com/w3ft-net/weft/shard"
)

// baseColumns are the logs table's columns before the layout's partition
// columns, as shard.DuckDBShard has them.
var baseColumns = []string{
	"raw", "fields", "ts", "level", "namespace", "service", "kind",
	"instance", "payload", "deployment", "env", "version",
	"region", "cluster", "k8s_namespace", "pod", "container", "node",
	"trace_id", "span_name", "span_id", "parent_span_id", "duration_ns",
	"event_id", "line_no",
}

const createTemplate = `
CREATE TABLE IF NOT EXISTS logs (
    raw            TEXT,
    fields         TEXT[],
    ts             TIMESTAMP,
    level          TEXT,
    namespace      TEXT,
    service        TEXT,
    kind           TEXT,
    instance       TEXT,
    payload        JSON,
    deployment     TEXT,
    env            TEXT,
    version        TEXT,
    region         TEXT,
    cluster        TEXT,
    k8s_namespace  TEXT,
    pod            TEXT,
    container      TEXT,
    node           TEXT,
    trace_id       TEXT,
    span_name      TEXT,
    span_id        TEXT,
    parent_span_id TEXT,
    duration_ns    BIGINT,
    event_id       UUID,
    line_no        INTEGER
    partitionDDL
)`

// createDDL is the logs table for a layout: the base columns, then one column per
// partition column, typed as the layout declares.
func createDDL(l shape.Layout) string {
	var b strings.Builder
	for _, c := range l.Columns {
		fmt.Fprintf(&b, ",\n    %s %s", c.Name, c.Type.SQL())
	}
	return strings.Replace(createTemplate, "\n    partitionDDL", b.String(), 1)
}

// maxParams is Postgres's bound on the parameters of one statement.
const maxParams = 65535

func (s *store) Ingest(ctx context.Context, rows []*pb.LogRow, rec live.IngestRecorder) error {
	return s.IngestBatch(ctx, live.Batch{Rows: rows}, rec)
}

// IngestBatch stores a batch in one transaction: a batch is stored whole or not
// at all, so a caller that retries one finds none of its rows already there.
func (s *store) IngestBatch(ctx context.Context, b live.Batch, rec live.IngestRecorder) error {
	if len(b.Rows) == 0 {
		return nil
	}
	var partition []any
	switch {
	case b.PartitionValues != nil || len(s.layout.Columns) == 0:
		var err error
		if partition, err = s.layout.Parse(b.PartitionValues); err != nil {
			return s.ingestFailed(err, rec)
		}
	case !s.layout.IsLegacy():
		return s.ingestFailed(fmt.Errorf("layout %s: batch carries no partition values", s.layout.Fingerprint), rec)
	}
	if err := s.insert(ctx, partition, b.Rows); err != nil {
		return s.ingestFailed(err, rec)
	}
	s.rows.Add(int64(len(b.Rows)))
	s.facts.Observe(partition, b.Rows)
	if rec != nil {
		rec.ResetIngestFailures(s.id)
	}
	return nil
}

// ingestFailed reports a failure to rec and names it with the shard and its
// consecutive count, as the DuckDB store does.
func (s *store) ingestFailed(err error, rec live.IngestRecorder) error {
	if rec == nil {
		return err
	}
	count, threshold := rec.RecordIngestFailure(s.id)
	if count >= threshold {
		return fmt.Errorf("ingest failed on shard %s (%d/%d consecutive, shard will degrade out of write routing): %w", s.id, count, threshold, err)
	}
	return fmt.Errorf("ingest failed on shard %s (%d/%d consecutive): %w", s.id, count, threshold, err)
}

// insert writes rows in chunks of a multi-row INSERT, under one transaction.
// partition is the batch's typed partition values; nil means the batch carried
// none, and the legacy layout's one column is read from each row.
func (s *store) insert(ctx context.Context, partition []any, rows []*pb.LogRow) error {
	cols := append([]string(nil), baseColumns...)
	for _, c := range s.layout.Columns {
		cols = append(cols, c.Name)
	}
	perChunk := min(1000, maxParams/len(cols))

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()
	for lo := 0; lo < len(rows); lo += perChunk {
		chunk := rows[lo:min(lo+perChunk, len(rows))]
		var q strings.Builder
		q.WriteString("INSERT INTO logs (" + strings.Join(cols, ", ") + ") VALUES ")
		args := make([]any, 0, len(chunk)*len(cols))
		for i, r := range chunk {
			if i > 0 {
				q.WriteString(", ")
			}
			q.WriteString(placeholders(len(args), cols))
			a, err := rowArgs(r, partition)
			if err != nil {
				return err
			}
			args = append(args, a...)
		}
		if _, err := tx.ExecContext(ctx, q.String(), args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// placeholders is one row's (…) of the VALUES list, numbered after the first
// parameters. Three columns are bound as text and cast, because a driver cannot
// bind an array, JSON or UUID the same way as another's.
func placeholders(first int, cols []string) string {
	var b strings.Builder
	b.WriteByte('(')
	for i, col := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		p := first + i + 1
		switch col {
		case "fields":
			fmt.Fprintf(&b, "CAST(CAST($%d AS TEXT) AS TEXT[])", p)
		case "payload":
			fmt.Fprintf(&b, "CAST(CAST($%d AS TEXT) AS JSON)", p)
		case "event_id":
			fmt.Fprintf(&b, "CAST(CAST($%d AS TEXT) AS UUID)", p)
		default:
			fmt.Fprintf(&b, "$%d", p)
		}
	}
	b.WriteByte(')')
	return b.String()
}

// rowArgs are one row's values in baseColumns order, then the partition's.
func rowArgs(r *pb.LogRow, partition []any) ([]any, error) {
	payload := "{}"
	if len(r.PayloadJson) > 0 {
		payload = clean(string(r.PayloadJson))
	}
	kind := r.Kind
	if kind == "" {
		kind = "main"
	}
	// A one-line event or JSON row carries no event_id: both columns are NULL.
	var eventID, lineNo any
	if r.EventId != "" {
		eventID, lineNo = clean(r.EventId), int64(r.LineNo)
	}
	raw := clean(r.Raw)
	args := []any{
		raw,
		arrayLiteral(shard.AwkFields(raw)),
		time.Unix(0, r.TsUnixNs).UTC(),
		clean(r.Level), clean(r.Namespace), clean(r.Service), clean(kind), clean(r.Instance),
		payload,
		clean(r.Deployment), clean(r.Env), clean(r.Version), clean(r.Region), clean(r.Cluster),
		clean(r.K8SNamespace), clean(r.Pod), clean(r.Container), clean(r.Node),
		clean(r.TraceId), clean(r.SpanName), clean(r.SpanId), clean(r.ParentSpanId),
		r.DurationNs,
		eventID, lineNo,
	}
	if partition == nil {
		args = append(args, r.CustomerId) // the legacy layout's one partition column
	}
	return append(args, partition...), nil
}

// clean is s as Postgres can hold it: no NUL, and valid UTF-8. A line that
// had either would otherwise fail the whole batch it arrived in.
func clean(s string) string {
	if utf8.ValidString(s) && !strings.ContainsRune(s, 0) {
		return s
	}
	return strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "�")
}

// arrayLiteral is fields as a Postgres text[] literal.
func arrayLiteral(fields []string) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('"')
		b.WriteString(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(f))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}
