package hybrid

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/agent/omp"
	"github.com/rainchan/webmux/internal/session"
)

// restart stops the service and manager as a server shutdown does and opens
// new ones on the same state directory.
func (h *harness) restart() {
	h.t.Helper()
	h.svc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	h.manager.Shutdown(ctx)
	h.open(0)
}

func (h *harness) resume(id string, in ResumeInput) (*session.Session, error) {
	h.t.Helper()
	if in.ClientRequestID == "" {
		in.ClientRequestID = rid()
	}
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	return h.svc.Resume(ctx, id, in)
}

func (h *harness) mustResume(id string, in ResumeInput) *session.Session {
	h.t.Helper()
	s, err := h.resume(id, in)
	if err != nil {
		h.t.Fatalf("resume %s: %v", id, err)
	}
	if s.Info().ID != id {
		h.t.Fatalf("resumed as %s, want %s", s.Info().ID, id)
	}
	return s
}

func (h *harness) recoverable() []Record {
	h.t.Helper()
	list, err := h.svc.Records(true)
	if err != nil {
		h.t.Fatal(err)
	}
	return list
}

// storeSession writes an agent session into the fake agent's store, as if
// the agent had saved it.
func (h *harness) storeSession(id, cwd, title string, updated time.Time, messages ...string) {
	h.t.Helper()
	type message struct {
		ID   string `json:"id"`
		Role string `json:"role"`
		Text string `json:"text"`
	}
	stored := struct {
		ID        string            `json:"id"`
		Cwd       string            `json:"cwd"`
		Title     string            `json:"title"`
		UpdatedAt string            `json:"updatedAt"`
		Messages  []message         `json:"messages"`
		Config    map[string]string `json:"config"`
	}{ID: id, Cwd: cwd, Title: title, UpdatedAt: updated.UTC().Format(time.RFC3339Nano), Messages: []message{}, Config: map[string]string{"mode": "code", "model": "fast"}}
	for i, text := range messages {
		stored.Messages = append(stored.Messages, message{ID: "msg_" + id + string(rune('a'+i)), Role: "user", Text: text})
	}
	b, err := json.Marshal(stored)
	if err == nil {
		err = os.WriteFile(filepath.Join(h.store, "sessions", id+".json"), b, 0o600)
	}
	if err != nil {
		h.t.Fatal(err)
	}
}

func noViolations(t *testing.T, store string) {
	t.Helper()
	for _, e := range writerEvents(t, store) {
		if e.event == "violation" {
			t.Fatalf("two writers opened %s", e.id)
		}
	}
}

// Unopened sessions remain resumable across subsequent restarts.
func TestRestartMarksActiveSessionsForLazyResume(t *testing.T) {
	h := newHarness(t, 0)
	running := h.create(h.input(omp.Name, SideACP)).Info().ID
	closed := h.create(h.input(omp.Name, SideACP)).Info().ID
	h.closeSession(closed)
	for range 2 {
		h.restart()
		if rec := h.record(running); !rec.ResumeOnOpen || rec.State != StateInterrupted || rec.PID != 0 {
			t.Fatalf("unexpected dormant record: %+v", rec)
		}
		if h.record(closed).ResumeOnOpen {
			t.Fatal("closed session marked for resume")
		}
	}
}

// A chat session goes through a restart; it can then be resumed on either
// side under its ID, with its conversation and recorded options.
func TestResumeAfterRestart(t *testing.T) {
	for _, profile := range []string{omp.Name, "claude"} {
		t.Run(profile, func(t *testing.T) {
			for _, side := range []Side{SideTUI, SideACP} {
				t.Run(string(side), func(t *testing.T) {
					h := newHarness(t, 0)
					in := h.input(omp.Name, SideACP)
					if profile == "claude" {
						in = h.claudeInput(SideACP, "")
					}
					id := h.create(in).Info().ID
					plan := "plan"
					if err := h.svc.SetConfig(ctxT(t), id, ConfigInput{ClientRequestID: rid(), ConfigID: "mode", Value: &plan}); err != nil {
						t.Fatal(err)
					}
					chatTurn(t, h, id, "remember the lighthouse")
					sid := h.record(id).AgentSessionID

					h.restart()
					if list := h.manager.List(); len(list) != 0 {
						t.Fatalf("restart left sessions running: %+v", list)
					}
					list := h.recoverable()
					if len(list) != 1 || list[0].ID != id || list[0].State != StateInterrupted || list[0].Side != SideACP || list[0].InterruptedAt == nil {
						t.Fatalf("recoverable after restart %+v", list)
					}

					h.fast()
					s := h.mustResume(id, ResumeInput{Side: side, Env: in.Env})
					info := s.Info()
					metadata := h.svc.Metadata(info.ID)
					if metadata == nil || metadata.Side != string(side) || metadata.State != string(StateActive) || metadata.AgentSessionID == nil || *metadata.AgentSessionID != sid {
						t.Fatalf("resumed hybrid info %+v", metadata)
					}
					rec := h.record(id)
					if rec.State != StateActive || rec.Side != side || rec.AgentSessionID != sid || rec.InterruptedAt != nil || rec.Activity != "" || rec.PID <= 0 || rec.Process == nil {
						t.Fatalf("resumed record %+v", rec)
					}
					if len(h.recoverable()) != 0 {
						t.Fatal("resumed session still recoverable")
					}
					if strings.Contains(h.file(), "secret-value") {
						t.Fatal("record file holds an environment value")
					}
					switch side {
					case SideTUI:
						waitFor(t, "previous conversation in the terminal", func() bool {
							return strings.Contains(string(s.Buffer()), "> remember the lighthouse")
						})
						// The resumed TUI may already have reported idle through OSC 7501;
						// its process identity, not the startup status, proves it is live.
						if info.Status == session.StatusExited || s.Identity().PID != rec.PID {
							t.Fatalf("terminal side: status %s pid %d", info.Status, s.Identity().PID)
						}
						h.waitEligible(id)
						done := startSwitch(h, id, SideACP)
						var out switchOutcome
						finished := false
						waitFor(t, "switch completion or turn choice", func() bool {
							select {
							case out = <-done:
								finished = true
								return true
							default:
								phase := h.chatState(id).Phase
								return phase == PhaseAwaitingTurnChoice || phase == PhaseAwaitingChoice
							}
						})
						if !finished {
							h.choose(id, ChoiceForce)
							out = <-done
						}
						if out.err != nil || out.result.Side != SideACP {
							t.Fatalf("switch after resume %+v %v", out.result, out.err)
						}
					case SideACP:
						if users := h.replayedUsers(id); !slices.Contains(users, "remember the lighthouse") {
							t.Fatalf("replayed users %q", users)
						}
						st := h.chatState(id)
						mode := ""
						for _, o := range st.Config {
							if o.ID == "mode" {
								mode = o.Value
							}
						}
						if mode != plan || st.Recovery != nil || st.AgentSessionID == nil || *st.AgentSessionID != sid {
							t.Fatalf("resumed chat: mode %q state %+v", mode, st)
						}
						chatTurn(t, h, id, "and after the restart")
						h.mustSwitch(id, SideTUI)
					}
					noViolations(t, h.store)
				})
			}
		})
	}
}

// A restart records what the session was doing and how many queued
// prompts it lost; the resumed chat says so.
func TestRestartRecordsLostQueue(t *testing.T) {
	h := newHarness(t, 0)
	in := h.input(omp.Name, SideACP, "FAKEAGENT_PERMISSION=1")
	id := h.create(in).Info().ID
	h.ask(id)
	st := h.follow(id)
	prompt(t, h, id, "needs permission")
	st.until("permission request", hasKind(EventRequest))
	if r := prompt(t, h, id, "waits in the queue"); !r.Queued {
		t.Fatalf("prompt during a turn %+v", r)
	}
	h.restart()
	rec := h.record(id)
	if rec.State != StateInterrupted || rec.Activity != "turn" || rec.QueuedCount != 1 {
		t.Fatalf("record after restart %+v", rec)
	}
	if strings.Contains(h.file(), "waits in the queue") {
		t.Fatal("record file holds queued text")
	}
	h.mustResume(id, ResumeInput{Env: in.Env})
	if lost := h.chatState(id).QueueLost; lost != 1 {
		t.Fatalf("queue lost %d", lost)
	}
	if rec := h.record(id); rec.QueuedCount != 0 || rec.Activity != "" || rec.Side != SideACP {
		t.Fatalf("resumed record %+v", rec)
	}
}

// An agent session deleted in the agent is offered alternatives from the
// same directory; picking one resumes it and keeps the old ID in history.
func TestResumeOffersCandidates(t *testing.T) {
	h := newHarness(t, 0)
	in := h.input(omp.Name, SideACP)
	id := h.create(in).Info().ID
	chatTurn(t, h, id, "first conversation")
	h.closeSession(id)
	rec := h.record(id)
	if err := os.Remove(filepath.Join(h.store, "sessions", rec.AgentSessionID+".json")); err != nil {
		t.Fatal(err)
	}
	h.storeSession("candold", rec.Cwd, "older work", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "older question")
	h.storeSession("candnew", rec.Cwd, "newer work", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), "newer question")
	h.storeSession("elsewhere", t.TempDir(), "other directory", time.Now())

	_, err := h.resume(id, ResumeInput{Side: SideACP, Env: in.Env})
	var missing *SessionMissingError
	if !errors.As(err, &missing) || !errors.Is(err, ErrSessionMissing) {
		t.Fatalf("resume of a deleted agent session: %v", err)
	}
	got := make([]string, len(missing.Candidates))
	for i, c := range missing.Candidates {
		got[i] = c.AgentSessionID
	}
	if !slices.Equal(got, []string{"candnew", "candold"}) || missing.Candidates[0].Title != "newer work" || missing.Candidates[0].UpdatedAt.IsZero() {
		t.Fatalf("candidates %+v", missing.Candidates)
	}
	if after := h.record(id); after.State != StateClosed || after.AgentSessionID != rec.AgentSessionID {
		t.Fatalf("failed resume changed the record %+v", after)
	}
	if _, err := h.manager.Get(id); err == nil {
		t.Fatal("failed resume left a shell")
	}
	if _, err := h.resume(id, ResumeInput{Side: SideTUI, AgentSessionID: "unlisted", Env: in.Env}); !errors.Is(err, ErrSessionMissing) {
		t.Fatalf("resume with an unlisted choice: %v", err)
	}

	s := h.mustResume(id, ResumeInput{Side: SideTUI, AgentSessionID: "candnew", Env: in.Env})
	waitFor(t, "chosen conversation", func() bool { return strings.Contains(string(s.Buffer()), "> newer question") })
	after := h.record(id)
	if after.AgentSessionID != "candnew" || !slices.Contains(after.PreviousIDs, rec.AgentSessionID) || after.State != StateActive || after.Side != SideTUI {
		t.Fatalf("record after choosing %+v", after)
	}
}

// A terminal UI that exited by itself leaves its shell for its last output;
// resuming replaces that shell under the same ID.
func TestResumeInterruptedTerminal(t *testing.T) {
	h := newHarness(t, 0)
	h.fast()
	in := h.input(omp.Name, SideTUI)
	s := h.create(in)
	id := s.Info().ID
	tuiTurn(t, s, "hello there")
	waitFor(t, "recorded agent session", func() bool { return h.record(id).AgentSessionID != "" })
	if err := syscall.Kill(s.Identity().PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "interrupted", func() bool { return h.record(id).State == StateInterrupted })
	waitFor(t, "exited shell", func() bool { return s.Info().Status == session.StatusExited })

	resumed := h.mustResume(id, ResumeInput{Env: in.Env})
	if resumed == s {
		t.Fatal("exited shell reused")
	}
	select {
	case <-s.Done():
	default:
		t.Fatal("exited shell not removed")
	}
	if got, err := h.manager.Get(id); err != nil || got != resumed {
		t.Fatalf("manager holds %v, %v", got, err)
	}
	waitFor(t, "previous conversation", func() bool { return strings.Contains(string(resumed.Buffer()), "> hello there") })
	if info := resumed.Info(); info.Status == session.StatusExited || h.svc.Metadata(info.ID).State != string(StateActive) || h.svc.Metadata(info.ID).Side != string(SideTUI) {
		t.Fatalf("resumed %+v hybrid %+v", info, h.svc.Metadata(info.ID))
	}
	tuiTurn(t, resumed, "still here")
	noViolations(t, h.store)
}

// Resuming needs a closed or interrupted record; a retry with the same
// request ID gets the first outcome.
func TestResumeRefusals(t *testing.T) {
	h := newHarness(t, 0)
	in := h.input(omp.Name, SideACP)
	id := h.create(in).Info().ID
	repeated := rid()
	if _, err := h.resume(id, ResumeInput{ClientRequestID: repeated, Env: in.Env}); !errors.Is(err, ErrNotArchived) {
		t.Fatalf("resume of an active session: %v", err)
	}
	if err := h.svc.RemoveRecord(ctxT(t), id); !errors.Is(err, ErrNotArchived) {
		t.Fatalf("removing an active record: %v", err)
	}
	if _, err := h.resume("zzzzzzzz", ResumeInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("resume of an unknown record: %v", err)
	}
	if _, err := h.resume(id, ResumeInput{Side: "chat"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("resume to an unknown side: %v", err)
	}
	h.closeSession(id)
	if _, err := h.resume(id, ResumeInput{ClientRequestID: repeated, Env: in.Env}); !errors.Is(err, ErrNotArchived) {
		t.Fatalf("retried request: %v", err)
	}
	release, err := h.svc.claim(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.resume(id, ResumeInput{Env: in.Env}); !errors.Is(err, ErrSwitching) {
		t.Fatalf("resume during another resume: %v", err)
	}
	if err := h.svc.RemoveRecord(ctxT(t), id); !errors.Is(err, ErrSwitching) {
		t.Fatalf("removal during a resume: %v", err)
	}
	release()
	h.mustResume(id, ResumeInput{Env: in.Env})
}

// A full store drops its least recently updated archived record for a new
// session and ends the shell and actor that record left behind.
func TestRecordEvictionEndsLeftoverShell(t *testing.T) {
	h := &harness{t: t, state: t.TempDir(), store: t.TempDir(), logs: &syncBuffer{}}
	r := openRecords(h.state)
	seeded := make([]Record, 0, MaxRecords-1)
	future := time.Now().UTC().Add(24 * time.Hour)
	for i := range MaxRecords - 1 {
		rec := testRecord(limitID(i))
		rec.State = StateClosed
		// Newer than the session below, so eviction reaches it first.
		rec.UpdatedAt = future
		seeded = append(seeded, rec)
	}
	seedRecords(t, r, seeded)
	r.close()
	h.open(0)
	terminal := h.create(h.input(omp.Name, SideTUI))
	interrupted := terminal.Info().ID
	if err := syscall.Kill(terminal.Identity().PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "interrupted", func() bool { return h.record(interrupted).State == StateInterrupted })

	if _, err := h.svc.Create(ctxT(t), h.input(omp.Name, SideTUI)); err != nil {
		t.Fatalf("create at the limit: %v", err)
	}
	if _, err := h.svc.Record(interrupted); !errors.Is(err, ErrNotFound) {
		t.Fatalf("evicted record kept: %v", err)
	}
	if _, err := h.manager.Get(interrupted); err == nil {
		t.Fatal("evicted record's shell kept")
	}
}

// Records list newest first; removing one forgets it for good (and frees
// its place under the limit) but leaves the agent's session alone.
func TestRemoveRecord(t *testing.T) {
	h := &harness{t: t, state: t.TempDir(), store: t.TempDir(), logs: &syncBuffer{}}
	r := openRecords(h.state)
	seeded := make([]Record, 0, MaxRecords-2)
	for i := range MaxRecords - 2 {
		rec := testRecord(limitID(i))
		rec.State = StateClosed
		rec.UpdatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		seeded = append(seeded, rec)
	}
	seedRecords(t, r, seeded)
	r.close()
	h.open(0)
	in := h.input(omp.Name, SideACP)
	closed := h.create(in).Info().ID
	chatTurn(t, h, closed, "keep me")
	h.closeSession(closed)
	agentID := h.record(closed).AgentSessionID
	terminal := h.create(h.input(omp.Name, SideTUI))
	interrupted := terminal.Info().ID
	if err := syscall.Kill(terminal.Identity().PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "interrupted", func() bool { return h.record(interrupted).State == StateInterrupted })

	list := h.recoverable()
	if len(list) != MaxRecords || list[0].ID != interrupted || list[1].ID != closed {
		t.Fatalf("recoverable order: %s, %s of %d", list[0].ID, list[1].ID, len(list))
	}
	all, err := h.svc.Records(false)
	if err != nil || len(all) != MaxRecords {
		t.Fatalf("all records: %d, %v", len(all), err)
	}

	if err := h.svc.RemoveRecord(ctxT(t), closed); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Record(closed); !errors.Is(err, ErrNotFound) {
		t.Fatalf("removed record: %v", err)
	}
	if h.svc.records.reserved(closed) || strings.Contains(h.file(), closed) {
		t.Fatal("removed record kept")
	}
	if _, err := os.Stat(filepath.Join(h.store, "sessions", agentID+".json")); err != nil {
		t.Fatalf("agent session removed with the record: %v", err)
	}
	if err := h.svc.RemoveRecord(ctxT(t), interrupted); err != nil {
		t.Fatal(err)
	}
	if _, err := h.manager.Get(interrupted); err == nil {
		t.Fatal("interrupted shell kept after removal")
	}
	if err := h.svc.RemoveRecord(ctxT(t), interrupted); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second removal: %v", err)
	}
	h.create(h.input(omp.Name, SideTUI))
}

// The record follows the session's repository association: it is kept
// through a restart, so the archived record stays with its worktree, and
// cleared when the association goes away.
func TestRecordKeepsWorkspace(t *testing.T) {
	h := newHarness(t, 0)
	in := h.input(omp.Name, SideTUI)
	s := h.create(in)
	id := s.Info().ID
	if h.record(id).Workspace != nil || strings.Contains(h.file(), `"workspace"`) {
		t.Fatalf("unassociated record has a workspace: %s", h.file())
	}
	want := WorkspaceRef{RepositoryID: "repo0001", WorktreeID: "tree0001"}
	h.svc.SetWorkspaceSource(func(string) *WorkspaceRef { value := want; return &value })

	h.restart()
	rec := h.record(id)
	if rec.State != StateInterrupted || rec.Workspace == nil || *rec.Workspace != want {
		t.Fatalf("record after restart: state %s, workspace %+v", rec.State, rec.Workspace)
	}
	h.svc.timing.observe = 10 * time.Millisecond

	h.mustResume(id, ResumeInput{Side: SideTUI, Env: in.Env})
	if rec := h.record(id); rec.Workspace == nil || *rec.Workspace != want {
		t.Fatalf("record right after resume: workspace %+v", rec.Workspace)
	}

	moved := WorkspaceRef{RepositoryID: "repo0002", WorktreeID: "tree0002"}
	h.svc.SetWorkspaceSource(func(string) *WorkspaceRef { value := moved; return &value })
	waitFor(t, "a resolved association", func() bool {
		rec := h.record(id)
		return rec.Workspace != nil && *rec.Workspace == moved
	})
	h.svc.SetWorkspaceSource(func(string) *WorkspaceRef { return nil })
	h.closeSession(id)
	if rec := h.record(id); rec.State != StateClosed || rec.Workspace != nil {
		t.Fatalf("record after the association went away: state %s, workspace %+v", rec.State, rec.Workspace)
	}
}

func TestRecoveryUnavailableOnCorruptStore(t *testing.T) {
	h := &harness{t: t, state: t.TempDir(), store: t.TempDir(), logs: &syncBuffer{}}
	path := filepath.Join(h.state, "hybrid-sessions.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.open(0)
	if _, err := h.svc.Records(true); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("records: %v", err)
	}
	if _, err := h.resume("abcdefgh", ResumeInput{}); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), path) {
		t.Fatalf("resume: %v", err)
	}
	if err := h.svc.RemoveRecord(ctxT(t), "abcdefgh"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("remove: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{broken" {
		t.Fatalf("corrupt store rewritten: %q", b)
	}
}

type countUpdatedObserver struct {
	id      string
	updated atomic.Int64
}

func (o *countUpdatedObserver) Observe(e session.Event) {
	if e.Type == "updated" && e.Session != nil && e.Session.ID == o.id {
		o.updated.Add(1)
	}
}

// Resuming an ACP session with a recorded agent session ID verifies and loads
// it on a single ACP connection without spawning a second process or waiting
// on background eligibility probes, and suppresses intermediate session-list
// notifications during history replay.
func TestResumeACPReusesSingleConnectionAndSuppressesReplayFlood(t *testing.T) {
	h := newHarness(t, 0)
	realBin := agentPath(t, omp.Name)
	countFile := filepath.Join(t.TempDir(), "spawns.log")
	wrapper := filepath.Join(t.TempDir(), omp.Name)
	script := "#!/bin/sh\nprintf 'spawn\\n' >> '" + countFile + "'\nexec '" + realBin + "' \"$@\"\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	in := h.input(omp.Name, SideACP)
	in.Cmd = []string{wrapper}
	id := h.create(in).Info().ID
	for _, msg := range []string{"first /plan", "second /title", "third", "fourth", "fifth"} {
		chatTurn(t, h, id, msg)
	}
	h.restart()

	// Reset spawn log and saturate background probe slots to prove ACP resume
	// neither spawns a separate probe process nor blocks on maxProbes.
	if err := os.WriteFile(countFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for range cap(h.svc.probes) {
		h.svc.probes <- struct{}{}
	}
	defer func() {
		for range cap(h.svc.probes) {
			<-h.svc.probes
		}
	}()

	obs := &countUpdatedObserver{id: id}
	stop := h.manager.Observe(obs)
	defer stop()

	s := h.mustResume(id, ResumeInput{Side: SideACP, Env: in.Env})
	if users := h.replayedUsers(id); len(users) < 5 {
		t.Fatalf("expected 5 replayed user prompts, got %q", users)
	}
	if s.Info().Preview == "" {
		t.Fatal("resumed session lost its final preview")
	}
	raw, err := os.ReadFile(countFile)
	if err != nil {
		t.Fatal(err)
	}
	if spawns := len(strings.Fields(string(raw))); spawns != 1 {
		t.Fatalf("ACP resume spawned %d agent processes, want 1", spawns)
	}
	if got := obs.updated.Load(); got > 2 {
		t.Fatalf("ACP resume published %d intermediate updated events during replay, want <= 2", got)
	}
}

// Normal ACP resume loads the recorded agent session directly without calling
// session/list, and only falls back to session/list on the same connection
// when loading fails because the session is gone.
func TestResumeACPSkipsListSessionsUnlessLoadFails(t *testing.T) {
	h := newHarness(t, 0)
	in := h.input(omp.Name, SideACP)
	id := h.create(in).Info().ID
	chatTurn(t, h, id, "keep fast path")
	rec := h.record(id)
	h.closeSession(id)

	// Fail session/list to prove a healthy ACP resume never calls it.
	envNoList := make(map[string]string, len(in.Env)+1)
	for k, v := range in.Env {
		envNoList[k] = v
	}
	envNoList["FAKEAGENT_FAIL"] = "session/list=-32000"
	h.mustResume(id, ResumeInput{Side: SideACP, Env: envNoList})
	if users := h.replayedUsers(id); !slices.Contains(users, "keep fast path") {
		t.Fatalf("replayed users %q", users)
	}

	// Delete the stored agent session and verify fallback still returns
	// *SessionMissingError with candidates on a single ACP process.
	h.closeSession(id)
	if err := os.Remove(filepath.Join(h.store, "sessions", rec.AgentSessionID+".json")); err != nil {
		t.Fatal(err)
	}
	h.storeSession("cand1", rec.Cwd, "replacement", time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), "hello")
	_, err := h.resume(id, ResumeInput{Side: SideACP, Env: in.Env})
	var missing *SessionMissingError
	if !errors.As(err, &missing) || len(missing.Candidates) != 1 || missing.Candidates[0].AgentSessionID != "cand1" {
		t.Fatalf("missing session fallback: err=%v candidates=%+v", err, missing)
	}
}

// TUI resume does not block waiting for its read-only probe sidecar to finish
// graceful shutdown after session/list already returned.
func TestResumeTUIDoesNotBlockOnProbeShutdown(t *testing.T) {
	h := newHarness(t, 0)
	realBin := agentPath(t, omp.Name)
	wrapper := filepath.Join(t.TempDir(), omp.Name)
	// When invoked in ACP mode (--mode acp), run fakeagent and then linger
	// 800ms before exiting so a synchronous Sidecar.Stop would stall Resume.
	script := "#!/bin/sh\n'" + realBin + "' \"$@\"\ncode=$?\ncase \" $* \" in\n  *\" acp \"*) sleep 0.8 ;;\nesac\nexit $code\n"
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	in := h.input(omp.Name, SideACP)
	in.Cmd = []string{wrapper}
	id := h.create(in).Info().ID
	chatTurn(t, h, id, "fast tui resume")
	h.closeSession(id)

	start := time.Now()
	s := h.mustResume(id, ResumeInput{Side: SideTUI, Env: in.Env})
	elapsed := time.Since(start)
	if elapsed >= 650*time.Millisecond {
		t.Fatalf("TUI resume waited %v for probe shutdown, want < 650ms", elapsed)
	}
	waitFor(t, "resumed TUI conversation", func() bool {
		return strings.Contains(string(s.Buffer()), "> fast tui resume")
	})
}
