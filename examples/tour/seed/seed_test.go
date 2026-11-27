package seed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w3ft-net/weft/cronauthor"
	"github.com/w3ft-net/weft/examples/tour/tour"
)

// fakeAPI is just enough of the api's routes to watch the seed work: a map for
// the filesystem and a source that turns up pending after its first poll.
type fakeAPI struct {
	mu         sync.Mutex
	files      map[string]string
	writes     map[string]int
	tokens     int
	configured map[string]bool
	polls      int
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, p, ok := r.BasicAuth(); !ok || u != "weft" || p != "pw" {
		http.Error(w, "no", 401)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /api/namespaces", "PUT /api/secrets":
	case "POST /api/tokens":
		f.tokens++
		w.WriteHeader(201)
		json.NewEncoder(w).Encode(map[string]string{"token": "wft_x" + strings.Repeat("0", f.tokens)})
	case "GET /api/sources":
		var out []Source
		for a := range f.configured {
			out = append(out, Source{Namespace: Namespace, Service: a, Status: "active"})
		}
		json.NewEncoder(w).Encode(out)
	case "GET /api/sources/pending":
		f.polls++
		var out []Pending
		if f.polls > 1 {
			for _, a := range Apps {
				if !f.configured[a] {
					out = append(out, Pending{Service: a, Status: "pending"})
				}
			}
		}
		json.NewEncoder(w).Encode(out)
	case "GET /api/fs/read":
		c, ok := f.files[r.URL.Query().Get("path")]
		if !ok {
			http.Error(w, "not found", 404)
			return
		}
		w.Write([]byte(c))
	case "PUT /api/fs/write":
		var req struct{ Path, Content string }
		json.NewDecoder(r.Body).Decode(&req)
		// A cron or dashboard needs the sources to exist first.
		if strings.HasPrefix(req.Path, "/cron.d/") && len(f.configured) < len(Apps) {
			http.Error(w, "no such log", 400)
			return
		}
		f.files[req.Path] = req.Content
		f.writes[req.Path]++
		w.WriteHeader(204)
	default:
		if strings.HasSuffix(r.URL.Path, "/configure") && r.Method == "POST" {
			parts := strings.Split(r.URL.Path, "/")
			f.configured[parts[len(parts)-2]] = true
			return
		}
		http.NotFound(w, r)
	}
}

func run(t *testing.T, f *fakeAPI, tokens string) error {
	srv := httptest.NewServer(f)
	defer srv.Close()
	return Run(context.Background(), Config{
		Client:    &Client{Base: srv.URL, User: "weft", Password: "pw"},
		TokensOut: tokens,
		Wait:      5 * time.Second,
		Poll:      5 * time.Millisecond,
		Logf:      t.Logf,
	})
}

func TestRun_SeedsOnceAndOnlyOnce(t *testing.T) {
	f := &fakeAPI{files: map[string]string{}, writes: map[string]int{}, configured: map[string]bool{}}
	tokens := filepath.Join(t.TempDir(), "run", "tokens.env")
	if err := run(t, f, tokens); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(tokens)
	if err != nil || !strings.Contains(string(b), "LOOM_PROD_TOKEN=wft_") || !strings.Contains(string(b), "LOOM_SAND_TOKEN=wft_") {
		t.Fatalf("tokens file = %q, %v", b, err)
	}
	for _, file := range Files() {
		if f.files[file.Path] != file.Versions[len(file.Versions)-1].Content {
			t.Errorf("%s: not at its newest version", file.Path)
		}
		if f.writes[file.Path] < len(file.Versions) {
			t.Errorf("%s: %d writes, want a history of %d", file.Path, f.writes[file.Path], len(file.Versions))
		}
	}
	if len(f.configured) != len(Apps) {
		t.Errorf("configured %v", f.configured)
	}

	// A second run mints and writes nothing.
	before := map[string]int{}
	for k, v := range f.writes {
		before[k] = v
	}
	minted := f.tokens
	if err := run(t, f, tokens); err != nil {
		t.Fatal(err)
	}
	if f.tokens != minted {
		t.Error("a re-run minted tokens again")
	}
	for k, v := range f.writes {
		if v != before[k] {
			t.Errorf("a re-run rewrote %s", k)
		}
	}
}

// Every path the tour's lessons send the user to exists, and a seeded cron is
// one the stack will accept.
func TestFiles_CoverTheLessons(t *testing.T) {
	have := map[string]bool{}
	for _, f := range Files() {
		have[f.Path] = true
		if strings.HasPrefix(f.Path, "/cron.d/") {
			for _, v := range f.Versions {
				if _, _, _, err := cronauthor.Parse(v.Content); err != nil {
					t.Errorf("%s: %v", f.Path, err)
				}
			}
		}
	}
	for _, want := range []string{
		"/bin/scan", "/bin/severity", "/etc/notify.yaml", "/etc/dashboards/prod.yaml",
		"/cron.d/loom/error-rate",
	} {
		if !have[want] {
			t.Errorf("no %s: a lesson sends the user there", want)
		}
	}
	// The lessons' commands, by the paths they name.
	for _, step := range tour.Steps() {
		for _, word := range strings.Fields(tour.ActionFor(step)) {
			if strings.HasPrefix(word, "/bin/") || strings.HasPrefix(word, "/etc/dashboards/") || strings.HasPrefix(word, "/cron.d/loom/") {
				if p := strings.TrimSuffix(word, "/"); !have[p] && !strings.HasSuffix(word, "/") {
					t.Errorf("lesson %s names %s, which the seed does not write", step, word)
				}
			}
		}
	}
}
