package postgres

import (
	"testing"

	"github.com/w3ft-net/weft/backends/source/sourcestoretest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
)

func TestSourceConformance(t *testing.T) {
	sourcestoretest.Run(t, func(t *testing.T) sourcestoretest.Subject {
		s, err := NewSourceBackend(pgdbtest.DB(t))
		if err != nil {
			t.Fatal(err)
		}
		return sourcestoretest.Subject{Store: s}
	})
}
