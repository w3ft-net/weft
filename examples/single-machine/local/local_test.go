package local

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/w3ft-net/weft/ext/backends/sqlite"
	"github.com/w3ft-net/weft/ext/identity/basic"
)

// openLocal is a deployment over a fresh SQLite backend, closed with the test.
func openLocal(t *testing.T, opts ...Option) (*Local, error) {
	t.Helper()
	stores, closeStores, err := sqlite.OpenBackend(filepath.Join(t.TempDir(), "weft.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeStores)
	return Open(stores, opts...)
}

// An open deployment with no credential configured must not start: Open is
// where the process reads its secrets.
func TestOpen_RefusesWithoutACredential(t *testing.T) {
	t.Setenv(basic.UserEnv, "")
	t.Setenv(basic.PasswordEnv, "")
	if _, err := openLocal(t); !errors.Is(err, basic.ErrNoCredential) {
		t.Fatalf("Open() = %v, want ErrNoCredential", err)
	}
}

// What Open returns is a complete deployment: every part a process needs, and
// both halves of the credential.
func TestOpen_BuildsEveryRequiredPart(t *testing.T) {
	t.Setenv(basic.UserEnv, "u")
	t.Setenv(basic.PasswordEnv, "p")
	l, err := openLocal(t)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Validate(); err != nil {
		t.Fatal(err)
	}
	if l.Authn.API == nil || l.Authn.GRPC == nil {
		t.Errorf("Authn = %+v, want both halves of the credential", l.Authn)
	}
	if l.Stores == nil || l.Stores.History == nil {
		t.Error("the coordinator's own stores and history are missing")
	}
}

func TestOpen_MagicLinkIdentity(t *testing.T) {
	t.Setenv(AuthEnv, "magiclink")
	t.Setenv("WEFT_SESSION_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("EMAIL_HOST", "smtp.example.test")
	t.Setenv("EMAIL_HOST_PASSWORD", "x")

	api, err := openLocal(t, WithBaseURL("https://weft.example.test"))
	if err != nil {
		t.Fatal(err)
	}
	if api.Authn.API == nil || api.Authn.GRPC == nil {
		t.Fatal("the api's deployment lacks a half of the identity")
	}
	coord, err := openLocal(t)
	if err != nil {
		t.Fatal(err)
	}
	if coord.Authn.API != nil || coord.Authn.GRPC == nil {
		t.Fatal("the coordinator verifies sessions and offers no sign-in")
	}

	t.Setenv("WEFT_SESSION_SECRET", "short")
	if _, err := openLocal(t); err == nil {
		t.Fatal("started with a weak session key")
	}
	t.Setenv(AuthEnv, "kerberos")
	if _, err := openLocal(t); err == nil {
		t.Fatal("started with an unknown identity")
	}
}
