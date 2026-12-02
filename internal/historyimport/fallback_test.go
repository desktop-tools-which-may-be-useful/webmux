package historyimport

import (
	"context"
	"testing"

	"github.com/rainchan/webmux/internal/historysource"
)

// TestFallbackServesAgentsWithoutNativeReader proves a session whose agent has
// no per-agent reader still freezes and reads through the generic fallback.
func TestFallbackServesAgentsWithoutNativeReader(t *testing.T) {
	read := func(ctx context.Context, req historysource.Request) (historysource.Document, error) {
		return historysource.Document{
			Source:        req.Source,
			FormatVersion: "1",
			ParserVersion: "test",
			Cursor:        "0",
			Fingerprint:   "g:f",
			Records: []historysource.Record{{
				ID: "0", NativeID: "0", Kind: "message", Role: "user", Text: "hi",
			}},
		}, nil
	}
	discover := func(ctx context.Context, root string) ([]historysource.Source, error) {
		return []historysource.Source{{Agent: "ext-agent", NativeID: "s1", Path: root + "/s1.jsonl"}}, nil
	}
	s := New(Options{
		FallbackRead:     read,
		FallbackDiscover: discover,
		FallbackRoot:     t.TempDir(),
		Resolve: func(ctx context.Context, id string) (Identity, error) {
			return Identity{Agent: "ext-agent", NativeID: "s1"}, nil
		},
	})
	scope, err := s.FreezeRuntime(context.Background(), "session-1")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.ScopeDocument(context.Background(), scope.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Records) != 1 || doc.Records[0].Text != "hi" {
		t.Fatalf("records = %+v", doc.Records)
	}
	if doc.Source.Agent != "ext-agent" || doc.Source.NativeID != "s1" {
		t.Fatalf("source = %+v", doc.Source)
	}
}

func TestNoFallbackReturnsFormat(t *testing.T) {
	s := New(Options{})
	_, err := s.Discover(context.Background(), "unknown", "")
	if err != historysource.ErrFormat {
		t.Fatalf("err = %v, want ErrFormat", err)
	}
}

func TestFallbackDiscoverKeepsOnlyTheRequestedAgent(t *testing.T) {
	discover := func(ctx context.Context, root string) ([]historysource.Source, error) {
		return []historysource.Source{
			{Agent: "agent-a", NativeID: "s1", Path: root + "/s1.jsonl"},
			{Agent: "agent-b", NativeID: "s2", Path: root + "/s2.jsonl"},
		}, nil
	}
	s := New(Options{FallbackDiscover: discover, FallbackRoot: t.TempDir()})
	found, err := s.Discover(context.Background(), "agent-a", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Agent != "agent-a" || found[0].NativeID != "s1" {
		t.Fatalf("sources = %+v", found)
	}
}
