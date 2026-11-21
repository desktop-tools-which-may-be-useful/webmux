package hybrid

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"time"

	"github.com/rainchan/webmux/internal/acp"
	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/session"
)

// Reasons switching to chat is unavailable, in the order the conditions
// are checked (agent-session-identity).
const (
	ReasonUnknownAgent     = "unknown_agent"
	ReasonConnectorMissing = "connector_missing"
	ReasonNotRoot          = "not_root"
	ReasonNoSessionID      = "no_session_id"
	ReasonNotListed        = "not_listed"
	ReasonOccupied         = "occupied"
	// ReasonChecking: the session/list probe has not answered yet.
	ReasonChecking = "checking"
)

const (
	// maxProbes bounds the eligibility probes running at once, server-wide.
	maxProbes = 2
	// probeTimeout bounds one probe, from process start to the last page.
	probeTimeout = 15 * time.Second
	// probePages bounds the session/list pages one probe reads.
	probePages = 20
	// lockReadEvery bounds how often a terminal's open files are read for
	// its writer locks.
	lockReadEvery = 2 * time.Second
	// maxProbeErrorRetries bounds automatic retries after a transient probe
	// failure when no new terminal output arrives.
	maxProbeErrorRetries = 2
	// maxTitleProbeRetries bounds follow-up probes after a listed target
	// still has no OSC 0/2 or session/list title.
	maxTitleProbeRetries = 2
)

// IneligibleError refuses a switch to chat: Reason is an eligibility code.
type IneligibleError struct {
	Reason string
}

func (e *IneligibleError) Error() string {
	return ErrNotEligible.Error() + ": " + reasonText(e.Reason)
}

func (e *IneligibleError) Unwrap() error { return ErrNotEligible }

// reasonText is the user-facing text of an eligibility reason.
func reasonText(reason string) string {
	switch reason {
	case ReasonUnknownAgent:
		return "未识别到支持的 Agent"
	case ReasonConnectorMissing:
		return "未安装 ACP 连接器"
	case ReasonNotRoot:
		return "Agent 不是由本会话直接启动的"
	case ReasonNoSessionID:
		return "请先在 TUI 中发送一条消息"
	case ReasonNotListed:
		return "会话尚未保存或找不到会话"
	case ReasonOccupied:
		return "该会话已在另一个会话中打开"
	case ReasonChecking:
		return "正在核对会话"
	}
	return reason
}

// target is the agent session the terminal has open, and the resolved cwd
// its agent lists it under. An empty sid stands for the sessions updated
// since the terminal run started, when a profile's locks cannot tell
// which one the terminal has open.
type target struct {
	sid, cwd string
}

// probe outcomes for the current target.
type probeResult int

const (
	probePending probeResult = iota
	probeListed
	probeNotListed
)

// probeAnswer is a finished probe: whether the target is listed, its
// listed title when sid is set, and for an empty sid the candidate sessions.
type probeAnswer struct {
	listed     bool
	title      string
	candidates []Candidate
	err        error
}

// probeState is condition 5 for the terminal's current target: checked
// after the target changes (debounced), once when a not-yet-listed target
// enters its first turn, again once the terminal is idle after output since
// the last check while it was not listed yet (or still lacks a title), and
// right before a switch.
type probeState struct {
	key     target
	result  probeResult
	timer   *time.Timer
	running bool
	again   bool
	// sawBusy records whether the terminal entered a turn while key was
	// not yet listed, so one mid-turn probe runs when an agent pre-emits
	// a new conversation ID on /new before the first message.
	sawBusy bool
	// errRetries counts automatic retries after transient probe errors for
	// key since the last terminal activity.
	errRetries int
	// titleRetries counts follow-up probes run while key is already listed
	// but the unnamed terminal session still shows its placeholder title.
	titleRetries int
	// checked is when the last probe of key started.
	checked time.Time
	// rawCwd and cwd cache the symlink resolution of the identity's cwd.
	rawCwd, cwd string
}

// observeLoop has the actor look at its terminal every timing.observe.
func (a *actor) observeLoop() {
	tick := time.NewTicker(a.svc.timing.observe)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			a.post(a.observe)
		case <-a.quit:
			return
		}
	}
}

// observe follows the terminal side's agent: its session ID (an ID change
// is shown and recorded) and the switch eligibility.
func (a *actor) observe() {
	if a.side != SideTUI || a.state != StateActive || a.isClosing() || a.starting || a.switching != nil {
		return
	}
	id, ident, known := a.identify()
	if known && ident.Agent == a.cmd.Profile.Name && ident.AgentSessionID != "" && ident.AgentSessionID != a.agentSessionID {
		id.Title, id.TitleSeq = a.agentSessionChanged(ident.AgentSessionID, id.Title, id.TitleSeq)
	}
	a.observeTerminalTitle(id.Title, id.TitleSeq)
	if a.dirty {
		a.shell.SetOverlay(a.overlay())
	}
	info := a.shell.Info()
	a.saveShellInfo(info)
	t, reason := a.assess(id, ident, known)
	if reason == "" {
		switch {
		case t != a.probe.key:
			a.stopProbeTimer()
			a.probe = probeState{key: t, rawCwd: a.probe.rawCwd, cwd: a.probe.cwd, running: a.probe.running}
			a.scheduleProbe(a.svc.timing.probeDelay)
		case a.probe.result == probeNotListed && a.probe.timer == nil && !a.probe.running &&
			!a.probe.sawBusy && a.tuiTurnBusy(info):
			a.probe.sawBusy = true
			a.probe.errRetries = 0
			a.scheduleProbe(a.svc.timing.probeDelay)
		case a.probe.result == probeNotListed && a.probe.timer == nil && !a.probe.running &&
			!tuiBusy(info) && info.LastActiveAt.After(a.probe.checked):
			a.probe.errRetries = 0
			a.scheduleProbe(a.svc.timing.probeDelay)
		case a.probe.result == probeListed && a.probe.timer == nil && !a.probe.running &&
			!tuiBusy(info) && info.LastActiveAt.After(a.probe.checked) &&
			a.needsListedTitle(t.sid) && a.probe.titleRetries < maxTitleProbeRetries:
			a.probe.titleRetries++
			a.scheduleProbe(a.svc.timing.probeDelay)
		}
		reason = a.listedReason(t)
	}
	a.setEligibility(reason)
}

// identify reads the terminal's identity and the profile's view of it. A
// lock- or registry-tracking profile gets its session ID from that source.
// When terminal signals don't identify the agent (e.g. qoder/qodercn don't
// emit OSC 7501), fall back to process executable matching.
func (a *actor) identify() (session.Identity, agentprofile.Identity, bool) {
	id := a.shell.Identity()
	ident, known := a.svc.agents.Identify(signals(id))
	if known && ident.Agent == a.cmd.Profile.Name {
		switch {
		case a.tracksLocks():
			ident.AgentSessionID = a.lockedSession(id)
		case a.tracksRegistry():
			ident.AgentSessionID = a.registeredSession(id)
		}
		return id, ident, known
	}
	// Fallback: identify from the native agent root, or exactly one native
	// direct child of this command's launcher. A declared command trusts that
	// process over a signal naming another agent: an external agent can be a
	// wrapper of, or share an executable with, a built-in one.
	foreign := known && ident.Agent != a.cmd.Profile.Name && a.cmd.Declared()
	if (!known || foreign) && id.PID != 0 && id.Executable != "" {
		process, ok := a.agentProcess()
		if ok {
			fallback := agentprofile.Identity{Agent: a.cmd.Profile.Name, Cwd: process.Cwd}

			switch {
			case a.tracksLocks():
				fallback.AgentSessionID = a.lockedSession(id)
			case a.tracksRegistry():
				fallback.AgentSessionID = a.registeredSession(id)
			}
			return id, fallback, true
		}
	}
	return id, ident, known
}

// agentSessionChanged follows the terminal to another agent session
// (/new, /resume, /fork): the record keeps the previous ID and every
// device is told. The first ID a terminal reports is no change.
func (a *actor) agentSessionChanged(sid, title string, seq uint64) (string, uint64) {
	old := a.agentSessionID
	a.agentSessionID = sid
	if old != "" {
		if a.shell != nil {
			title, seq = a.shell.ClearTerminalTitleIf(a.termTitle, a.termTitleSeq)
		}
		a.termTitle, a.termTitleSeq = "", 0
		if a.titleSession == old {
			a.title, a.titleSession = "", ""
		}
		a.chat.IDChange = &IDChange{From: old, To: sid}
		a.svc.log.Info("hybrid agent session changed", "id", a.id)
	}
	var resetTitle string
	a.record(false, func(r *Record) {
		r.SetAgentSessionID(sid)
		if old != "" && r.Name == "" {
			r.Title = filepath.Base(r.Cwd)
			resetTitle = r.Title
		}
	})
	if resetTitle != "" {
		a.recordTitle = resetTitle
	}
	a.dirty = true
	return title, seq
}

// assess checks conditions 1 to 4: a known agent of this session's
// profile, its connector installed, running as the PTY's root process (or
// under its launcher), with a session ID: the one the terminal reports, or
// else the one its run was started to resume. A lock-tracking profile
// whose locks do not tell gets the recently updated sessions as target
// (empty sid). It returns the target or the first failed condition's
// reason.
func (a *actor) assess(id session.Identity, ident agentprofile.Identity, known bool) (target, string) {
	sid := ident.AgentSessionID
	if sid == "" && !a.tracksRegistry() {
		sid = a.resumedSID
	}
	if !known || ident.Agent != a.cmd.Profile.Name {
		return target{}, ReasonUnknownAgent
	}
	if reason := a.connectorReason(); reason != "" {
		return target{}, reason
	}
	switch {
	case !a.agentIsRoot(id):
		return target{}, ReasonNotRoot
	case sid == "" && !a.identityFallback():
		return target{}, ReasonNoSessionID
	}
	raw := ident.Cwd
	if raw == "" {
		raw = a.cwd
	}
	if raw != a.probe.rawCwd {
		cwd, err := filepath.EvalSymlinks(raw)
		if err != nil {
			cwd = raw
		}
		a.probe.rawCwd, a.probe.cwd = raw, cwd
	}
	return target{sid: sid, cwd: a.probe.cwd}, ""
}

// listedReason is conditions 5 and 6 for the current target. A session a
// lock-tracking profile holds but has not saved yet is waiting for its
// first message.
func (a *actor) listedReason(t target) string {
	switch {
	case a.probe.key != t || a.probe.result == probePending:
		return ReasonChecking
	case a.probe.result == probeNotListed && (t.sid == "" || a.tracksLocks() || a.tracksRegistry()):
		return ReasonNoSessionID
	case a.probe.result == probeNotListed:
		return ReasonNotListed
	case t.sid != "" && a.svc.occupied(a.id, t.sid):
		return ReasonOccupied
	case t.sid != "" && a.externallyHeld(t.sid, false):
		return ReasonOccupied
	}
	return ""
}

func (a *actor) setEligibility(reason string) {
	e := Eligibility{Available: reason == "", Reason: reason}
	if reason == ReasonConnectorMissing {
		e.Connector = a.cmd.Connector()
	}
	if a.chat.Eligibility != e {
		a.chat.Eligibility = e
		a.dirty = true
	}
}

// stopProbeTimer cancels any pending debounced probe timer.
func (a *actor) stopProbeTimer() {
	if a.probe.timer != nil {
		a.probe.timer.Stop()
		a.probe.timer = nil
	}
}

// tuiTurnBusy reports whether the terminal UI is in a real turn, excluding
// any startup quiet window configured on the agent profile.
func (a *actor) tuiTurnBusy(info session.Info) bool {
	return tuiBusy(info) && time.Since(a.runStart) >= a.cmd.Profile.StartupQuiet
}

// scheduleProbe checks the current target after delay.
func (a *actor) scheduleProbe(delay time.Duration) {
	a.stopProbeTimer()
	key := a.probe.key
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() { a.post(func() { a.probeDue(key, timer) }) })
	a.probe.timer = timer
}

// probeDue starts the debounced probe of key unless the target moved on,
// a switch is in progress, or timer was superseded; with one running it
// runs again afterwards.
func (a *actor) probeDue(key target, timer *time.Timer) {
	if timer != nil {
		if a.probe.timer != timer {
			return
		}
		a.probe.timer = nil
	}
	if key != a.probe.key || a.side != SideTUI || a.switching != nil || a.isClosing() || a.stopped {
		return
	}
	a.probe.checked = time.Now()
	if a.probe.running {
		a.probe.again = true
		return
	}
	a.probe.running = true
	a.runProbe(key, func(ans probeAnswer) { a.probed(key, ans) })
}

// probed records a background probe's answer. A missing connector sends
// the check back to condition 2 and the target is probed again once the
// connector is found. Transient probe errors and idle listed-but-untitled
// sessions schedule bounded follow-up probes without regressing an already
// listed target.
func (a *actor) probed(key target, ans probeAnswer) {
	a.probe.running = false
	switch {
	case errors.Is(ans.err, ErrConnectorMissing):
		a.setConnector(ans.err)
		a.stopProbeTimer()
		a.probe.key = target{}
	case key == a.probe.key && !errors.Is(ans.err, context.Canceled):
		if ans.err != nil {
			if a.probe.result != probeListed {
				a.probe.result = probeNotListed
				if !a.probe.again && a.probe.errRetries < maxProbeErrorRetries {
					a.probe.errRetries++
					a.scheduleProbe(2 * a.svc.timing.probeDelay)
				}
			} else if !a.probe.again && a.shell != nil && !tuiBusy(a.shell.Info()) &&
				a.needsListedTitle(key.sid) && a.probe.titleRetries < maxTitleProbeRetries {
				a.probe.titleRetries++
				a.scheduleProbe(2 * a.svc.timing.probeDelay)
			}
		} else if ans.listed {
			a.probe.result = probeListed
			a.probe.errRetries = 0
			a.adoptProbeTitle(key.sid, ans)
			if a.dirty && a.shell != nil {
				a.shell.SetOverlay(a.overlay())
			}
			if !a.probe.again && a.shell != nil && !tuiBusy(a.shell.Info()) &&
				a.needsListedTitle(key.sid) && a.probe.titleRetries < maxTitleProbeRetries {
				a.probe.titleRetries++
				a.scheduleProbe(2 * a.svc.timing.probeDelay)
			}
		} else if a.probe.result != probeListed {
			a.probe.result = probeNotListed
		}
	}
	if a.probe.again {
		a.probe.again = false
		a.stopProbeTimer()
		a.probeDue(a.probe.key, nil)
	}
	a.observe()
}

// runProbe checks t in a subtask and posts done with the answer.
func (a *actor) runProbe(t target, done func(probeAnswer)) {
	a.probes.Add(1)
	since := a.runStart
	go func() {
		defer a.probes.Done()
		ans := a.listed(a.probeCtx, t, since)
		a.post(func() { done(ans) })
	}()
}

// listed reports whether t.sid is among the sessions its agent lists in
// t.cwd; for an empty sid, the sessions there updated after since are the
// candidates, listed when there is one at least.
func (a *actor) listed(ctx context.Context, t target, since time.Time) probeAnswer {
	sessions, err := a.sessions(ctx, t.cwd, t.sid)
	if err != nil {
		return probeAnswer{err: err}
	}
	if t.sid != "" {
		i := slices.IndexFunc(sessions, func(s acp.SessionInfo) bool { return s.SessionID == t.sid })
		if i < 0 {
			return probeAnswer{}
		}
		return probeAnswer{listed: true, title: sessions[i].Title}
	}
	var recent []Candidate
	for _, c := range candidates(sessions) {
		if c.UpdatedAt.After(since) {
			recent = append(recent, c)
		}
	}
	return probeAnswer{listed: len(recent) > 0, candidates: recent}
}

// occupied reports whether another session has agent session sid open:
// an active hybrid session's record, or any session's terminal signals,
// ordinary sessions included (D26).
func (s *Service) occupied(self, sid string) bool {
	if s.records.agentInUse(self, sid) {
		return true
	}
	for _, info := range s.manager.List() {
		if info.ID == self {
			continue
		}
		id, err := s.manager.Identity(info.ID)
		if err != nil {
			continue
		}
		if ident, ok := s.agents.Identify(signals(id)); ok && ident.AgentSessionID == sid {
			return true
		}
	}
	return false
}
