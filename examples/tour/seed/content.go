// Package seed fills a stack with the Loom Inc demo the tour walks through:
// the namespace and its two env tokens, a set of scripts, crons, a dashboard
// and the notification config, written as files through the api's filesystem
// endpoint (so each lands with history, as a user's edit would), and the
// schema of the three services once the producer's first lines have arrived.
package seed

import "github.com/w3ft-net/weft/cronauthor"

// Namespace is the demo's one namespace, and its name in every path below.
const Namespace = "loom"

// Apps are the three services each env runs.
var Apps = []string{"api", "worker", "edge"}

// Envs are the two envs the producer feeds, each with its own agent token.
var Envs = []string{"prod", "sand"}

const (
	apiLog  = "/log/loom/prod/api/main.log"
	hostLog = "/log/loom/prod/loom-producer/host.log"
)

// File is one path and the versions written to it in order, so `git log` has a
// history to show.
type File struct {
	Path     string
	Versions []Version
}

// Version is one write: the content and what the commit says.
type Version struct {
	Content string
	Message string
}

func cron(schedule, pipeline string) string { return cronauthor.Serialize(schedule, pipeline, true) }

// Files is every file the seed writes, in the order it writes them. Crons come
// before the dashboard that names them.
func Files() []File {
	return []File{
		{"/bin/scan", []Version{
			{"cat " + apiLog + " | grep -i error | wc -l", "initial pass: case-insensitive grep"},
			{"cat " + apiLog + " | grep ERROR | wc -l", "tighten to exact ERROR match"},
			{"cat " + apiLog + " | awk 'LEVEL == \"ERROR\"' | head -100 | wc -l", "use awk so the shards filter server-side"},
		}},
		{"/bin/count_errors", []Version{
			{"cat /log/$1 | grep ERROR | wc -l", "count ERROR lines in any log"},
			{"cat /log/$1 | awk 'LEVEL == \"ERROR\"' | wc -l", "switch to awk for pushdown"},
		}},
		{"/bin/mem_history", []Version{
			{"tail -n 100 " + hostLog + " | jq '.memory.pct'", "quick memory dump"},
			{"tail -n 360 " + hostLog + " | jq '{ts: $ts, pct: .memory.pct}'", "add the timestamp"},
			{"tail -n 360 $1 | jq '{ts: $ts, pct: .memory.pct}'", "take the path as $1 so it works for any host log"},
		}},
		{"/bin/severity", []Version{{`#!/usr/bin/lua
-- Weighted severity sum from a log stream. ERROR=1, WARN=0.1.
local total = 0
for line in lines() do
  if line:find("ERROR") then total = total + 1
  elseif line:find("WARN") then total = total + 0.1
  end
end
print(string.format("%.1f", total))
`, "lua-driven severity weighting"}}},
		{"/bin/status.lua", []Version{{`-- Tally HTTP status codes from request lines, ascending order.
local counts = {}
for line in lines() do
  local code = line:match("status=(%d+)")
  if code then counts[code] = (counts[code] or 0) + 1 end
end
local keys = {}
for k in pairs(counts) do keys[#keys+1] = k end
table.sort(keys)
for _, k in ipairs(keys) do print(k, counts[k]) end
`, "lua via the .lua extension; no shebang needed"}}},
		{"/cron.d/loom/error-rate", []Version{
			{cron("every 1m", "tail -n 500 "+apiLog+" | grep ERROR | wc -l | alert above 50"), "5m error count with a low threshold"},
			{cron("every 1m", "tail -n 2000 "+apiLog+" | grep ERROR | wc -l | alert above 200"), "widen the window to reduce flapping"},
			{cron("every 1m", "tail -n 2000 "+apiLog+" | awk 'LEVEL == \"ERROR\"' | wc -l | alert above 200"), "switch to awk for shard pushdown"},
		}},
		{"/cron.d/loom/mem-pressure", []Version{
			{cron("every 1m", "tail -n 12 "+hostLog+" | jq '.memory.pct' | alert above 80"), "basic memory threshold"},
			{cron("every 1m", "tail -n 12 "+hostLog+" | jq -c '{host: $host, pct: .memory.pct}' | alert above 70 -v .pct -t .host"), "lower to 70 and tag the host so alerts identify the box"},
		}},
		{"/etc/dashboards/prod.yaml", []Version{{`title: Production overview
sections:
  - title: Errors
    tiles:
      - kind: sparkline
        cron: loom/error-rate
        title: Error count (5m)
        size: lg
      - kind: counter
        cron: loom/error-rate
        title: Current errors
        size: sm
  - title: Memory
    tiles:
      - kind: gauge
        cron: loom/mem-pressure
        title: Memory pressure
        size: md
        max: 100
`, "production overview"}}},
		{"/etc/notify.yaml", []Version{{`system:
  email:
    - "ops@loom.test"

ops:
  webhook:
    - "https://hooks.loom.test/weft/ops"
  email:
    - "ops@loom.test"
    - "kai@loom.test"

oncall:
  webhook:
    - url: "https://hooks.loom.test/weft/oncall"
      headers:
        X-Signing-Secret: "${secrets.oncall_signing}"
  email:
    - "oncall@loom.test"
`, "alert targets"}}},
	}
}

// Secrets are the values notify.yaml refers to as ${secrets.NAME}. They must
// exist before the document that names them is saved.
var Secrets = map[string]string{"oncall_signing": "loom-demo-secret"}

// Schema is what the three services' lines parse as: a timestamp, a level and
// (for the tour's trace lesson) a trace ID, then the rest of the line.
type Schema struct {
	TimestampField  string `json:"timestamp_field"`
	TimestampFormat string `json:"timestamp_format"`
	LevelField      string `json:"level_field"`
	TraceIDField    string `json:"trace_id_field"`
	FieldSeparator  string `json:"field_separator,omitempty"`
}

// LoomSchema is the one schema every Loom service uses.
var LoomSchema = Schema{
	TimestampField:  "1",
	TimestampFormat: "2006-01-02T15:04:05.000Z",
	LevelField:      "2",
	TraceIDField:    "3",
}
