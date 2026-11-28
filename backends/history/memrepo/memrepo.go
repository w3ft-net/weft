// Package memrepo is a history.Store kept in memory: the record of tracked files
// as a linear git history that lives as long as the process. It needs no git
// binary and no file, so it runs where gitrepo cannot, in a browser. What it
// keeps is gone when the process is.
package memrepo

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/graybeardcorp/warp/pkg/gitcore"
	"github.com/w3ft-net/weft/backends/history"
	"github.com/w3ft-net/weft/shape"
)

// branch is the one branch every history has.
const branch = "main"

// Store is the history of every owner, each its own repository.
type Store struct {
	mu     sync.Mutex
	owners map[shape.Added]*repo
}

var _ history.Store = (*Store)(nil)

// New is an empty store.
func New() *Store { return &Store{owners: map[shape.Added]*repo{}} }

// repo is one owner's history: commits oldest first, each with the whole tree it
// leaves, and for each path the newest commit that touched it.
type repo struct {
	commits []*gitcore.Commit
	byID    map[gitcore.ObjectID]int
	trees   []map[string]string
	touched map[string]gitcore.ObjectID
}

func (s *Store) repo(owner shape.Added) *repo {
	r, ok := s.owners[owner]
	if !ok {
		r = &repo{byID: map[gitcore.ObjectID]int{}, touched: map[string]gitcore.ObjectID{}}
		s.owners[owner] = r
	}
	return r
}

func (r *repo) head() map[string]string {
	if len(r.trees) == 0 {
		return nil
	}
	return r.trees[len(r.trees)-1]
}

func cleanPath(p string) (string, error) {
	c := path.Clean(strings.ReplaceAll(p, "\\", "/"))
	if c == "." || strings.HasPrefix(c, "/") || c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("memrepo: %q is not a path inside the repository", p)
	}
	return c, nil
}

func (s *Store) Record(_ context.Context, owner shape.Added, c history.Change) (gitcore.ObjectID, error) {
	p, err := cleanPath(c.Path)
	if err != nil {
		return "", err
	}
	if c.At.IsZero() {
		c.At = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.repo(owner)
	cur := r.head()
	_, tracked := cur[p]
	msg := c.Message
	next := make(map[string]string, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	if c.Deleted {
		if !tracked {
			return "", history.ErrNotFound
		}
		delete(next, p)
		if msg == "" {
			msg = "Delete " + p
		}
	} else {
		if tracked && cur[p] == c.Content {
			return r.touched[p], nil
		}
		next[p] = c.Content
		if msg == "" {
			if tracked {
				msg = "Update " + p
			} else {
				msg = "Create " + p
			}
		}
	}
	name, email := c.Author.Name, c.Author.Email
	if name == "" {
		name = "system"
	}
	if email == "" {
		email = "system@weft.invalid"
	}
	var parents []gitcore.ObjectID
	if n := len(r.commits); n > 0 {
		parents = []gitcore.ObjectID{r.commits[n-1].ID}
	}
	id := commitID(parents, p, c, msg, len(r.commits))
	r.byID[id] = len(r.commits)
	r.commits = append(r.commits, &gitcore.Commit{ID: id, Parents: parents, Author: name, Email: email, Time: c.At, Message: msg})
	r.trees = append(r.trees, next)
	r.touched[p] = id
	return id, nil
}

// commitID is a 40-hex name for a commit, as git's are: it covers what the commit
// says, and its place, so two saves of the same text still differ.
func commitID(parents []gitcore.ObjectID, p string, c history.Change, msg string, n int) gitcore.ObjectID {
	h := sha1.New()
	fmt.Fprintf(h, "%d\x00%v\x00%s\x00%t\x00%s\x00%s\x00%d", n, parents, p, c.Deleted, c.Content, msg, c.At.UnixNano())
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Store) Reword(_ context.Context, owner shape.Added, id gitcore.ObjectID, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.repo(owner)
	i, ok := r.byID[id]
	if !ok {
		return history.ErrNotFound
	}
	r.commits[i].Message = message
	return nil
}

func (s *Store) Latest(owner shape.Added, p string) (gitcore.ObjectID, error) {
	p, err := cleanPath(p)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.repo(owner).touched[p]; ok {
		return id, nil
	}
	return "", history.ErrNotFound
}

// Repository is a snapshot: later saves do not appear in it.
func (s *Store) Repository(owner shape.Added) (gitcore.Repository, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.repo(owner)
	snap := &snapshot{byID: make(map[gitcore.ObjectID]int, len(r.byID)), trees: append([]map[string]string(nil), r.trees...)}
	for i, c := range r.commits {
		cc := *c
		snap.commits = append(snap.commits, &cc)
		snap.byID[c.ID] = i
	}
	return snap, nil
}

// snapshot is a repo as git reads it. Trees are never changed once made, so they
// are shared with the repo.
type snapshot struct {
	commits []*gitcore.Commit
	byID    map[gitcore.ObjectID]int
	trees   []map[string]string
}

func (s *snapshot) Head() (string, gitcore.ObjectID, error) {
	if len(s.commits) == 0 {
		return branch, "", nil
	}
	return branch, s.commits[len(s.commits)-1].ID, nil
}

func (s *snapshot) Refs() (map[string]gitcore.ObjectID, error) {
	refs := map[string]gitcore.ObjectID{}
	if len(s.commits) > 0 {
		refs["refs/heads/"+branch] = s.commits[len(s.commits)-1].ID
	}
	return refs, nil
}

func (s *snapshot) Commits() ([]*gitcore.Commit, error) {
	return append([]*gitcore.Commit(nil), s.commits...), nil
}

func (s *snapshot) Commit(id gitcore.ObjectID) (*gitcore.Commit, error) {
	i, ok := s.byID[id]
	if !ok {
		return nil, fmt.Errorf("no such commit %s", id)
	}
	return s.commits[i], nil
}

func (s *snapshot) Tree(id gitcore.ObjectID) (map[string]string, error) {
	i, ok := s.byID[id]
	if !ok {
		return nil, fmt.Errorf("no such commit %s", id)
	}
	return s.trees[i], nil
}
