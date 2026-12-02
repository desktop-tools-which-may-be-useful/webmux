// Package history reads WebMux's own normalized ACP session history, so the
// handoff feature works for any ACP agent without a per-agent native store
// reader. It is the generic fallback behind historyimport.
package history

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rainchan/webmux/internal/historysource"
)

const (
	FormatVersion = "acp-history-1"
	ParserVersion = "acp-history-1"
)

// line mirrors the normalized record written by internal/hybrid/historylog.
type line struct {
	Kind        string `json:"kind"`
	Agent       string `json:"agent,omitempty"`
	NativeID    string `json:"nativeId,omitempty"`
	Cwd         string `json:"cwd,omitempty"`
	At          int64  `json:"at"`
	MessageID   string `json:"messageId,omitempty"`
	Role        string `json:"role,omitempty"`
	Text        string `json:"text,omitempty"`
	CallID      string `json:"callId,omitempty"`
	ToolName    string `json:"toolName,omitempty"`
	ParentID    string `json:"parentId,omitempty"`
	Status      string `json:"status,omitempty"`
	Attachments []struct {
		Reference string `json:"reference"`
		MimeType  string `json:"mimeType"`
		Name      string `json:"name"`
		Size      int64  `json:"size"`
	} `json:"attachments,omitempty"`
}

// Read reads one session's ACP history log with the same bounded, verified
// JSONL capture as native readers, so performance matches direct file reads.
func Read(ctx context.Context, req historysource.Request) (historysource.Document, error) {
	out := historysource.Document{Source: req.Source, FormatVersion: FormatVersion, ParserVersion: ParserVersion}
	seq := 0
	doc, err := historysource.ReadJSONL(ctx, req, func(raw []byte, start, end int64) error {
		var l line
		if err := json.Unmarshal(raw, &l); err != nil {
			return historysource.ErrFormat
		}
		if l.Kind == "session" {
			if l.Agent != req.Source.Agent || l.NativeID != req.Source.NativeID {
				return historysource.ErrIdentity
			}
			return nil
		}
		record := historysource.Record{
			ID:         fmt.Sprintf("acp/%s/%d", req.Source.NativeID, seq),
			NativeID:   fmt.Sprintf("%d", seq),
			Kind:       recordKind(l.Kind),
			Role:       l.Role,
			Text:       l.Text,
			CallID:     l.CallID,
			ToolName:   l.ToolName,
			ParentID:   l.ParentID,
			Status:     l.Status,
			Offset:     start,
			End:        end,
			ByteLength: end - start,
		}
		for _, a := range l.Attachments {
			record.Attachments = append(record.Attachments, historysource.Attachment{
				Reference: a.Reference, MimeType: a.MimeType, Name: a.Name, Size: a.Size,
			})
		}
		out.Records = append(out.Records, record)
		seq++
		return nil
	})
	if err != nil {
		return historysource.Document{}, err
	}
	out.Cursor = doc.Cursor
	out.Fingerprint = doc.Fingerprint
	out.Generation = doc.Generation
	out.Pending = doc.Pending
	return out, nil
}

func recordKind(kind string) string {
	switch kind {
	case "message", "tool", "plan":
		return kind
	}
	return "message"
}

// Discover lists every ACP history log under root and returns one source per
// session header line.
func Discover(ctx context.Context, root string) ([]historysource.Source, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, historysource.ErrUnavailable
	}
	var out []historysource.Source
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		path := filepath.Join(root, name)
		source, ok := sessionSource(path)
		if !ok {
			continue
		}
		out = append(out, source)
	}
	return out, nil
}

// sessionSource reads the first line of a log and returns its session identity.
func sessionSource(path string) (historysource.Source, bool) {
	f, err := os.Open(path)
	if err != nil {
		return historysource.Source{}, false
	}
	defer func() { _ = f.Close() }()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), historysource.MaxRecordBytes)
	if !scanner.Scan() {
		return historysource.Source{}, false
	}
	var l line
	if err := json.Unmarshal(scanner.Bytes(), &l); err != nil || l.Kind != "session" {
		return historysource.Source{}, false
	}
	if l.Agent == "" || l.NativeID == "" {
		return historysource.Source{}, false
	}
	return historysource.Source{Agent: l.Agent, NativeID: l.NativeID, Path: path}, true
}

// Root is unused for the generic reader: historyimport sets the fallback root
// to the WebMux state directory's hybrid-history folder directly.
func Root(home string, getenv func(string) string) string { return "" }
