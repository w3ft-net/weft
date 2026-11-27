package tour

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w3ft-net/weft/backends/mem"
	"github.com/w3ft-net/weft/ext/backends/sqlite/sqlitedb"
	"github.com/w3ft-net/weft/identity"
	"github.com/w3ft-net/weft/identity/open"
)

type caller struct{}

func (caller) Principal() identity.Principal { return open.Principal{User: "weft"} }
func (caller) UserID() string                { return "weft" }

func newExt(t *testing.T) Extension {
	t.Helper()
	db, err := sqlitedb.Open(filepath.Join(t.TempDir(), "tour.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	p, err := NewStore(db)
	if err != nil {
		t.Fatal(err)
	}
	RegisterNotice()
	return Extension{Progress: p, Notices: mem.NewNotices()}
}

func call(t *testing.T, h http.HandlerFunc, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, "/", strings.NewReader(body))
	r = r.WithContext(identity.WithCaller(r.Context(), caller{}))
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func stateOf(t *testing.T, e Extension) State {
	t.Helper()
	var st State
	if err := json.Unmarshal(call(t, e.get, "GET", "").Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	return st
}

// Walking the whole tour: web stages by advance, lessons by the lines the
// browser reports, then the exit, which queues the graduation notice once.
func TestTour_WalkToGraduation(t *testing.T) {
	e := newExt(t)
	if st := stateOf(t, e); st.Step != "welcome" {
		t.Fatalf("starts at %q", st.Step)
	}
	for _, step := range []string{"welcome", "namespaces", "dashboards"} {
		if w := call(t, e.advance, "POST", `{"step":"`+step+`"}`); w.Code != 200 {
			t.Fatalf("advance %s: %d", step, w.Code)
		}
	}
	for _, l := range lessons {
		st := stateOf(t, e)
		if st.Step != l.Step || st.Action != l.Action || st.Prompt != l.Prompt {
			t.Fatalf("at %q, want lesson %q", st.Step, l.Step)
		}
		line := l.Action
		if l.ActionPattern != nil {
			line = "trace --id " + strings.Repeat("a", 32)
		}
		call(t, e.shellBuiltin, "POST", `{"pipeline":`+quote(line)+`,"exit_code":0}`)
		if l.ClosesWithModal {
			if stateOf(t, e).Step != l.Step {
				t.Fatalf("%s advanced before its modal closed", l.Step)
			}
			call(t, e.shellBuiltin, "POST", `{"pipeline":`+quote(line)+`,"exit_code":0,"event":"modal_closed"}`)
		}
	}
	if st := stateOf(t, e); st.Step != "graduate" || st.PendingGraduation {
		t.Fatalf("after the lessons: %+v", st)
	}
	call(t, e.advance, "POST", `{"step":"graduate"}`)
	call(t, e.advance, "POST", `{"step":"graduate"}`) // a second client: no second notice
	st := stateOf(t, e)
	if st.Step != "done" || !st.PendingGraduation {
		t.Fatalf("after graduating: %+v", st)
	}
	call(t, e.graduationSeen, "POST", "")
	if stateOf(t, e).PendingGraduation {
		t.Error("the banner returned after it was dismissed")
	}
	p, _ := e.Notices.Pending("weft")
	if len(p) != 0 {
		t.Errorf("pending after seen: %v", p)
	}
}

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

// A failed command, the wrong command and a dismissed tour never advance.
func TestTour_OnlyTheRightCleanLineAdvances(t *testing.T) {
	e := newExt(t)
	for _, s := range []string{"welcome", "namespaces", "dashboards"} {
		call(t, e.advance, "POST", `{"step":"`+s+`"}`)
	}
	call(t, e.shellBuiltin, "POST", `{"pipeline":"ls /log","exit_code":1}`)
	call(t, e.shellBuiltin, "POST", `{"pipeline":"ls /nope","exit_code":0}`)
	if stateOf(t, e).Step != "shell-ls" {
		t.Fatal("advanced on a failure or a different line")
	}
	call(t, e.dismiss, "POST", "")
	call(t, e.shellBuiltin, "POST", `{"pipeline":"ls /log","exit_code":0}`)
	if st := stateOf(t, e); st.Step != "shell-ls" || !st.Dismissed {
		t.Fatalf("a dismissed tour advanced: %+v", st)
	}
	if w := call(t, e.advance, "POST", `{"step":"nonsense"}`); w.Code != 400 {
		t.Errorf("unknown step: %d", w.Code)
	}
}
