// Package assemble is the tour's deployment over stores, whichever stores they
// are: SQLite on a machine (package stack), or memory in a page (package
// inpage). It names no store.
package assemble

import (
	shellcore "github.com/graybeardcorp/warp/pkg/shell"
	"github.com/w3ft-net/weft/alerting"
	"github.com/w3ft-net/weft/backends/bin"
	"github.com/w3ft-net/weft/backends/cron"
	"github.com/w3ft-net/weft/backends/dashboard"
	"github.com/w3ft-net/weft/backends/history"
	"github.com/w3ft-net/weft/backends/ingestfail"
	"github.com/w3ft-net/weft/backends/source"
	"github.com/w3ft-net/weft/backends/tmp"
	"github.com/w3ft-net/weft/backends/token"
	"github.com/w3ft-net/weft/binscript"
	"github.com/w3ft-net/weft/cronauthor"
	cmddash "github.com/w3ft-net/weft/dashboard"
	"github.com/w3ft-net/weft/deployment"
	"github.com/w3ft-net/weft/examples/tour/guest"
	"github.com/w3ft-net/weft/identity/open"
	"github.com/w3ft-net/weft/mounts"
	"github.com/w3ft-net/weft/notifycfg"
)

// Stores are the stores the tour's deployment reads and writes.
type Stores struct {
	Sources    source.Store
	Crons      cron.Store
	Bins       bin.Store
	Tokens     token.Store
	Dashboards dashboard.Store
	Tmp        tmp.Store
	Ingest     ingestfail.Store
	Notify     notifycfg.Service
}

// Deployment is one group with no sign-in, over s. history records tracked files;
// nil keeps no record.
func Deployment(s Stores, history history.Store) *deployment.Deployment {
	return &deployment.Deployment{
		Authn:  deployment.Authn{API: guest.Identity{}, GRPC: guest.Server{}},
		Access: open.Access(),
		Backends: deployment.Backends{
			Tokens:         s.Tokens,
			Sources:        s.Sources,
			Crons:          s.Crons,
			Bins:           s.Bins,
			Dashboards:     s.Dashboards,
			Notify:         s.Notify,
			IngestFailures: s.Ingest,
		},
		Mounts: &mounts.Backends{
			Sources:    s.Sources,
			BinService: binscript.Service{Bins: s.Bins, Crons: s.Crons, Sources: s.Sources},
			Notify:     s.Notify,
			CronAuthor: cronauthor.Service{Crons: s.Crons, Sources: s.Sources, Bins: s.Bins,
				Readers: cmddash.Readers(s.Dashboards)},
			Tmp:     s.Tmp,
			History: history,
			EtcExtensions: func(c mounts.Config) []shellcore.Mount {
				return []shellcore.Mount{mounts.Dashboards(c, s.Dashboards)}
			},
			CronRenamed: mounts.DashboardCronRenamed(s.Dashboards),
		},
		AlertTargets: []alerting.AlertTarget{alerting.EmailTarget{SMTP: alerting.SMTPFromEnv()}},
	}
}
