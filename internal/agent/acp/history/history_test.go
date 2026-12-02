package history

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rainchan/webmux/internal/historysource"
)

func TestReadAndDiscover(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "s1.jsonl")
	lines := `{"kind":"session","agent":"acp-agent","nativeId":"s1","cwd":"/tmp","at":1}` + "\n" +
		`{"kind":"message","role":"user","text":"hi","at":2}` + "\n" +
		`{"kind":"message","role":"agent","text":"ok","at":3}` + "\n" +
		`{"kind":"tool","callId":"c1","toolName":"bash","status":"completed","text":"out","at":4}` + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}

	sources, err := Discover(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].Agent != "acp-agent" || sources[0].NativeID != "s1" || sources[0].Path != path {
		t.Fatalf("sources = %+v", sources)
	}

	doc, err := Read(context.Background(), historysource.Request{Source: sources[0]})
	if err != nil {
		t.Fatal(err)
	}
	if doc.FormatVersion != FormatVersion || doc.ParserVersion != ParserVersion {
		t.Fatalf("versions = %q %q", doc.FormatVersion, doc.ParserVersion)
	}
	if len(doc.Records) != 3 {
		t.Fatalf("records = %+v", doc.Records)
	}
	if doc.Records[0].Kind != "message" || doc.Records[0].Role != "user" || doc.Records[0].Text != "hi" {
		t.Fatalf("record 0 = %+v", doc.Records[0])
	}
	if doc.Records[2].Kind != "tool" || doc.Records[2].CallID != "c1" || doc.Records[2].ToolName != "bash" || doc.Records[2].Status != "completed" {
		t.Fatalf("record 2 = %+v", doc.Records[2])
	}
	for _, r := range doc.Records {
		if !r.Exportable() {
			t.Fatalf("record not exportable: %+v", r)
		}
	}
	if doc.Cursor == "" || doc.Fingerprint == "" || doc.Generation == "" {
		t.Fatalf("identity = cursor %q fingerprint %q generation %q", doc.Cursor, doc.Fingerprint, doc.Generation)
	}
}

func TestReadFrozenCursor(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "s1.jsonl")
	lines := `{"kind":"session","agent":"a","nativeId":"s1","at":1}` + "\n" +
		`{"kind":"message","role":"user","text":"hi","at":2}` + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	source := historysource.Source{Agent: "a", NativeID: "s1", Path: path}
	first, err := Read(context.Background(), historysource.Request{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := Read(context.Background(), historysource.Request{Source: source, Cursor: first.Cursor})
	if err != nil {
		t.Fatal(err)
	}
	if frozen.Fingerprint != first.Fingerprint {
		t.Fatalf("fingerprint changed: %q -> %q", first.Fingerprint, frozen.Fingerprint)
	}
	if len(frozen.Records) != len(first.Records) {
		t.Fatalf("records = %d, want %d", len(frozen.Records), len(first.Records))
	}
}

func TestReadUnavailable(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.jsonl")
	_, err := Read(context.Background(), historysource.Request{Source: historysource.Source{Agent: "a", NativeID: "s1", Path: missing}})
	if err != historysource.ErrUnavailable {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}
