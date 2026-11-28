package postgres

import (
	"context"
	"github.com/w3ft-net/weft/backends/cron/cronstoretest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
	"github.com/w3ft-net/weft/shape"
	"testing"
)

func TestCronConformance(t *testing.T) {
	cronstoretest.Run(t, func(t *testing.T) cronstoretest.Subject {
		db := pgdbtest.DB(t)
		ns, err := NewSourceBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		s, err := NewCronBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		return cronstoretest.Subject{
			Store: s,
			Namespace: func(t *testing.T, o shape.Added, name string) uint {
				n, err := ns.FindOrCreateNamespace(o, name)
				if err != nil {
					t.Fatal(err)
				}
				return n.ID
			},
			DeleteNamespace: func(t *testing.T, o shape.Added, name string) {
				if err := ns.DeleteNamespace(context.Background(), o, name); err != nil {
					t.Fatal(err)
				}
			},
		}
	})
}
