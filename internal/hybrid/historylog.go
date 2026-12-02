package hybrid

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/hybridhistory"
)

// ACP history log: one append-only, normalized JSONL per agent session. It is
// written from the same translated ACP events that feed the chat view, so it
// is agent-agnostic; the generic handoff reader (internal/agent/acp/history)
// reads it with the same bounded, file-speed machinery as native readers.

const (
	acpHistorySession = "session"
	acpHistoryMessage = "message"
	acpHistoryTool    = "tool"
	acpHistoryPlan    = "plan"
)

// acpHistoryAttachment mirrors historysource.Attachment for JSON persistence.
type acpHistoryAttachment struct {
	Reference string `json:"reference"`
	MimeType  string `json:"mimeType"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
}

// acpHistoryLine is one normalized ACP record appended to the session history log.
type acpHistoryLine struct {
	Kind        string                 `json:"kind"`
	Agent       string                 `json:"agent,omitempty"`
	NativeID    string                 `json:"nativeId,omitempty"`
	Cwd         string                 `json:"cwd,omitempty"`
	At          int64                  `json:"at"`
	MessageID   string                 `json:"messageId,omitempty"`
	Role        string                 `json:"role,omitempty"`
	Text        string                 `json:"text,omitempty"`
	CallID      string                 `json:"callId,omitempty"`
	ToolName    string                 `json:"toolName,omitempty"`
	ParentID    string                 `json:"parentId,omitempty"`
	Status      string                 `json:"status,omitempty"`
	Attachments []acpHistoryAttachment `json:"attachments,omitempty"`
}

// historyBuffer accumulates the current turn's exportable records so a
// streamed turn becomes one small append per flush rather than one append per
// ACP chunk. Indices are 1-based; 0 means "none".
type historyBuffer struct {
	records []acpHistoryLine
	msg     int
	plan    int
	tools   map[string]int
}

func (b *historyBuffer) reset() {
	b.records = nil
	b.msg = 0
	b.plan = 0
	b.tools = nil
}

// historyLogPath names a session log by a digest of the agent session ID. The
// ID comes from the agent, so it is never used as a path component.
func (s *Service) historyLogPath(nativeID string) string {
	if s == nil {
		return ""
	}
	return hybridhistory.Path(s.historyRoot, nativeID)
}

// recordHistoryEvents buffers the exportable records carried by the chat
// events. It runs on the actor goroutine, after the events reached the chat
// view, so user prompts and their attachments are included. Replayed
// session/load updates would duplicate earlier lines, so they are skipped.
func (a *actor) recordHistoryEvents(events []Event) {
	if a == nil || a.svc == nil || a.control.replay || a.agentSessionID == "" || a.svc.historyRoot == "" {
		return
	}
	now := time.Now().UnixMilli()
	for _, e := range events {
		switch e.Kind {
		case EventMessage:
			if e.Message != nil {
				a.appendHistoryMessage(e.Message, now)
			}
		case EventTool:
			if e.Tool != nil {
				a.mergeHistoryTool(e.Tool, now)
			}
		case EventPlan:
			if e.Plan != nil {
				a.setHistoryPlan(e.Plan, now)
			}
		case EventTurnEnd:
			a.flushHistory()
		}
	}
}

// appendHistoryMessage merges consecutive chunks of one streamed message. A
// non-message record, or a different message ID/role, starts a new record, so
// the log keeps the chat order.
func (a *actor) appendHistoryMessage(m *MessageChunk, now int64) {
	if m.Role != RoleUser && m.Role != RoleAgent {
		return
	}
	if m.Text == "" && len(m.Attachments) == 0 {
		return
	}
	b := &a.hist
	if b.msg > 0 && b.msg == len(b.records) {
		rec := &b.records[b.msg-1]
		if rec.Kind == acpHistoryMessage && rec.Role == m.Role && rec.MessageID == m.MessageID {
			rec.Text += m.Text
			rec.Attachments = mergeHistoryAttachments(rec.Attachments, m.Attachments)
			return
		}
	}
	b.records = append(b.records, acpHistoryLine{
		Kind: acpHistoryMessage, MessageID: m.MessageID, Role: m.Role, Text: m.Text,
		Attachments: mergeHistoryAttachments(nil, m.Attachments), At: now,
	})
	b.msg = len(b.records)
}

// mergeHistoryTool folds a ToolCallUpdate into the record created by the
// matching ToolCall, so one logical tool call stays one record.
func (a *actor) mergeHistoryTool(t *Tool, now int64) {
	if t.ToolCallID == "" {
		return
	}
	b := &a.hist
	if index, ok := b.tools[t.ToolCallID]; ok {
		rec := &b.records[index]
		if t.Title != nil {
			rec.ToolName = *t.Title
		}
		if t.Status != nil {
			rec.Status = *t.Status
		}
		if text := toolHistoryText(t.Content); text != "" {
			rec.Text = text
		}
		return
	}
	if b.tools == nil {
		b.tools = make(map[string]int)
	}
	b.records = append(b.records, acpHistoryLine{
		Kind: acpHistoryTool, CallID: t.ToolCallID, ToolName: stringValue(t.Title),
		Status: stringValue(t.Status), Text: toolHistoryText(t.Content), At: now,
	})
	b.tools[t.ToolCallID] = len(b.records) - 1
	b.msg = 0
}

// setHistoryPlan keeps only the latest plan of the turn: plans are replaceable
// state, not a growing transcript.
func (a *actor) setHistoryPlan(p *Plan, now int64) {
	text := planHistoryText(p)
	b := &a.hist
	if b.plan > 0 {
		b.records[b.plan-1].Text = text
		b.records[b.plan-1].At = now
		return
	}
	b.records = append(b.records, acpHistoryLine{Kind: acpHistoryPlan, Text: text, At: now})
	b.plan = len(b.records)
	b.msg = 0
}

// flushHistory appends the buffered records as one batch. It is best effort:
// a failed write drops the batch rather than blocking the actor.
func (a *actor) flushHistory() {
	if a == nil || a.svc == nil {
		return
	}
	b := &a.hist
	if len(b.records) == 0 {
		return
	}
	path := a.svc.historyLogPath(a.agentSessionID)
	if path == "" {
		b.reset()
		return
	}
	lines := b.records
	if _, err := os.Stat(path); os.IsNotExist(err) {
		lines = append([]acpHistoryLine{a.historyHeaderLine()}, lines...)
	}
	records := make([]any, 0, len(lines))
	for _, line := range lines {
		records = append(records, line)
	}
	_ = hybridhistory.Append(path, records)
	b.reset()
}

func (a *actor) historyHeaderLine() acpHistoryLine {
	agent := ""
	if a.cmd.Profile != nil {
		agent = a.cmd.Profile.Name
	}
	return acpHistoryLine{
		Kind: acpHistorySession, Agent: agent, NativeID: a.agentSessionID,
		Cwd: a.cwd, At: time.Now().UnixMilli(),
	}
}

func mergeHistoryAttachments(dst []acpHistoryAttachment, src []Attachment) []acpHistoryAttachment {
	for _, att := range src {
		dst = append(dst, acpHistoryAttachment{
			Reference: att.Path, MimeType: att.MimeType, Name: att.Name, Size: att.Size,
		})
	}
	return dst
}

func planHistoryText(p *Plan) string {
	if p == nil {
		return ""
	}
	var b strings.Builder
	for _, entry := range p.Entries {
		fmt.Fprintf(&b, "- [%s] %s\n", entry.Status, entry.Content)
	}
	return strings.TrimRight(b.String(), "\n")
}

func stringValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func toolHistoryText(contents []Content) string {
	var b strings.Builder
	for _, c := range contents {
		switch c.Type {
		case "diff":
			fmt.Fprintf(&b, "%s\n", c.Path)
			if c.OldText != nil {
				fmt.Fprintf(&b, "-%s\n", *c.OldText)
			}
			if c.NewText != "" {
				fmt.Fprintf(&b, "+%s\n", c.NewText)
			}
		case "terminal":
			fmt.Fprintf(&b, "[terminal] %s\n", c.Text)
		default:
			b.WriteString(c.Text)
			if c.Text != "" && !strings.HasSuffix(c.Text, "\n") {
				b.WriteString("\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
