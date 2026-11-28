package postgres

import (
	"context"
	"github.com/w3ft-net/weft/backends/token"
	"github.com/w3ft-net/weft/backends/token/tokenstoretest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
	"github.com/w3ft-net/weft/shape"
	"testing"
)

func TestTokenConformance(t *testing.T) {
	tokenstoretest.Run(t, func(t *testing.T) tokenstoretest.Subject {
		db := pgdbtest.DB(t)
		ns, err := NewSourceBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		s, err := NewTokenBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		return tokenstoretest.Subject{
			Store: s,
			Namespace: func(t *testing.T, o shape.Added, name string) token.NamespaceRef {
				n, err := ns.FindOrCreateNamespace(o, name)
				if err != nil {
					t.Fatal(err)
				}
				return token.NamespaceRef{ID: n.ID, Name: n.Name}
			},
			DeleteNamespace: func(t *testing.T, o shape.Added, name string) {
				if err := ns.DeleteNamespace(context.Background(), o, name); err != nil {
					t.Fatal(err)
				}
			},
		}
	})
}
