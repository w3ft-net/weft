package postgres

import (
	"github.com/w3ft-net/weft/backends/ingestfail/ingeststoretest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
	"testing"
)

func TestIngestFailConformance(t *testing.T) {
	ingeststoretest.Run(t, func(t *testing.T) ingeststoretest.Subject {
		db := pgdbtest.DB(t)
		s, err := NewIngestFailBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		return ingeststoretest.Subject{Store: s}
	})
}
