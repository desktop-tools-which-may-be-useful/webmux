package hybrid

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/agentprofile"
)

func historyTestActor(root string) *actor {
	return &actor{
		svc:            &Service{historyRoot: root},
		agentSessionID: "acp-s1",
		cwd:            "/work",
		cmd:            agentprofile.Command{Profile: &agentprofile.Profile{Name: "demo-agent"}},
	}
}

func readHistoryLines(t *testing.T, path string) []acpHistoryLine {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []acpHistoryLine
	for _, raw := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		var l acpHistoryLine
		if err := json.Unmarshal([]byte(raw), &l); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, l)
	}
	return lines
}

func TestRecordHistoryWritesMergedTurn(t *testing.T) {
	a := historyTestActor(t.TempDir())
	title, status, done := "bash", "pending", "completed"
	a.recordHistoryEvents([]Event{
		{Kind: EventMessage, Message: &MessageChunk{MessageID: "u1", Role: RoleUser, Text: "he",
			Attachments: []Attachment{{Path: "/tmp/up.png", Name: "up.png", MimeType: "image/png", Size: 12}}}},
		{Kind: EventMessage, Message: &MessageChunk{MessageID: "u1", Role: RoleUser, Text: "llo"}},
		{Kind: EventMessage, Message: &MessageChunk{MessageID: "a1", Role: RoleAgent, Text: "ok"}},
		{Kind: EventMessage, Message: &MessageChunk{MessageID: "a1", Role: RoleAgent, Text: "!"}},
		{Kind: EventTool, Tool: &Tool{ToolCallID: "c1", Title: &title, Status: &status, Content: []Content{{Type: "content", Text: "out"}}}},
		{Kind: EventTool, Tool: &Tool{ToolCallID: "c1", Status: &done}},
		{Kind: EventPlan, Plan: &Plan{Entries: []PlanEntry{{Content: "first", Status: "pending"}}}},
		{Kind: EventPlan, Plan: &Plan{Entries: []PlanEntry{{Content: "step", Status: "completed"}}}},
		{Kind: EventTurnEnd, TurnEnd: &TurnEnd{TurnID: "t1"}},
	})

	lines := readHistoryLines(t, a.svc.historyLogPath("acp-s1"))
	if len(lines) != 5 {
		t.Fatalf("lines = %d, want 5: %+v", len(lines), lines)
	}
	header := lines[0]
	if header.Kind != acpHistorySession || header.Agent != "demo-agent" || header.NativeID != "acp-s1" || header.Cwd != "/work" {
		t.Fatalf("header = %+v", header)
	}
	if user := lines[1]; user.Kind != acpHistoryMessage || user.Role != RoleUser || user.Text != "hello" || len(user.Attachments) != 1 || user.Attachments[0].Name != "up.png" {
		t.Fatalf("user = %+v", user)
	}
	if agent := lines[2]; agent.Kind != acpHistoryMessage || agent.Role != RoleAgent || agent.Text != "ok!" {
		t.Fatalf("agent = %+v", agent)
	}
	if tool := lines[3]; tool.Kind != acpHistoryTool || tool.CallID != "c1" || tool.ToolName != "bash" || tool.Status != "completed" || tool.Text != "out" {
		t.Fatalf("tool = %+v", tool)
	}
	if plan := lines[4]; plan.Kind != acpHistoryPlan || plan.Text != "- [completed] step" {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestRecordHistoryKeepsChatOrder(t *testing.T) {
	a := historyTestActor(t.TempDir())
	title := "bash"
	a.recordHistoryEvents([]Event{
		{Kind: EventMessage, Message: &MessageChunk{MessageID: "u1", Role: RoleUser, Text: "do it"}},
		{Kind: EventTool, Tool: &Tool{ToolCallID: "c1", Title: &title}},
		{Kind: EventMessage, Message: &MessageChunk{MessageID: "a1", Role: RoleAgent, Text: "done"}},
		{Kind: EventTurnEnd, TurnEnd: &TurnEnd{TurnID: "t1"}},
	})
	lines := readHistoryLines(t, a.svc.historyLogPath("acp-s1"))
	var kinds []string
	for _, line := range lines[1:] {
		kinds = append(kinds, line.Kind)
	}
	if strings.Join(kinds, ",") != "message,tool,message" {
		t.Fatalf("order = %v", kinds)
	}
}

func TestRecordHistorySkipsReplayThoughtAndEmpty(t *testing.T) {
	a := historyTestActor(t.TempDir())
	a.recordHistoryEvents([]Event{
		{Kind: EventMessage, Message: &MessageChunk{MessageID: "t1", Role: RoleThought, Text: "thinking"}},
		{Kind: EventUsage, Usage: &Usage{Used: 1}},
		{Kind: EventTurnEnd, TurnEnd: &TurnEnd{TurnID: "t1"}},
	})
	if _, err := os.Stat(a.svc.historyLogPath("acp-s1")); !os.IsNotExist(err) {
		t.Fatal("non-exportable events created a history log")
	}

	a.control.replay = true
	a.recordHistoryEvents([]Event{{Kind: EventMessage, Message: &MessageChunk{MessageID: "u1", Role: RoleUser, Text: "x"}},
		{Kind: EventTurnEnd, TurnEnd: &TurnEnd{TurnID: "t1"}}})
	if _, err := os.Stat(a.svc.historyLogPath("acp-s1")); !os.IsNotExist(err) {
		t.Fatal("replayed update was recorded")
	}
}

func TestRecordHistorySecondTurnAppendsWithoutHeader(t *testing.T) {
	a := historyTestActor(t.TempDir())
	a.recordHistoryEvents([]Event{
		{Kind: EventMessage, Message: &MessageChunk{MessageID: "u1", Role: RoleUser, Text: "one"}},
		{Kind: EventTurnEnd, TurnEnd: &TurnEnd{TurnID: "t1"}},
	})
	a.recordHistoryEvents([]Event{
		{Kind: EventMessage, Message: &MessageChunk{MessageID: "u2", Role: RoleUser, Text: "two"}},
		{Kind: EventTurnEnd, TurnEnd: &TurnEnd{TurnID: "t2"}},
	})
	lines := readHistoryLines(t, a.svc.historyLogPath("acp-s1"))
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want 3: %+v", len(lines), lines)
	}
	if lines[1].Text != "one" || lines[2].Text != "two" {
		t.Fatalf("records = %+v", lines)
	}
}
