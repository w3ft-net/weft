//go:build e2e

// Package e2e drives the tour stack end to end: the seed, the producer and the
// api in containers, every call across the wire the way the web app makes it. It
// walks the whole tour with the lines the browser would report, after checking
// that each lesson's command works against the seeded data.
//
//	docker compose up -d --build
//	go test -tags e2e ./e2e/ -v -timeout=20m
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// These match docker-compose.yml.
const (
	apiURL    = "http://localhost:28080"
	healthURL = "http://localhost:29021/health"
	basicUser = "tour"
	basicPass = "tour"
)

type tourState struct {
	Step              string `json:"step"`
	Dismissed         bool   `json:"dismissed"`
	Prompt            string `json:"prompt"`
	Action            string `json:"action"`
	PendingGraduation bool   `json:"pending_graduation"`
}

func TestTour_SeededStackWalksToGraduation(t *testing.T) {
	requireStack(t)
	waitSeeded(t)

	if st := state(t); st.Step != "welcome" || st.Dismissed {
		t.Fatalf("a fresh stack's tour is at %+v", st)
	}
	for _, step := range []string{"welcome", "namespaces", "dashboards"} {
		call(t, "POST", "/api/tour/advance", map[string]string{"step": step}, 200)
	}

	// The first lines of the tour need nothing but a shard serving the producer's
	// lines: wait for the api's log to be queryable, then pull a trace ID out of it
	// the way the lesson does.
	var traceID string
	waitFor(t, 5*time.Minute, "the api's checkout lines to be queryable", func() bool {
		out := query(t, "tail /log/loom/prod/api/main.log | grep ' checkout ' | awk '{print TRACE_ID}'")
		if m := regexp.MustCompile(`\b[0-9a-f]{32}\b`).FindString(out); m != "" {
			traceID = m
			return true
		}
		return false
	})

	for {
		st := state(t)
		if st.Step == "graduate" {
			break
		}
		if !strings.HasPrefix(st.Step, "shell-") {
			t.Fatalf("the tour left the lessons at %q", st.Step)
		}
		line := st.Action
		if st.Step == "shell-trace" {
			line = "trace --id " + traceID
		}
		// The lesson's command must work against the seeded data, not just match.
		if !strings.HasPrefix(line, "vim ") && !strings.Contains(line, "tail -f") && st.Step != "shell-trace" &&
			!strings.HasPrefix(line, "clipboard") && !strings.HasPrefix(line, "dashboard") && !strings.Contains(line, "chart") {
			if out := query(t, line); !strings.HasPrefix(out, "200") {
				t.Fatalf("lesson %s: %q failed: %s", st.Step, line, out)
			}
		}
		report(t, line, 0, "")
		if st.Step == "shell-trace" || strings.Contains(line, "chart") {
			report(t, line, 0, "modal_closed")
		}
		if next := state(t); next.Step == st.Step {
			t.Fatalf("running %q did not advance %s", line, st.Step)
		}
	}

	call(t, "POST", "/api/tour/advance", map[string]string{"step": "graduate"}, 200)
	if st := state(t); st.Step != "done" || !st.PendingGraduation {
		t.Fatalf("after graduating: %+v", st)
	}
	call(t, "POST", "/api/tour/graduation-seen", nil, 204)
	if state(t).PendingGraduation {
		t.Fatal("the graduation banner returned after it was dismissed")
	}
}

func TestTour_RefusesARequestWithoutTheCredential(t *testing.T) {
	requireStack(t)
	for _, path := range []string{"/api/tour", "/api/sources"} {
		resp, err := http.Get(apiURL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("GET %s without a credential = %d, want 401", path, resp.StatusCode)
		}
	}
}

// waitSeeded waits for the seed to finish: the producer's lines have made the
// sources, and the seed has written the files the lessons read.
func waitSeeded(t *testing.T) {
	t.Helper()
	waitFor(t, 10*time.Minute, "the seed to write its files", func() bool {
		for _, p := range []string{"/bin/scan", "/cron.d/loom/error-rate", "/etc/dashboards/prod.yaml", "/etc/notify.yaml"} {
			if code, _ := get(t, "/api/fs/read?path="+url.QueryEscape(p)); code != 200 {
				return false
			}
		}
		return true
	})
}

func requireStack(t *testing.T) {
	t.Helper()
	waitFor(t, 3*time.Minute, "the stack (docker compose up -d --build)", func() bool {
		hc, err := http.Get(healthURL)
		if err != nil {
			return false
		}
		hc.Body.Close()
		code, _ := get(t, "/api/sources")
		return hc.StatusCode == 200 && code == 200
	})
}

func waitFor(t *testing.T, d time.Duration, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(d); ; time.Sleep(3 * time.Second) {
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func get(t *testing.T, path string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", apiURL+path, nil)
	req.SetBasicAuth(basicUser, basicPass)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func call(t *testing.T, method, path string, body any, want int) []byte {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, apiURL+path, rd)
	req.SetBasicAuth(basicUser, basicPass)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, resp.StatusCode, want, out)
	}
	return out
}

func state(t *testing.T) tourState {
	t.Helper()
	var st tourState
	if err := json.Unmarshal(call(t, "GET", "/api/tour", nil, 200), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

// report is what the browser's shell posts when a line finishes.
func report(t *testing.T, line string, exit int, event string) {
	t.Helper()
	body := map[string]any{"pipeline": line, "exit_code": exit}
	if event != "" {
		body["event"] = event
	}
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", apiURL+"/api/shell/builtin", bytes.NewReader(b))
	req.SetBasicAuth(basicUser, basicPass)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("report %q: %v", line, err)
	}
	resp.Body.Close()
}

// query runs a pipeline through the api's shell and returns "<status> <body>".
func query(t *testing.T, pipeline string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"pipeline": pipeline, "range": "1h.."})
	req, _ := http.NewRequest("POST", apiURL+"/api/shell/exec", bytes.NewReader(b))
	req.SetBasicAuth(basicUser, basicPass)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Sprintf("0 %v", err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return fmt.Sprintf("%d %s", resp.StatusCode, out)
}
