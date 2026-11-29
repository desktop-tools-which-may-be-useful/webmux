package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/tunnel"
)

func TestQuickPreviewStartupFailures(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "cloudflared")
	ready := func(string) { t.Fatal("announced URL before registration") }
	run := quickPreviewRunner(tunnel.Locator{Explicit: bin}, 100*time.Millisecond)
	if err := run(t.Context(), "http://127.0.0.1:1", ready); err == nil {
		t.Fatal("missing executable accepted")
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho '| https://fixture.trycloudflare.com |' >&2\nexec sleep 60\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), "http://127.0.0.1:1", ready); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("registration timeout: %v", err)
	}
}
