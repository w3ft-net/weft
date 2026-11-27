package tour

import (
	"sync"

	"github.com/w3ft-net/weft/notices"
)

// GraduatedKey is the notice a user gets on finishing the tour. The browser
// renders it as the graduation banner; the shell renders it as a notice like
// any other. Whichever surface the user reaches first delivers it.
const GraduatedKey = "tour_graduated"

var registerNotice sync.Once

// RegisterNotice teaches the notices registry the graduation notice. Every
// process that renders notices calls it, or the row stays pending there.
func RegisterNotice() {
	registerNotice.Do(func() {
		notices.Register(GraduatedKey, notices.KindSuccess, func(map[string]any) (string, string) {
			return "You've finished the tour",
				"You've seen the whole shell against Loom Inc's data. When you're ready, connect a log source of your own: the same pipelines work on your logs."
		})
	})
}
