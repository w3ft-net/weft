package postgres

import (
	"github.com/w3ft-net/weft/backends/bin/binstoretest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
	"testing"
)

func TestBinConformance(t *testing.T) {
	binstoretest.Run(t, func(t *testing.T) binstoretest.Subject {
		db := pgdbtest.DB(t)
		s, err := NewBinBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		return binstoretest.Subject{Store: s}
	})
}
