package forward

import (
	"context"
	"fmt"
)

// PreviewRunner announces the registered URL and returns after child cleanup.
type PreviewRunner func(context.Context, string, func(string)) error

type previewRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (s *Service) StartPreview(port int) (Forward, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entries[port]
	if s.closed || e == nil || e.ctx.Err() != nil {
		return Forward{}, ErrNotFound
	}
	if e.forward.Mode != ModeCloudflare {
		return Forward{}, fmt.Errorf("%w: port uses WebMux forwarding", ErrInvalid)
	}
	if e.preview == nil {
		s.startPreviewLocked(e)
		s.notifyLocked()
	}
	return e.forward, nil
}

func (s *Service) startPreviewLocked(e *entry) {
	ctx, cancel := context.WithCancel(e.ctx)
	run := &previewRun{cancel: cancel, done: make(chan struct{})}
	e.preview = run
	e.forward.PreviewState = "starting"
	e.forward.PreviewError = ""
	go s.previewWorker(ctx, e.forward.Port, e, run)
}

func (s *Service) previewWorker(ctx context.Context, port int, e *entry, run *previewRun) {
	conn, err := dialLoopback(ctx, port)
	if err == nil {
		origin := "http://" + conn.RemoteAddr().String()
		_ = conn.Close()
		err = s.runPreview(ctx, origin, func(url string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if ctx.Err() == nil {
				e.forward.PreviewURL = url
				e.forward.PreviewState = "running"
				s.notifyLocked()
			}
		})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e.forward.PreviewURL = ""
	e.forward.PreviewState = "stopped"
	if ctx.Err() == nil {
		e.forward.PreviewState = "failed"
		e.forward.PreviewError = "preview process exited"
		if err != nil {
			e.forward.PreviewError = err.Error()
		}
	}
	run.cancel()
	e.preview = nil
	close(run.done)
	s.notifyLocked()
}

func (s *Service) StopPreview(port int) error {
	s.mu.Lock()
	e := s.entries[port]
	if e == nil {
		s.mu.Unlock()
		return ErrNotFound
	}
	if e.forward.Mode != ModeCloudflare {
		s.mu.Unlock()
		return fmt.Errorf("%w: port uses WebMux forwarding", ErrInvalid)
	}
	run := e.preview
	if run != nil {
		run.cancel()
	} else {
		e.forward.PreviewState = "stopped"
		e.forward.PreviewError = ""
		s.notifyLocked()
	}
	s.mu.Unlock()
	if run != nil {
		<-run.done
	}
	return nil
}
