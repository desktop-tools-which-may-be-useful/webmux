package clicmd

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/localclient"
)

type capturedViewChange struct {
	query string
	body  contract.ViewChangeRequest
}

// startViewChange serves a session whose switch pauses in phase and collects
// the /view requests the CLI makes: the initiating one carries the turnChoice
// capability, the answer does not, and force decides the answer.
func startViewChange(t *testing.T, phase contract.TransitionPhase) (<-chan capturedViewChange, *localclient.Client) {
	t.Helper()
	requests := make(chan capturedViewChange, 2)
	answered := make(chan struct{})
	client := observationClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws/sessions" {
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"webmux"}})
			if err != nil {
				t.Error(err)
				return
			}
			defer func() { _ = conn.CloseNow() }()
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			data, err := json.Marshal(contract.SessionEvent{
				Type:    "updated",
				Session: &contract.SessionInfo{ID: "s1", Transition: &contract.SessionTransition{Phase: phase}},
			})
			if err != nil {
				t.Error(err)
				return
			}
			if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
				return
			}
			_, _, _ = conn.Read(ctx)
			return
		}
		if r.URL.Path != "/api/sessions/s1/view" {
			t.Errorf("unexpected path %s", r.URL.Path)
			return
		}
		var body contract.ViewChangeRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		requests <- capturedViewChange{r.URL.RawQuery, body}
		if body.Choice != "" {
			close(answered)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		<-answered
		_ = json.NewEncoder(w).Encode(contract.ViewChangeResult{View: contract.ViewChat, Dropped: []string{}, Unsupported: []string{}})
	})
	return requests, client
}

func TestViewChangeAnswersPausedSwitch(t *testing.T) {
	for _, tt := range []struct {
		name  string
		phase contract.TransitionPhase
		force bool
		want  string
	}{
		{name: "unknown turn state cancels", phase: contract.PhaseAwaitingTurnChoice, want: contract.ViewChoiceCancel},
		{name: "unknown turn state forces", phase: contract.PhaseAwaitingTurnChoice, force: true, want: contract.ViewChoiceForce},
		{name: "interrupt timeout cancels", phase: contract.PhaseAwaitingChoice, want: contract.ViewChoiceCancel},
		{name: "interrupt timeout forces", phase: contract.PhaseAwaitingChoice, force: true, want: contract.ViewChoiceForce},
	} {
		t.Run(tt.name, func(t *testing.T) {
			requests, client := startViewChange(t, tt.phase)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var e Env
			result, chose, err := e.changeView(ctx, client, "s1", contract.ViewChangeRequest{ClientRequestID: "r1", To: contract.ViewChat}, tt.force)
			if err != nil {
				t.Fatal(err)
			}
			if result.View != contract.ViewChat || chose != tt.want {
				t.Fatalf("result %+v choice %q, want view chat and %q", result, chose, tt.want)
			}
			var start, answer capturedViewChange
			for range 2 {
				if req := <-requests; req.body.Choice == "" {
					start = req
				} else {
					answer = req
				}
			}
			if start.query != "turnChoice=1" {
				t.Fatalf("initiating request query = %q, want turnChoice=1", start.query)
			}
			if answer.query != "" {
				t.Fatalf("answer request query = %q, want none", answer.query)
			}
			if answer.body.Choice != tt.want {
				t.Fatalf("answer body = %+v, want choice %q", answer.body, tt.want)
			}
		})
	}
}
