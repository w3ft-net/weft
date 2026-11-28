package tour

import (
	"database/sql"
	"errors"
	"sync"
)

// Steps before and after the shell lessons. The first three are web stages tied
// to pages of the app; "graduate" parks the user after the last lesson until
// they click out of the tour, and "done" is what that click advances to.
var (
	prefix = []string{"welcome", "namespaces", "dashboards"}
	suffix = []string{"graduate", "done"}
)

// Sequence is every step in order: the web stages, the lessons, the exit.
func Sequence() []string {
	out := append([]string{}, prefix...)
	out = append(out, Steps()...)
	return append(out, suffix...)
}

// Next is the step after current: "" for a step not in the sequence and for
// "done", which has none.
func Next(current string) string {
	seq := Sequence()
	for i, s := range seq {
		if s == current && i+1 < len(seq) {
			return seq[i+1]
		}
	}
	return ""
}

// Progress is the tour's one row: there is one user, so there is no key.
type Progress struct {
	Step      string
	Dismissed bool
}

// Progressor is where the tour's progress is kept.
type Progressor interface {
	Get() (Progress, error)
	// Advance moves the tour from expected to next, reporting false when it was not
	// at expected.
	Advance(expected, next string) (bool, error)
	// Dismiss silences the overlays for good.
	Dismiss() error
}

// Memory is progress kept in this process, for a stack that has no database of its
// own to put it in.
type Memory struct {
	mu sync.Mutex
	p  Progress
}

func NewMemory() *Memory { return &Memory{p: Progress{Step: prefix[0]}} }

func (m *Memory) Get() (Progress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.p, nil
}

func (m *Memory) Advance(expected, next string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.p.Step != expected {
		return false, nil
	}
	m.p.Step = next
	return true, nil
}

func (m *Memory) Dismiss() error {
	m.mu.Lock()
	m.p.Dismissed = true
	m.mu.Unlock()
	return nil
}

// Store keeps the progress in the stack's SQLite database.
type Store struct{ db *sql.DB }

// NewStore makes the table in db and starts the tour at its first step.
func NewStore(db *sql.DB) (*Store, error) {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS tour_progress (
		id        INTEGER PRIMARY KEY CHECK (id = 1),
		step      TEXT NOT NULL,
		dismissed INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		return nil, err
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO tour_progress (id, step) VALUES (1, ?)`, prefix[0]); err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Get() (Progress, error) {
	var p Progress
	var dismissed int
	err := s.db.QueryRow(`SELECT step, dismissed FROM tour_progress WHERE id = 1`).Scan(&p.Step, &dismissed)
	p.Dismissed = dismissed != 0
	return p, err
}

// Advance moves the tour from expected to next. It reports false when the tour
// was not at expected, which is how two clients advancing one step land one move.
func (s *Store) Advance(expected, next string) (bool, error) {
	res, err := s.db.Exec(`UPDATE tour_progress SET step = ? WHERE id = 1 AND step = ?`, next, expected)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Dismiss silences the overlays for good.
func (s *Store) Dismiss() error {
	_, err := s.db.Exec(`UPDATE tour_progress SET dismissed = 1 WHERE id = 1`)
	return err
}

var errNoUser = errors.New("tour: no signed-in user")
