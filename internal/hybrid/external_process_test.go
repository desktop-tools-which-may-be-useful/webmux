package hybrid

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/agent/opencode"
	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/session"
)

// newHarnessWithAgents builds a harness whose manager and service read one
// injected registry instead of the built-ins. It repeats harness.open so
// service_test.go stays identical to upstream.
func newHarnessWithAgents(t *testing.T, scrollback int, registry *agentprofile.Registry, configure ...func(*session.Options)) *harness {
	t.Helper()
	h := &harness{t: t, state: t.TempDir(), store: t.TempDir(), logs: &syncBuffer{}, configure: configure}
	options := session.Options{DefaultCwd: t.TempDir(), ScrollbackBytes: scrollback, SubmitDelay: registry.SubmitDelay}
	for _, configure := range h.configure {
		configure(&options)
	}
	h.manager = session.NewManager(options)
	h.svc = New(Options{Agents: registry, StateDir: h.state, Manager: h.manager, ScrollbackBytes: scrollback, Version: "test", Logger: slog.New(slog.NewTextHandler(h.logs, nil)), Uploads: func(_, path string) (string, error) { return trust(path) }})
	svc, manager := h.svc, h.manager
	t.Cleanup(func() {
		svc.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		manager.Shutdown(ctx)
	})
	return h
}

func TestSelectDeclaredAgentProcess(t *testing.T) {
	agent := agentprofile.Spec{
		ProcessExecutables: []string{"acme-native"},
		Commands: []agentprofile.CommandSpec{{
			Match:    []string{"isolate-run", "acme", "work"},
			ACP:      []string{"acme-bridge", "serve"},
			Resume:   []string{"isolate-run", "acme", "work", "resume"},
			Launcher: "sandbox-root",
		}},
	}.Agent("acme")
	cmd, err := agentprofile.NewRegistry(agent).Parse([]string{"isolate-run", "acme", "work"})
	if err != nil {
		t.Fatal(err)
	}

	root := session.ProcessFacts{PID: 10, Executable: "sandbox-root", Cwd: "/launcher"}
	native := session.ProcessFacts{PID: 11, Executable: "acme-native", Cwd: "/agent"}
	unrelated := session.ProcessFacts{PID: 12, Executable: "helper", Cwd: "/helper"}

	tests := []struct {
		name      string
		processes []session.ProcessFacts
		wantOK    bool
		wantPID   int
		wantCwd   string
	}{
		{name: "native root", processes: []session.ProcessFacts{{PID: 20, Executable: "acme-native", Cwd: "/root"}}, wantOK: true, wantPID: 20, wantCwd: "/root"},
		{name: "launcher with no native child", processes: []session.ProcessFacts{root, unrelated}},
		{name: "launcher with one native child", processes: []session.ProcessFacts{root, unrelated, native}, wantOK: true, wantPID: 11, wantCwd: "/agent"},
		{name: "launcher with two native children", processes: []session.ProcessFacts{root, native, session.ProcessFacts{PID: 13, Executable: "acme-native", Cwd: "/other"}}},
		{name: "undeclared root", processes: []session.ProcessFacts{{PID: 30, Executable: "other-launcher", Cwd: "/other"}, native}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := selectAgentProcess(cmd, test.processes)
			if ok != test.wantOK || got.PID != test.wantPID || got.Cwd != test.wantCwd {
				t.Fatalf("selectAgentProcess() = %+v, %v; want PID %d cwd %q, %v", got, ok, test.wantPID, test.wantCwd, test.wantOK)
			}
		})
	}
}

// TestDeclaredAgentOverForeignSignal: a declared agent runs as the process it
// declares, and that outranks a terminal signal naming another agent. An
// external agent can share an executable with, or announce the app of, a
// built-in one, and naming the built-in refuses the switch to the chat.
func TestDeclaredAgentOverForeignSignal(t *testing.T) {
	// Switching depends on the process chain, and process facts need a machine
	// identity, so an archive without one cannot reach eligibility.
	if _, ok := session.LookupProcess(os.Getpid()); !ok {
		t.Skip("process facts are not readable in this environment")
	}
	exe := filepath.Join(t.TempDir(), "acme-cli")
	binary, err := os.ReadFile(agentPath(t, opencode.Name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, binary, 0o755); err != nil {
		t.Fatal(err)
	}
	declared := agentprofile.Spec{
		ProcessExecutables: []string{"acme-cli"},
		Commands: []agentprofile.CommandSpec{{
			Match:  []string{"acme-cli"},
			ACP:    []string{exe, "acp"},
			Resume: []string{exe, "resume"},
		}},
	}.Agent("acme")
	h := newHarnessWithAgents(t, 0, agentprofile.NewRegistry(opencode.Agent, declared))
	h.fast()

	in := h.input(opencode.Name, SideTUI)
	in.Cmd = []string{exe}
	s := h.create(in)
	id := s.Info().ID
	tuiTurn(t, s, "first")

	// The terminal keeps naming the built-in agent, so only this session's
	// command can say which agent runs here.
	claimed := actorState(h, id, func(a *actor) string {
		ident, _ := a.svc.agents.Identify(signals(a.shell.Identity()))
		return ident.Agent
	})
	if claimed != opencode.Name {
		t.Fatalf("terminal signals name agent %q", claimed)
	}
	h.waitEligible(id)
	h.mustSwitch(id, SideACP)
	if sid := h.svc.Metadata(id).AgentSessionID; sid == nil || *sid == "" {
		t.Fatalf("chat opened on %+v", h.svc.Metadata(id))
	}
}
