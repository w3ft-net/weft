package postgres

import (
	"context"
	"errors"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
	"testing"
	"time"

	"github.com/graybeardcorp/warp/pkg/gitcore"
	"github.com/w3ft-net/weft/backends/history"
	"github.com/w3ft-net/weft/shape"
)

var (
	hctx   = context.Background()
	howner = shape.Added{}
	halice = history.Identity{Name: "Alice", Email: "halice@example.com"}
	hat    = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
)

func hsave(t *testing.T, s *HistoryBackend, path, content string, mins int) gitcore.ObjectID {
	t.Helper()
	id, err := s.Record(hctx, howner, history.Change{Path: path, Content: content, Author: halice, At: hat.Add(time.Duration(mins) * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRecord_BuildsALinearHistoryWithGeneratedMessages(t *testing.T) {
	s := newHistory(t)
	a := hsave(t, s, "bin/scan", "one", 0)
	b := hsave(t, s, "bin/scan", "two", 1)
	c := hsave(t, s, "bin/other", "x", 2)
	repo, _ := s.Repository(howner)
	_, head, _ := repo.Head()
	if head != c {
		t.Errorf("head = %s, want %s", head, c)
	}
	for id, want := range map[string]string{a: "Create bin/scan", b: "Update bin/scan", c: "Create bin/other"} {
		got, _ := repo.Commit(id)
		if got.Message != want || got.Author != "Alice" || got.Email != "halice@example.com" {
			t.Errorf("commit %s = %q by %s, want %q by Alice", id[:7], got.Message, got.Author, want)
		}
	}
	tree, _ := repo.Tree(b)
	if tree["bin/scan"] != "two" || len(tree) != 1 {
		t.Errorf("tree hat b = %v", tree)
	}
	cm, _ := repo.Commit(b)
	if len(cm.Parents) != 1 || cm.Parents[0] != a {
		t.Errorf("parents of b = %v, want [%s]", cm.Parents, a)
	}
	if len(a) != 40 {
		t.Errorf("commit id %q is not 40 hex", a)
	}
}

func TestRecord_SavingTheSameContentIsNotAChange(t *testing.T) {
	s := newHistory(t)
	a := hsave(t, s, "bin/scan", "one", 0)
	hsave(t, s, "bin/other", "x", 1)
	if again := hsave(t, s, "bin/scan", "one", 2); again != a {
		t.Errorf("a no-op hsave returned %s, want the path's current commit %s", again, a)
	}
	repo, _ := s.Repository(howner)
	if cs, _ := repo.Commits(); len(cs) != 2 {
		t.Errorf("%d commits, want 2", len(cs))
	}
}

func TestRecord_Deletes(t *testing.T) {
	s := newHistory(t)
	hsave(t, s, "bin/scan", "one", 0)
	id, err := s.Record(hctx, howner, history.Change{Path: "bin/scan", Deleted: true, At: hat.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := s.Repository(howner)
	c, _ := repo.Commit(id)
	tree, _ := repo.Tree(id)
	if c.Message != "Delete bin/scan" || len(tree) != 0 {
		t.Errorf("delete = %q, tree %v", c.Message, tree)
	}
	if _, err := s.Record(hctx, howner, history.Change{Path: "bin/never", Deleted: true}); !errors.Is(err, history.ErrNotFound) {
		t.Errorf("deleting an untracked path = %v, want ErrNotFound", err)
	}
}

func TestLatestRewordAndSnapshots(t *testing.T) {
	s := newHistory(t)
	a := hsave(t, s, "bin/scan", "one", 0)
	snap, _ := s.Repository(howner)
	b := hsave(t, s, "bin/scan", "two", 1)
	if got, _ := s.Latest(howner, "bin/scan"); got != b {
		t.Errorf("Latest = %s, want %s", got, b)
	}
	if _, err := s.Latest(howner, "bin/none"); !errors.Is(err, history.ErrNotFound) {
		t.Errorf("Latest of an untouched path = %v", err)
	}
	if cs, _ := snap.Commits(); len(cs) != 1 {
		t.Errorf("a snapshot saw a later hsave: %d commits", len(cs))
	}
	if err := s.Reword(hctx, howner, a, "first draft"); err != nil {
		t.Fatal(err)
	}
	repo, _ := s.Repository(howner)
	if c, _ := repo.Commit(a); c.Message != "first draft" {
		t.Errorf("reworded = %q", c.Message)
	}
	if err := s.Reword(hctx, howner, "nope", "x"); !errors.Is(err, history.ErrNotFound) {
		t.Errorf("rewording a missing commit = %v", err)
	}
}

func TestRecord_RefusesPathsOutsideTheRepository(t *testing.T) {
	for _, p := range []string{"/bin/scan", "../x", "", "."} {
		if _, err := newHistory(t).Record(hctx, howner, history.Change{Path: p, Content: "x"}); err == nil {
			t.Errorf("Record(%q) succeeded", p)
		}
	}
}

func TestIsAGitRepositoryTheShellCanRead(t *testing.T) {
	s := newHistory(t)
	hsave(t, s, "bin/scan", "one\n", 0)
	hsave(t, s, "bin/scan", "one\ntwo\n", 1)
	repo, _ := s.Repository(howner)
	out, err := gitcore.Run(repo, gitcore.Env{Product: "weft"}, "log", []string{"--oneline", "-p", "--", "bin/scan"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Update bin/scan", "Create bin/scan", "+two"} {
		if !contains(out, want) {
			t.Errorf("git log -p lacks %q:\n%s", want, out)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func newHistory(t *testing.T) *HistoryBackend {
	t.Helper()
	s, err := NewHistoryBackend(pgdbtest.DB(t))
	if err != nil {
		t.Fatal(err)
	}
	return s
}
