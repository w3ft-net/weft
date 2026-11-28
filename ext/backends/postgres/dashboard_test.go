package postgres

import (
	"github.com/w3ft-net/weft/backends/dashboard/dashboardstoretest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
	"testing"
)

func TestDashboardConformance(t *testing.T) {
	dashboardstoretest.Run(t, func(t *testing.T) dashboardstoretest.Subject {
		db := pgdbtest.DB(t)
		s, err := NewDashboardBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		return dashboardstoretest.Subject{Store: s}
	})
}
