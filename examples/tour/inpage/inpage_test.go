package inpage

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/w3ft-net/weft/coordinator"
	"github.com/w3ft-net/weft/ext/backends/logs/postgres"
	"github.com/w3ft-net/weft/identity/open"
	pb "github.com/w3ft-net/weft/proto/weftpb"
	"github.com/w3ft-net/weft/shape"
	"github.com/w3ft-net/weft/shell"
)

func waitFor(t *testing.T, ctx context.Context, what string, ok func() bool) {
	t.Helper()
	for !ok() {
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func TestStack_QueriesWhatItIngested(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	s, err := Start(ctx, Config{Driver: postgres.Driver(connect(t)), HeartbeatInterval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	// The shard is launched by the bucket, heartbeats, and is promoted: wait for it
	// as a client would, by what the coordinator says.
	waitFor(t, ctx, "a shard to be ingesting", func() bool { return s.Coord.Provisioner.TotalIngesting() >= 1 })

	// IngestStream does this for a service it has not seen: name its namespace and
	// assign the service to the bucket's shards.
	ns, err := s.Stores.Sources.FindOrCreateNamespace(shape.Added{}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Coord.Provisioner.OnboardService(ns.ID, "api"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var rows []coordinator.Row
	for i, line := range []string{"GET /a 200", "GET /b timeout", "POST /c 500"} {
		rows = append(rows, coordinator.Row{Added: shape.Added{}, LogRow: &pb.LogRow{
			Raw: line, TsUnixNs: now.Add(time.Duration(i) * time.Second).UnixNano(), Namespace: "acme", Service: "api", Kind: "main",
		}})
	}
	s.Coord.Ingest.Write(rows)

	var out string
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := s.Coord.Execute(ctx, "cat /log/acme/api/main.log | grep timeout", coordinator.TimeRange{Start: now.Add(-time.Hour), End: now.Add(time.Hour)}, open.Principal{User: "guest"})
		if err == nil {
			d, derr := res.Drain(ctx)
			if derr == nil {
				out = d.Text
				for _, r := range d.Rows {
					out += r.Raw + "\n"
				}
				if strings.Contains(out, "timeout") {
					break
				}
			} else {
				err = derr
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no result before the deadline; last error %v, output %q", err, out)
		}
		time.Sleep(2 * time.Second)
	}
	if !strings.Contains(out, "GET /b timeout") || strings.Contains(out, "GET /a") {
		t.Errorf("grep timeout = %q", out)
	}
}

// The shell's own client, over the api's handler, reads what was ingested: the
// path the page takes.
func TestStack_TheShellQueriesThroughTheAPI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	s, err := Start(ctx, Config{Driver: postgres.Driver(connect(t)), HeartbeatInterval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	waitFor(t, ctx, "a shard to be ingesting", func() bool { return s.Coord.Provisioner.TotalIngesting() >= 1 })

	ns, err := s.Stores.Sources.FindOrCreateNamespace(shape.Added{}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Coord.Provisioner.OnboardService(ns.ID, "api"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var rows []coordinator.Row
	for i, line := range []string{"GET /a 200", "GET /b timeout", "POST /c 500"} {
		rows = append(rows, coordinator.Row{Added: shape.Added{}, LogRow: &pb.LogRow{
			Raw: line, TsUnixNs: now.Add(time.Duration(i) * time.Second).UnixNano(), Namespace: "acme", Service: "api", Kind: "main",
		}})
	}
	s.Coord.Ingest.Write(rows)

	client := &shell.ExecClient{BaseURL: "http://stack", Headers: func() map[string]string { return nil }, Transport: s.Transport()}
	var got []string
	waitFor(t, ctx, "the rows to be queryable", func() bool {
		res, err := client.Query(ctx, "cat /log/acme/api/main.log | grep -v GET", "1h..", nil)
		if err != nil {
			t.Logf("query: %v", err)
			return false
		}
		got = nil
		for _, r := range res.Rows {
			got = append(got, r.Raw)
		}
		return len(got) > 0
	})
	if len(got) != 1 || got[0] != "POST /c 500" {
		t.Errorf("grep -v GET = %q", got)
	}
}

// The tour's own seed and producer, over the api and an ingest stream with a
// minted token: the sources are discovered, configured, and their lines read back.
func TestStack_SeedLoomFeedsTheTour(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s, err := Start(ctx, Config{Driver: postgres.Driver(connect(t)), HeartbeatInterval: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	waitFor(t, ctx, "a shard to be ingesting", func() bool { return s.Coord.Provisioner.TotalIngesting() >= 1 })

	if err := s.SeedLoom(ctx, t.Logf); err != nil {
		t.Fatal(err)
	}

	client := &shell.ExecClient{BaseURL: "http://stack", Headers: func() map[string]string { return nil }, Transport: s.Transport()}
	for _, app := range []string{"api", "edge", "worker"} {
		var n int
		waitFor(t, ctx, app+" lines to be queryable", func() bool {
			res, err := client.Query(ctx, "cat /log/loom/"+app+"/main.log", "1h..", nil)
			if err != nil {
				t.Logf("query %s: %v", app, err)
				return false
			}
			n = len(res.Rows)
			return n > 0
		})
		t.Logf("%s: %d rows", app, n)
	}

	// The schema the seed configured is applied by the producer, as weftd does: the
	// trace id and level are columns, not just text in the line.
	var got []string
	waitFor(t, ctx, "extracted trace ids and levels", func() bool {
		res, err := client.Query(ctx, "cat /log/loom/prod/api/main.log | tail -5 | awk '{print TRACE_ID, LEVEL}'", "1h..", nil)
		if err != nil {
			return false
		}
		got = nil
		for _, r := range res.Rows {
			got = append(got, r.Raw)
		}
		return len(got) == 5 && !strings.Contains(strings.Join(got, ""), "  ") && strings.TrimSpace(got[0]) != ""
	})
	for _, g := range got {
		f := strings.Fields(g)
		if len(f) != 2 || len(f[0]) != 32 {
			t.Errorf("TRACE_ID LEVEL = %q, want a 32-character trace id and a level", g)
		}
	}

	// The seed saved /bin/scan three times; `git` reads that history, as the tour's
	// lessons do.
	res, err := client.Query(ctx, "git log --oneline -- /bin/scan", "1h..", nil)
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	for _, r := range res.Rows {
		log = append(log, r.Raw)
	}
	if len(log) != 3 || !strings.Contains(log[0], "Update bin/scan") || !strings.Contains(log[2], "Create bin/scan") {
		t.Errorf("git log --oneline -- /bin/scan = %q, want three commits, newest an update and oldest a create", log)
	}
	res, err = client.Query(ctx, "git log -p -- /bin/scan | grep '^+' | head -3", "1h..", nil)
	if err != nil || len(res.Rows) == 0 {
		t.Errorf("git log -p -- /bin/scan | grep: %v, %d rows", err, len(res.Rows))
	}
}
