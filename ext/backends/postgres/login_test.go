package postgres

import (
	"testing"
	"time"

	"github.com/w3ft-net/weft/backends/login"
	"github.com/w3ft-net/weft/backends/login/loginstoretest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdb"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
)

func TestLoginConformance(t *testing.T) {
	loginstoretest.Run(t, func(t *testing.T) loginstoretest.Subject {
		db := pgdbtest.DB(t)
		s, err := NewLoginBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		return loginstoretest.Subject{
			Store: s,
			Allow: func(t *testing.T, email string) { allowLogin(t, db, email) },
		}
	})
}

func allowLogin(t *testing.T, db *pgdb.DB, email string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO login_emails (email, created_at) VALUES (?, ?)`,
		login.Normalize(email), time.Now().UTC().Format(loginTimeFmt)); err != nil {
		t.Fatal(err)
	}
}
