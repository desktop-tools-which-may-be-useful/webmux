package forward

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPreviewLifecycle(t *testing.T) {
	var calls atomic.Int32
	registered := make(chan struct{})
	exit := make(chan struct{})
	s := New(Config{RunPreview: func(ctx context.Context, _ string, ready func(string)) error {
		calls.Add(1)
		select {
		case <-registered:
			ready("https://fixture.trycloudflare.com")
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case <-exit:
			return errors.New("process exited")
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	defer s.Close()
	add := func() int {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		port := listener.Addr().(*net.TCPAddr).Port
		if _, err = s.Add(t.Context(), Input{Port: port}); err != nil {
			t.Fatal(err)
		}
		return port
	}
	wait := func(port int, state string) Forward {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			f, _, _ := s.Lookup(port)
			if f.PreviewState == state {
				return f
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("port %d did not reach %q", port, state)
		return Forward{}
	}
	a, b := add(), add()
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, err := s.StartPreview(a); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if err := s.StopPreview(a); err != nil {
		t.Fatal(err)
	}
	first := calls.Load()
	for _, p := range []int{a, b} {
		if _, err := s.StartPreview(p); err != nil {
			t.Fatal(err)
		}
	}
	close(registered)
	wait(a, "running")
	wait(b, "running")
	if calls.Load() != first+2 || first > 1 {
		t.Fatal("duplicate child")
	}
	if err := s.Remove(a); err != nil {
		t.Fatal(err)
	}
	wait(b, "running")
	close(exit)
	if f := wait(b, "failed"); f.PreviewURL != "" || f.PreviewError == "" {
		t.Fatal(f)
	}
	if _, err := s.StartPreview(b); err != nil {
		t.Fatal(err)
	}
	wait(b, "failed")
}

func TestPreviewUnreachable(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	s := New(Config{RunPreview: func(context.Context, string, func(string)) error {
		t.Error("launched a tunnel for an unreachable port")
		return nil
	}})
	defer s.Close()
	if _, err := s.Add(t.Context(), Input{Port: port}); err != nil {
		t.Fatal(err)
	}
	sub := s.Subscribe()
	defer s.Unsubscribe(sub)
	if _, err := s.StartPreview(port); err != nil {
		t.Fatal(err)
	}
	timeout := time.After(3 * time.Second)
	for {
		select {
		case <-sub.C:
			f, _, _ := s.Lookup(port)
			if f.PreviewState == "failed" && f.PreviewURL == "" && f.PreviewError != "" {
				return
			}
		case <-timeout:
			t.Fatal("unreachable port did not fail")
		}
	}
}
