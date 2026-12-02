package hybrid

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	acphistory "github.com/rainchan/webmux/internal/agent/acp/history"
	"github.com/rainchan/webmux/internal/agent/opencode"
	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/historyimport"
	"github.com/rainchan/webmux/internal/hybridhistory"
)

// declaredACPHarness runs a full ACP turn through a declared agent whose ACP
// command is the fake agent process. The agent has no native history reader,
// so it exercises the generic history source end to end.
func declaredACPHarness(t *testing.T) (*harness, string, string) {
	t.Helper()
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
	h := newHarnessWithAgents(t, 0, agentprofile.NewRegistry(declared))
	h.fast()
	in := h.input(opencode.Name, SideACP)
	in.Cmd = []string{exe}
	s := h.create(in)
	id := s.Info().ID
	st := h.follow(id)
	prompt(t, h, id, "hello")
	st.until("turn end", hasKind(EventTurnEnd))
	return h, id, hybridhistory.Root(h.state)
}

// waitHistoryLines polls the one log file until it parses completely and
// satisfies ok. The flush appends lines in one open file, so a reader can
// observe a partial prefix (or an incomplete final line) before the writer
// finishes.
func waitHistoryLines(t *testing.T, root string, ok func([]acpHistoryLine) bool) []acpHistoryLine {
	t.Helper()
	var lines []acpHistoryLine
	waitFor(t, "history records", func() bool {
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 1 {
			return false
		}
		data, err := os.ReadFile(filepath.Join(root, entries[0].Name()))
		if err != nil || len(data) == 0 || data[len(data)-1] != '\n' {
			return false
		}
		lines = nil
		for _, raw := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
			var line acpHistoryLine
			if json.Unmarshal([]byte(raw), &line) != nil {
				return false
			}
			lines = append(lines, line)
		}
		return ok(lines)
	})
	return lines
}

func TestRecordHistoryACPTurn(t *testing.T) {
	_, _, root := declaredACPHarness(t)
	lines := waitHistoryLines(t, root, func(lines []acpHistoryLine) bool {
		var user, agent, tool bool
		for _, line := range lines[1:] {
			switch line.Kind {
			case acpHistoryMessage:
				if line.Role == RoleUser && strings.TrimSpace(line.Text) == "hello" {
					user = true
				}
				if line.Role == RoleAgent && strings.TrimSpace(line.Text) != "" {
					agent = true
				}
			case acpHistoryTool:
				tool = line.CallID != ""
			}
		}
		return user && agent && tool
	})
	if header := lines[0]; header.Kind != acpHistorySession || header.Agent != "acme" || header.NativeID == "" {
		t.Fatalf("header = %+v", header)
	}
	for _, line := range lines[1:] {
		if line.Role == RoleThought {
			t.Fatalf("thought recorded: %+v", line)
		}
	}
}

func TestRecordHistoryFallbackHandoff(t *testing.T) {
	h, id, root := declaredACPHarness(t)
	waitHistoryLines(t, root, func(lines []acpHistoryLine) bool {
		for _, line := range lines[1:] {
			if line.Role == RoleAgent && strings.TrimSpace(line.Text) != "" {
				return true
			}
		}
		return false
	})
	rec := h.record(id)
	service := historyimport.New(historyimport.Options{
		FallbackRead:     acphistory.Read,
		FallbackDiscover: acphistory.Discover,
		FallbackRoot:     root,
		Resolve: func(context.Context, string) (historyimport.Identity, error) {
			return historyimport.Identity{Agent: rec.Agent, NativeID: rec.AgentSessionID}, nil
		},
	})
	scope, err := service.FreezeRuntime(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := service.ScopeDocument(context.Background(), scope.ID)
	if err != nil {
		t.Fatal(err)
	}
	var user, agent bool
	for _, record := range doc.Records {
		if record.Role == RoleUser && strings.TrimSpace(record.Text) == "hello" {
			user = true
		}
		if record.Role == RoleAgent && strings.TrimSpace(record.Text) != "" {
			agent = true
		}
	}
	if !user || !agent {
		t.Fatalf("handoff document user=%v agent=%v records=%+v", user, agent, doc.Records)
	}
}
