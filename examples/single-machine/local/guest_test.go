package local

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/w3ft-net/weft/identity"
)

func TestGuest_EveryRequestIsTheGuest(t *testing.T) {
	t.Setenv(AuthEnv, "guest")
	l, err := openLocal(t)
	if err != nil {
		t.Fatal(err)
	}
	var who string
	h := l.Authn.API.Authenticate(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		c := identity.CallerFrom(r.Context())
		who = c.UserID()
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/anything", nil))
	if who != GuestUser {
		t.Errorf("caller = %q, want %q", who, GuestUser)
	}
}
