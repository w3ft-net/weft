// Package postgres is the Postgres dialect of the log store: the SQL the planner
// renders for an engine that is Postgres, whether it runs natively or as PGlite.
// It spells no driver and knows nothing of how the SQL is run.
//
// It declines the features whose Postgres spelling would be long or would not
// match DuckDB's answers (TryCast, Split, Lists, JSON, Lines, Aggregates, Spans):
// a stage that needs one runs in compute. A method of a declined feature is never
// asked for; it returns a call to a function that does not exist, so a planner
// that asked anyway fails in the store, loudly, instead of answering wrongly.
//
// A build registers it before it reads its flags:
//
//	dialect.Register(postgres.Dialect)
package postgres

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/w3ft-net/weft/backends/logs/dialect"
)

// Dialect is the Postgres dialect, registered as "postgres".
var Dialect dialect.Dialect = pg{}

type pg struct{}

func (pg) Name() string { return "postgres" }

func (pg) Supports(f dialect.Feature) bool {
	switch f {
	case dialect.Regex, dialect.ListIndex, dialect.ByteLen:
		return true
	}
	return false
}

// unsupported is what a declined method returns.
func unsupported(what string) string { return "weft_postgres_unsupported_" + what + "()" }

func (pg) StringLit(s string) string                { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
func (pg) And(l, r string) string                   { return l + " AND " + r }
func (pg) Or(l, r string) string                    { return l + " OR " + r }
func (pg) Not(x string) string                      { return "NOT " + x }
func (pg) IsNull(x string) string                   { return x + " IS NULL" }
func (pg) CastText(x string) string                 { return "CAST(" + x + " AS TEXT)" }
func (pg) CastInt64(x string) string                { return "CAST(" + x + " AS BIGINT)" }
func (pg) BoolLit(b bool) string                    { return strconv.FormatBool(b) }
func (pg) Append(args ...string) string             { return strings.Join(args, " || ") }
func (pg) Cmp(op dialect.CmpOp, l, r string) string { return l + " " + string(op) + " " + r }
func (pg) Coalesce(args ...string) string           { return "COALESCE(" + strings.Join(args, ", ") + ")" }
func (pg) Concat(args ...string) string             { return "concat(" + strings.Join(args, ", ") + ")" }
func (pg) ConcatWS(sep string, args ...string) string {
	return "concat_ws(" + sep + ", " + strings.Join(args, ", ") + ")"
}

func (pg) Case(whens [][2]string, els string) string {
	var b strings.Builder
	b.WriteString("CASE")
	for _, w := range whens {
		b.WriteString(" WHEN " + w[0] + " THEN " + w[1])
	}
	return b.String() + " ELSE " + els + " END"
}

// Parameters travel as text and arrive as `?`; the store's executor numbers
// them. Each is cast to TEXT first, so Postgres never infers its type from the
// cast around it: a driver binds every one the same way.
func (pg) TimestampParam() string { return "CAST(CAST(? AS TEXT) AS TIMESTAMP)" }

func (pg) TypedParam(t dialect.ParamType) string {
	if t == dialect.ParamInt64 {
		return "CAST(CAST(? AS TEXT) AS BIGINT)"
	}
	return "CAST(? AS TEXT)"
}

// Regex is Postgres's ~ operator, which finds the pattern anywhere in col, as
// grep does. Postgres reads the pattern as an ARE, not RE2: the two agree on what
// users write, and part at lookaround and a few escapes.
func (d pg) Regex(col, pattern string, ignoreCase bool) string {
	op := " ~ "
	if ignoreCase {
		op = " ~* "
	}
	return col + op + d.StringLit(pattern)
}

// ListIndex is element n of list, counting from 1, or from the end for a
// negative n.
func (pg) ListIndex(list string, n int) string {
	if n < 0 {
		return fmt.Sprintf("(%s)[cardinality(%s) + %d]", list, list, n+1)
	}
	return fmt.Sprintf("(%s)[%d]", list, n)
}

func (pg) ByteLen(x string) string { return "octet_length(" + x + ")" }

// The rest are of features this dialect declines.

func (pg) TryCastInt64(string) string           { return unsupported("try_cast") }
func (pg) TryCastDouble(string) string          { return unsupported("try_cast") }
func (pg) EpochNs(string) string                { return unsupported("aggregates") }
func (pg) FirstBy(string, string) string        { return unsupported("aggregates") }
func (pg) NumericSortKey(string) string         { return unsupported("aggregates") }
func (pg) Split(string, string) string          { return unsupported("split") }
func (pg) ListElement(string, int) string       { return unsupported("lists") }
func (pg) ListFrom(string, int) string          { return unsupported("lists") }
func (pg) ListRange(string, int, int) string    { return unsupported("lists") }
func (pg) ListFlatten(...string) string         { return unsupported("lists") }
func (pg) ListJoin(string, string) string       { return unsupported("lists") }
func (pg) ListLen(string) string                { return unsupported("lists") }
func (pg) SplitLines(string) string             { return unsupported("lines") }
func (pg) JSONExtract(string, string) string    { return unsupported("json") }
func (pg) JSONAsNumber(string, string) string   { return unsupported("json") }
func (pg) JSONAsBool(string, string) string     { return unsupported("json") }
func (pg) JSONAsString(string, string) string   { return unsupported("json") }
func (pg) JSONIsObject(string) string           { return unsupported("json") }
func (pg) JSONObject(...string) string          { return unsupported("json") }
func (pg) JSONOf(string) string                 { return unsupported("json") }
func (pg) JSONText(string, string, bool) string { return unsupported("json") }
func (pg) JSONKindIs(string, string, ...dialect.JSONKind) string {
	return unsupported("json")
}
func (pg) RenderSpans(dialect.SpanQuery) string { return unsupported("spans") }
