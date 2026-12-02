// Package hybridhistory persists WebMux's own normalized ACP session events.
// One append-only JSONL per agent session lets the handoff feature use any ACP
// agent as a history source without a per-agent native store reader. The
// generic reader in internal/agent/acp/history reads these files with the same
// bounded ReadJSONL machinery as native readers.
package hybridhistory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/rainchan/webmux/internal/pathutil"
)

const dirName = "hybrid-history"

// Root returns the directory that holds one log per agent session.
func Root(stateDir string) string {
	dir, err := pathutil.Expand(stateDir)
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, dirName)
}

// Path names a session log by a digest of the agent session ID. The ID comes
// from the agent, so it is never used as a path component.
func Path(root, sessionID string) string {
	if root == "" || sessionID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(sessionID))
	return filepath.Join(root, hex.EncodeToString(sum[:])+".jsonl")
}

// Append writes records as one batch. A failed write is reported to the
// caller, which treats it as best effort.
func Append(path string, lines []any) error {
	if path == "" || len(lines) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	for _, line := range lines {
		encoded, err := json.Marshal(line)
		if err != nil {
			return err
		}
		if _, err := f.Write(encoded); err != nil {
			return err
		}
		if _, err := f.Write([]byte{'\n'}); err != nil {
			return err
		}
	}
	return nil
}
