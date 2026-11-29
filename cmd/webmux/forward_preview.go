package main

import (
	"context"
	"errors"
	"time"

	"github.com/rainchan/webmux/internal/forward"
	"github.com/rainchan/webmux/internal/tunnel"
)

func quickPreviewRunner(locator tunnel.Locator, timeout time.Duration) forward.PreviewRunner {
	return func(ctx context.Context, origin string, ready func(string)) error {
		binary, err := locator.Find(ctx)
		if err != nil {
			return err
		}
		proc, err := tunnel.Start(ctx, tunnel.Options{Binary: binary, Local: origin})
		if err != nil {
			return err
		}
		defer proc.Close()
		select {
		case url := <-proc.Ready():
			ready(url)
		case <-proc.Done():
			return proc.Err()
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(timeout):
			return errors.New("preview registration timed out")
		}
		select {
		case <-proc.Done():
			return proc.Err()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
