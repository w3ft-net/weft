package pgdb

import "testing"

func TestRebind(t *testing.T) {
	for in, want := range map[string]string{
		"a = ? AND b = ?":             "a = $1 AND b = $2",
		"a = ?1 AND b = ?2 OR c = ?1": "a = $1 AND b = $2 OR c = $1",
		"a = '?' AND b = ?":           "a = '?' AND b = $1",
		"none":                        "none",
	} {
		if got := Rebind(in); got != want {
			t.Errorf("Rebind(%q) = %q, want %q", in, got, want)
		}
	}
}
