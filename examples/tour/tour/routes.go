package tour

import (
	"encoding/json"
	"net/http"

	weftsdk "github.com/w3ft-net/weft-go"

	weftapi "github.com/w3ft-net/weft/api"
	"github.com/w3ft-net/weft/backends/notice"
	"github.com/w3ft-net/weft/cmd/api/server"
	"github.com/w3ft-net/weft/identity"
)

// Extension adds the tour's routes to the api. The default api carries none of
// this: the open build links it only through this example's main.
type Extension struct {
	server.NopExtension
	Progress Progressor
	Notices  notice.Store
}

// State is what the web overlay renders from.
type State struct {
	Step      string `json:"step"`
	Dismissed bool   `json:"dismissed"`
	// Prompt and Action are the current lesson's copy and suggested command;
	// empty outside the shell lessons.
	Prompt string `json:"prompt,omitempty"`
	Action string `json:"action,omitempty"`
	// PendingGraduation is true between finishing the tour and dismissing the
	// banner, if the shell has not delivered the notice first.
	PendingGraduation bool `json:"pending_graduation"`
}

func (e Extension) Routes(r *weftapi.Routes) {
	r.Authed("GET /api/tour", http.HandlerFunc(e.get))
	r.Authed("POST /api/tour/advance", http.HandlerFunc(e.advance))
	r.Authed("POST /api/tour/dismiss", http.HandlerFunc(e.dismiss))
	r.Authed("POST /api/tour/graduation-seen", http.HandlerFunc(e.graduationSeen))
	// The browser's shell reports every finished line here.
	r.Authed("POST /api/shell/builtin", http.HandlerFunc(e.shellBuiltin))
}

func userID(r *http.Request) string {
	if c := identity.CallerFrom(r.Context()); c != nil {
		return c.UserID()
	}
	return ""
}

func (e Extension) state(r *http.Request) (State, error) {
	p, err := e.Progress.Get()
	if err != nil {
		return State{}, err
	}
	st := State{Step: p.Step, Dismissed: p.Dismissed, Prompt: PromptFor(p.Step), Action: ActionFor(p.Step)}
	pending, err := e.Notices.Pending(userID(r))
	if err != nil {
		return State{}, err
	}
	for _, n := range pending {
		if n.Key == GraduatedKey {
			st.PendingGraduation = true
		}
	}
	return st, nil
}

func (e Extension) get(w http.ResponseWriter, r *http.Request) {
	st, err := e.state(r)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(st)
}

// advance moves the tour from the step the client names to the next. Two
// clients advancing one step land one move; the other gets advanced=false.
func (e Extension) advance(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Step string `json:"step"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Step == "" {
		http.Error(w, "step required", http.StatusBadRequest)
		return
	}
	next := Next(req.Step)
	if next == "" {
		http.Error(w, "invalid step", http.StatusBadRequest)
		return
	}
	advanced, err := e.move(r, req.Step, next)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"step": next, "advanced": advanced})
}

// move advances the row, and queues the graduation notice on the move that wins
// the step to "done": the compare-and-swap makes it fire once.
func (e Extension) move(r *http.Request, from, to string) (bool, error) {
	advanced, err := e.Progress.Advance(from, to)
	if err != nil || !advanced {
		return false, err
	}
	if to == "done" {
		if err := e.Notices.Emit(userID(r), GraduatedKey, notice.KindSuccess, nil); err != nil {
			return true, err
		}
	}
	return true, nil
}

func (e Extension) dismiss(w http.ResponseWriter, r *http.Request) {
	if err := e.Progress.Dismiss(); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// graduationSeen marks the graduation notice delivered so the banner does not
// return. With nothing pending it marks nothing and still succeeds.
func (e Extension) graduationSeen(w http.ResponseWriter, r *http.Request) {
	pending, err := e.Notices.Pending(userID(r))
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	var ids []int64
	for _, n := range pending {
		if n.Key == GraduatedKey {
			ids = append(ids, n.ID)
		}
	}
	if err := e.Notices.MarkSeen(ids); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// shellBuiltin takes a line the browser's shell finished and advances the
// lesson it completes. The browser knows what the user ran and how it exited;
// a failed command never advances a lesson.
func (e Extension) shellBuiltin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Pipeline string `json:"pipeline"`
		// ExitCode is the finished line's status. Omitted means no information,
		// not success.
		ExitCode *int `json:"exit_code"`
		// Event is "modal_closed" when the user dismissed a modal the line opened
		// (see Lesson.ClosesWithModal); empty for an ordinary completion.
		Event string `json:"event"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Pipeline == "" {
		http.Error(w, "pipeline required", http.StatusBadRequest)
		return
	}
	trigger := TriggerBrowserDone
	if req.Event == "modal_closed" {
		trigger = TriggerModalClosed
	}
	if step, prompt, ok := e.maybeAdvance(r, req.Pipeline, req.ExitCode, trigger); ok {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"step": step, "prompt": prompt})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e Extension) maybeAdvance(r *http.Request, pipeline string, exitCode *int, trigger Trigger) (step, prompt string, advanced bool) {
	ctx := r.Context()
	p, err := e.Progress.Get()
	if err != nil {
		weftsdk.Errorf(ctx, "tour: progress: %v", err)
		return "", "", false
	}
	if p.Dismissed || !CheckPipeline(p.Step, pipeline) || !CompletesOn(p.Step, trigger) {
		return "", "", false
	}
	if exitCode != nil && !AdvancesOnExit(p.Step, *exitCode) {
		return "", "", false
	}
	next := Next(p.Step)
	if next == "" {
		return "", "", false
	}
	advanced, err = e.move(r, p.Step, next)
	if err != nil {
		weftsdk.Errorf(ctx, "tour: advance %s to %s: %v", p.Step, next, err)
	}
	if !advanced {
		return "", "", false
	}
	return next, PromptFor(next), true
}
