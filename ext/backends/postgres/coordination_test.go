package postgres

import (
	"testing"
	"time"

	"github.com/w3ft-net/weft/backends/coordination"
	"github.com/w3ft-net/weft/backends/coordination/coordtest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
)

func TestCoordinationConformance(t *testing.T) {
	coordtest.Run(t, func(t *testing.T) coordtest.Subject {
		db := pgdbtest.DB(t)
		l, err := NewCoordinationBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		return coordtest.Subject{
			C:               l,
			ExclusiveLeases: true,
			Backdate: func(key string, age time.Duration) error {
				_, err := db.Exec(`UPDATE cron_claims SET claimed_at = ? WHERE key = ?`,
					time.Now().Add(-age).UnixNano(), key)
				return err
			},
			Reopen: func() (coordination.Coordination, error) {
				return NewCoordinationBackend(db)
			},
		}
	})
}
