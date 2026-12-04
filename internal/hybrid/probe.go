package hybrid

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/rainchan/webmux/internal/acp"
	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/session"
)

// optionsProbeTimeout bounds one agent options probe, from the connector
// check to session/new: agents can take seconds to open a session.
const optionsProbeTimeout = 45 * time.Second

// ProbeAgentOptions starts a temporary ACP process for a chat-first start
// of in, opens a new agent session in in.Cwd only to read the options the
// agent offers, then closes it (session/close when supported) and ends the
// process. No WebMux session or record is created; the options are
// remembered for in.ConfigID as a chat session's report would be. It
// shares the eligibility probes' limit (maxProbes). A missing connector is
// a *ConnectorMissingError, a failed agent call ErrAgent.
func (s *Service) ProbeAgentOptions(ctx context.Context, in CreateInput) ([]ConfigOption, error) {
	if err := s.beginOperation(); err != nil {
		return nil, err
	}
	releaseStarting := true
	defer func() {
		if releaseStarting {
			s.starting.Done()
		}
	}()
	in.StartSide = SideACP
	cmd, _, cwd, err := s.admit(in)
	if err != nil {
		return nil, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, optionsProbeTimeout)
	stopOnClose := context.AfterFunc(s.closeCtx, cancel)
	defer func() {
		stopOnClose()
		cancel()
	}()
	probeErr := func(err error) error {
		if ctx.Err() == nil && s.closeCtx.Err() != nil {
			return fmt.Errorf("%w: 服务已关闭", ErrUnavailable)
		}
		return err
	}
	select {
	case s.probes <- struct{}{}:
	case <-probeCtx.Done():
		return nil, probeErr(probeCtx.Err())
	}
	releaseProbe := true
	defer func() {
		if releaseProbe {
			<-s.probes
		}
	}()
	shell, err := s.manager.ProbeShell(session.CreateInput{Cwd: cwd, Cmd: cmd.TUIArgv(), Env: in.Env, ConfigID: in.ConfigID})
	if err != nil {
		return nil, shellError(err)
	}
	tools, err := prepareACP(probeCtx, cmd, shell)
	if err != nil {
		return nil, probeErr(err)
	}
	s.runPretrust(probeCtx, cmd, shell)
	argv, _ := cmd.ACPArgv()
	sidecar, err := shell.StartSidecar(argv, cmd.ProtocolOnFD3(), tools.env)
	if err != nil {
		return nil, startFailure(cmd, err).err
	}
	link := &acpLink{sidecar: sidecar}
	link.conn = acp.NewConn(sidecar.Stdout(), sidecar.Stdin(), acp.Options{Logger: s.log})
	releaseSync := true
	defer func() {
		if releaseSync {
			_ = link.releaseWithin(probeCtx)
		}
	}()
	init, err := link.conn.Initialize(probeCtx, acp.Implementation{Name: "webmux", Title: "WebMux", Version: s.version}, nil)
	if err != nil {
		if s.closeCtx.Err() != nil {
			_ = link.stop()
			releaseSync = false
			return nil, probeErr(err)
		}
		s.log.Warn("hybrid options probe failed", "config", in.ConfigID, "method", acp.MethodInitialize, "error", err)
		_ = link.stop()
		releaseSync = false
		if missing := exitedNotFound(cmd, sidecar); missing != nil {
			return nil, missing.err
		}
		return nil, agentFailure(acp.MethodInitialize, err, sidecar).err
	}
	link.caps = init.AgentCapabilities.SessionCapabilities
	res, err := link.conn.NewSession(probeCtx, acp.NewSessionRequest{Cwd: cwd})
	if err != nil {
		if s.closeCtx.Err() != nil {
			return nil, probeErr(err)
		}
		s.log.Warn("hybrid options probe failed", "config", in.ConfigID, "method", acp.MethodSessionNew, "error", err)
		return nil, agentFailure(acp.MethodSessionNew, err, sidecar).err
	}
	link.sessionID = res.SessionID
	options := configOptions(res.ConfigOptions, cmd.Profile.ModelChoiceValues)
	applySeeds(options, cmd)
	s.options.remember(in.ConfigID, options, time.Now())
	// Release the temporary probe session and sidecar asynchronously so the
	// caller receives options immediately instead of stalling behind sidecar
	// shutdown. Service.Close still converges because s.starting and s.probes
	// stay held until cleanup finishes.
	releaseSync = false
	releaseProbe = false
	releaseStarting = false
	go func() {
		defer s.starting.Done()
		defer func() { <-s.probes }()
		_ = link.releaseWithin(s.closeCtx)
	}()
	return options, nil
}

// sessions runs a temporary ACP process that only initializes and lists the
// sessions in cwd, page by page until one is session until or the pages
// run out (at most probePages). It never loads or resumes a session, so it
// is never a second writer. A profile connector is checked first. At most
// maxProbes run at once, server-wide.
func (a *actor) sessions(ctx context.Context, cwd, until string) ([]acp.SessionInfo, error) {
	select {
	case a.svc.probes <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	releaseProbe := true
	defer func() {
		if releaseProbe {
			<-a.svc.probes
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	tools, err := a.prepareACP(ctx)
	if err != nil {
		return nil, err
	}
	a.svc.runPretrust(ctx, a.cmd, a.shell)
	argv, _ := a.cmd.ACPArgv()
	sidecar, err := a.shell.StartSidecar(argv, a.cmd.ProtocolOnFD3(), tools.env)
	if err != nil {
		return nil, startFailure(a.cmd, err).err
	}
	link := &acpLink{sidecar: sidecar}
	link.conn = acp.NewConn(sidecar.Stdout(), sidecar.Stdin(), acp.Options{Logger: a.svc.log})
	stopSync := true
	defer func() {
		if stopSync {
			_ = link.stop()
		}
	}()
	init, err := link.conn.Initialize(ctx, acp.Implementation{Name: "webmux", Title: "WebMux", Version: a.svc.version}, nil)
	if err == nil && init.AgentCapabilities.SessionCapabilities.List == nil {
		err = errMissingCapability
	}
	if err != nil {
		a.svc.log.Warn("hybrid probe failed", "id", a.id, "method", acp.MethodInitialize, "error", err)
		_ = link.stop()
		stopSync = false
		if missing := exitedNotFound(a.cmd, sidecar); missing != nil {
			return nil, missing.err
		}
		return nil, agentFailure(acp.MethodInitialize, err, sidecar).err
	}
	out, err := a.listSessionsOn(ctx, link.conn, sidecar, cwd, until)
	if err != nil {
		return nil, err
	}
	// When the caller is verifying a specific session ID that was found, the
	// read-only probe never opened or locked a session and the actor stays
	// alive; finish waiting for probe shutdown in the background so TUI resume
	// does not stall behind graceful exit. If the session was not found, stop
	// synchronously so an immediate retry with a candidate never sees a
	// lingering probe process for the same session ID.
	if until != "" && slices.ContainsFunc(out, func(s acp.SessionInfo) bool { return s.SessionID == until }) {
		stopSync = false
		releaseProbe = false
		_ = link.conn.Close()
		_ = sidecar.Stdin().Close()
		a.subtask(func() {
			defer func() { <-a.svc.probes }()
			_ = link.stop()
		})
	}
	return out, nil
}

// listSessionsOn paginates session/list on an already-initialized ACP
// connection until session until is seen or probePages pages are read.
func (a *actor) listSessionsOn(ctx context.Context, conn *acp.Conn, sidecar *session.Sidecar, cwd, until string) ([]acp.SessionInfo, error) {
	var out []acp.SessionInfo
	cursor := ""
	for range probePages {
		resp, err := conn.ListSessions(ctx, acp.ListSessionsRequest{Cwd: cwd, Cursor: cursor})
		if err != nil {
			a.svc.log.Warn("hybrid probe failed", "id", a.id, "method", acp.MethodSessionList, "error", err)
			return nil, agentFailure(acp.MethodSessionList, err, sidecar).err
		}
		out = append(out, resp.Sessions...)
		if resp.NextCursor == "" || (until != "" && slices.ContainsFunc(resp.Sessions, func(s acp.SessionInfo) bool { return s.SessionID == until })) {
			break
		}
		cursor = resp.NextCursor
	}
	return out, nil
}

// applySeeds folds the chat-side values derived from the launch arguments
// into the probed options, so a picker that has no session yet defaults to
// what a fresh chat of this config would open with.
func applySeeds(options []ConfigOption, cmd agentprofile.Command) {
	seeds, _ := cmd.ChatConfig()
	for _, seed := range seeds {
		for i := range options {
			option := &options[i]
			if option.ID != seed.ConfigID {
				continue
			}
			if option.Enabled != nil {
				if enabled, err := strconv.ParseBool(seed.Value); err == nil {
					*option.Enabled = enabled
				}
				break
			}
			if slices.ContainsFunc(option.Options, func(c ConfigChoice) bool {
				return c.Value == seed.Value
			}) {
				option.Value = seed.Value
			}
			break
		}
	}
}
