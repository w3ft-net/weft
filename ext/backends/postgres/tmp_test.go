package postgres

import (
	"github.com/w3ft-net/weft/backends/tmp/tmpstoretest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
	"testing"
)

func TestTmpConformance(t *testing.T) {
	tmpstoretest.Run(t, func(t *testing.T) tmpstoretest.Subject {
		db := pgdbtest.DB(t)
		s, err := NewTmpBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		return tmpstoretest.Subject{Store: s}
	})
}
