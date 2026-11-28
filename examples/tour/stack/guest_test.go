package stack

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/w3ft-net/weft/examples/tour/guest"
	"github.com/w3ft-net/weft/identity"
)

func TestGuest_EveryRequestIsTheGuest(t *testing.T) {
	l, closeFn, err := Open(filepath.Join(t.TempDir(), "weft.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	var who string
	h := l.Authn.API.Authenticate(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		c := identity.CallerFrom(r.Context())
		who = c.UserID()
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/anything", nil))
	if who != guest.User {
		t.Errorf("caller = %q, want %q", who, guest.User)
	}
}
