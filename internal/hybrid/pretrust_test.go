package hybrid

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/session"
)

// pretrustHarness builds a service whose one declared agent's pretrust argv
// is a script appending "$PWD" to marker, so the test observes exactly which
// directory the command ran in. The ACP argv is /bin/true-equivalent: the
// start fails after pretrust ran, which is all these tests assert.
func pretrustHarness(t *testing.T, pretrust bool, pretrustArgv []string) (*Service, string) {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "marker")
	script := filepath.Join(t.TempDir(), "trust-cmd")
	body := "#!/bin/sh\nprintf '%s\\n' \"$PWD\" >> " + marker + "\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "declared-agent")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	argv := []string{script}
	if pretrustArgv != nil {
		argv = pretrustArgv
	}
	spec := agentprofile.Spec{
		ProcessExecutables: []string{filepath.Base(exe)},
		Commands: []agentprofile.CommandSpec{{
			Match:    []string{filepath.Base(exe)},
			ACP:      []string{exe, "acp"},
			Resume:   []string{exe, "--session"},
			Pretrust: argv,
		}},
	}
	registry := agentprofile.NewRegistry(spec.Agent("declared"))
	manager := session.NewManager(session.Options{DefaultCwd: t.TempDir(), ScrollbackBytes: 65536})
	logs := &syncBuffer{}
	svc := New(Options{Agents: registry, StateDir: t.TempDir(), Manager: manager, ScrollbackBytes: 65536, Version: "test", Logger: slog.New(slog.NewTextHandler(logs, nil)), AgentPretrust: pretrust})
	t.Cleanup(func() {
		svc.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		manager.Shutdown(ctx)
	})
	t.Setenv("HOME", t.TempDir())
	return svc, marker
}

func TestPretrustRunsInSessionDirectory(t *testing.T) {
	svc, marker := pretrustHarness(t, true, nil)
	work := t.TempDir()
	cmd, err := svc.agents.Parse([]string{"declared-agent"})
	if err != nil {
		t.Fatal(err)
	}
	shell, err := svc.manager.ProbeShell(session.CreateInput{Cwd: work, Cmd: cmd.TUIArgv()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	svc.runPretrust(ctx, cmd, shell)
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("pretrust command did not run: %v", err)
	}
	want, _ := filepath.EvalSymlinks(work)
	if got := string(data); got != want+"\n" {
		t.Fatalf("pretrust ran in %q, want %q", got, want)
	}
}

func TestPretrustDisabledLeavesAgentToItsOwnGate(t *testing.T) {
	svc, marker := pretrustHarness(t, false, nil)
	work := t.TempDir()
	cmd, err := svc.agents.Parse([]string{"declared-agent"})
	if err != nil {
		t.Fatal(err)
	}
	shell, err := svc.manager.ProbeShell(session.CreateInput{Cwd: work, Cmd: cmd.TUIArgv()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	svc.runPretrust(ctx, cmd, shell)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("disabled pretrust ran: %v", err)
	}
}

func TestPretrustRefusesHomeAndAncestors(t *testing.T) {
	svc, marker := pretrustHarness(t, true, nil)
	home := t.TempDir()
	t.Setenv("HOME", home)
	cmd, err := svc.agents.Parse([]string{"declared-agent"})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{home, filepath.Dir(home), "/"} {
		shell, err := svc.manager.ProbeShell(session.CreateInput{Cwd: dir, Cmd: cmd.TUIArgv()})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		svc.runPretrust(ctx, cmd, shell)
		cancel()
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("broad directory pretrusted: %v", err)
	}
}

func TestPretrustFailureNeverBlocks(t *testing.T) {
	failing := filepath.Join(t.TempDir(), "fails")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	svc, _ := pretrustHarness(t, true, []string{failing})
	work := t.TempDir()
	cmd, err := svc.agents.Parse([]string{"declared-agent"})
	if err != nil {
		t.Fatal(err)
	}
	shell, err := svc.manager.ProbeShell(session.CreateInput{Cwd: work, Cmd: cmd.TUIArgv()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	svc.runPretrust(ctx, cmd, shell) // must return without panic or error
}

func TestPretrustArgvIsACopy(t *testing.T) {
	svc, marker := pretrustHarness(t, true, nil)
	work := t.TempDir()
	cmd, err := svc.agents.Parse([]string{"declared-agent"})
	if err != nil {
		t.Fatal(err)
	}
	got := cmd.PretrustArgv()
	if len(got) == 0 {
		t.Fatal("declared pretrust lost")
	}
	// Mutating the returned slice must not reach the declaration: a fresh
	// read still names the original script and runs it.
	got[0] = "mutated"
	if again := cmd.PretrustArgv(); again[0] == "mutated" {
		t.Fatal("PretrustArgv aliases the declaration")
	}
	shell, err := svc.manager.ProbeShell(session.CreateInput{Cwd: work, Cmd: cmd.TUIArgv()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	svc.runPretrust(ctx, cmd, shell)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("original declaration lost after caller mutation: %v", err)
	}
}
