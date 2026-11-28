package postgres

import (
	"github.com/w3ft-net/weft/backends/notice/noticestoretest"
	"github.com/w3ft-net/weft/ext/backends/postgres/pgdbtest"
	"testing"
)

func TestNoticeConformance(t *testing.T) {
	noticestoretest.Run(t, func(t *testing.T) noticestoretest.Subject {
		db := pgdbtest.DB(t)
		s, err := NewNoticeBackend(db)
		if err != nil {
			t.Fatal(err)
		}
		return noticestoretest.Subject{Store: s, User: "u1", Other: "u2"}
	})
}
