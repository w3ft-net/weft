package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/w3ft-net/weft/backends/coordination"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdb"
)

// CoordinationBackend is a coordination.Coordination over one Postgres
// database: leases that expire on the database's clock, so two coordinators
// (a rolling replacement, a failover) agree on who leads, and cron slot claims
// that survive a restart.
type CoordinationBackend struct {
	db *pgdb.DB
}

var _ coordination.Coordination = (*CoordinationBackend)(nil)

// NewCoordinationBackend is a coordination over db, creating its tables if need
// be. db comes from pgdb.Open and is the caller's to close.
func NewCoordinationBackend(db *pgdb.DB) (*CoordinationBackend, error) {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS cron_claims (
			key        TEXT PRIMARY KEY,
			holder     TEXT NOT NULL,
			claimed_at BIGINT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS leases (
			name        TEXT PRIMARY KEY,
			holder      TEXT NOT NULL,
			expires_at  TIMESTAMPTZ NOT NULL,
			acquired_at TIMESTAMPTZ NOT NULL
		)`,
	} {
		if _, err := db.Exec(q); err != nil {
			return nil, fmt.Errorf("create coordination schema: %w", err)
		}
	}
	return &CoordinationBackend{db: db}, nil
}

// AcquireLease is one statement, so there is no window between checking who
// holds the lease and taking it. Expiry is the database's clock, never the
// caller's.
func (l *CoordinationBackend) AcquireLease(name, holder string, ttl time.Duration) (bool, error) {
	res, err := l.db.Exec(`
		INSERT INTO leases (name, holder, expires_at, acquired_at)
		VALUES (?, ?, clock_timestamp() + ? * interval '1 second', clock_timestamp())
		ON CONFLICT (name) DO UPDATE SET
			holder = EXCLUDED.holder,
			expires_at = EXCLUDED.expires_at,
			acquired_at = CASE WHEN leases.holder = EXCLUDED.holder
				THEN leases.acquired_at
				ELSE EXCLUDED.acquired_at
			END
		WHERE leases.holder = ? OR leases.expires_at < clock_timestamp()`,
		name, holder, ttl.Seconds(), holder)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ReleaseLease gives up a lease holder owns; an unreleased one expires.
func (l *CoordinationBackend) ReleaseLease(name, holder string) error {
	_, err := l.db.Exec(`DELETE FROM leases WHERE name = ? AND holder = ?`, name, holder)
	return err
}

// HeldLeases is the names of the unexpired leases holder holds.
func (l *CoordinationBackend) HeldLeases(ctx context.Context, holder string) ([]string, error) {
	rows, err := l.db.QueryContext(ctx,
		`SELECT name FROM leases WHERE holder = ? AND expires_at > clock_timestamp() ORDER BY name`, holder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

// ClaimCronSlot records the claim. Exactly one caller per key ever sees a row
// inserted, in this process or after a restart.
func (l *CoordinationBackend) ClaimCronSlot(key, holder string) (bool, error) {
	res, err := l.db.Exec(
		`INSERT INTO cron_claims (key, holder, claimed_at) VALUES (?, ?, ?) ON CONFLICT (key) DO NOTHING`,
		key, holder, time.Now().UnixNano())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteCronClaimsBefore removes claims older than cutoff.
func (l *CoordinationBackend) DeleteCronClaimsBefore(cutoff time.Time) (int64, error) {
	res, err := l.db.Exec(`DELETE FROM cron_claims WHERE claimed_at < ?`, cutoff.UnixNano())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
