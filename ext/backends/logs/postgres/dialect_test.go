package postgres

import (
	"strings"
	"testing"
	"time"

	"github.com/w3ft-net/weft/backends/logs/dialect"
	"github.com/w3ft-net/weft/planner"
	"github.com/w3ft-net/weft/shape/shapetest"
)

func TestSpelling(t *testing.T) {
	d := Dialect
	for _, c := range []struct{ name, got, want string }{
		{"string literal", d.StringLit("it's"), "'it''s'"},
		{"regex", d.Regex("raw", "time(out)?", false), "raw ~ 'time(out)?'"},
		{"regex, any case", d.Regex("raw", "timeout", true), "raw ~* 'timeout'"},
		{"list index", d.ListIndex("fields", 2), "(fields)[2]"},
		{"list index from the end", d.ListIndex("fields", -1), "(fields)[cardinality(fields) + 0]"},
		{"timestamp parameter", d.TimestampParam(), "CAST(CAST(? AS TEXT) AS TIMESTAMP)"},
		{"int parameter", d.TypedParam(dialect.ParamInt64), "CAST(CAST(? AS TEXT) AS BIGINT)"},
		{"text parameter", d.TypedParam(dialect.ParamText), "CAST(? AS TEXT)"},
		{"byte length", d.ByteLen("raw"), "octet_length(raw)"},
		{"concat", d.Concat("a", "b"), "concat(a, b)"},
		{"comparison", d.Cmp(dialect.GE, "ts", "x"), "ts >= x"},
	} {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
}

// The features it declines are the ones whose methods return the marker, and
// the ones it has are spelled.
func TestDeclinedFeaturesAreNotSpelled(t *testing.T) {
	d := Dialect
	for f, has := range map[dialect.Feature]bool{
		dialect.Regex: true, dialect.ListIndex: true, dialect.ByteLen: true,
		dialect.TryCast: false, dialect.Split: false, dialect.Lists: false, dialect.JSON: false,
		dialect.Lines: false, dialect.Aggregates: false, dialect.Spans: false,
	} {
		if d.Supports(f) != has {
			t.Errorf("Supports(%d) = %v, want %v", f, !has, has)
		}
	}
	for name, sql := range map[string]string{
		"try_cast":   d.TryCastDouble("x"),
		"aggregates": d.FirstBy("x", "ORDER BY y"),
		"lists":      d.ListLen("x"),
		"lines":      d.SplitLines("x"),
		"json":       d.JSONText("payload", "$.a", false),
		"spans":      d.RenderSpans(dialect.SpanQuery{}),
	} {
		if !strings.Contains(sql, "weft_postgres_unsupported_"+name) {
			t.Errorf("a declined %s method returned %q", name, sql)
		}
	}
}

func plan(t *testing.T, pipeline string) *planner.QueryPlan {
	t.Helper()
	planner.SetDialects(planner.Dialects{Live: Dialect, Archive: Dialect})
	t.Cleanup(func() { planner.SetDialects(planner.Dialects{}) })
	p, err := planner.Plan("cat /log/acme/api/main.log | "+pipeline, shapetest.Group(1), "", time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("%s: %v", pipeline, err)
	}
	return p
}

// What the tour's shard can answer itself and what it leaves to compute. A
// stage the dialect declines runs in compute, and the shard's SQL holds nothing
// the dialect cannot run.
func TestPlan_WhatPushesAndWhatDoesNot(t *testing.T) {
	for _, c := range []struct {
		pipeline string
		sql      string // in the shard's SQL; empty: nothing to look for
		compute  bool   // some stage is left to compute
	}{
		{"grep timeout", "raw ~ 'timeout'", false},
		{"grep -i timeout", "raw ~* 'timeout'", false},
		{"awk '$2 > 5'", "", true},
		{"jq 'select(.level == \"error\")'", "", true},
		{"sort -n | tail -n 1", "", true},
		{"wc -l", "", true},
	} {
		p := plan(t, c.pipeline)
		t.Logf("%-40s compute=%v\n\t%s", c.pipeline, p.ComputeStages, p.DirectShardSQL)
		if c.sql != "" && !strings.Contains(p.DirectShardSQL, c.sql) {
			t.Errorf("%s: SQL lacks %q:\n%s", c.pipeline, c.sql, p.DirectShardSQL)
		}
		if got := len(p.ComputeStages)+len(p.RowStages) > 0; got != c.compute {
			t.Errorf("%s: compute stages %v, row stages %v; want compute=%v", c.pipeline, p.ComputeStages, p.RowStages, c.compute)
		}
		if strings.Contains(p.DirectShardSQL, "weft_postgres_unsupported_") {
			t.Errorf("%s: the shard's SQL asks for a declined feature:\n%s", c.pipeline, p.DirectShardSQL)
		}
	}
}
