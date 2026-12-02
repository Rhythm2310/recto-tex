package watcher

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/Rhythm2310/recto-tex/internal/ui"
)

// SessionConfig configures a cancelable build-on-save watch loop.
type SessionConfig struct {
	Events      <-chan []string
	BuildFunc   func(ctx context.Context, changed []string) error
	OnBuildDone func(changed []string, err error)
	ClearScreen bool
	Out         io.Writer
	Theme       *ui.Theme
}

type buildOutcome struct {
	changed []string
	err     error
}

// RunSession runs an initial build and then listens on cfg.Events, immediately
// canceling any in-flight build and waiting for its reap before launching a
// fresh build on save.
func RunSession(ctx context.Context, cfg SessionConfig) error {
	if cfg.BuildFunc == nil {
		return fmt.Errorf("watcher: BuildFunc is required")
	}
	out := cfg.Out
	if out == nil {
		out = os.Stdout
	}

	var (
		inFlight       bool
		buildCancel    context.CancelFunc
		doneCh         = make(chan buildOutcome, 1)
		pendingChanged []string
		launch         = true
	)

	stopInFlight := func() {
		if !inFlight {
			return
		}
		if buildCancel != nil {
			buildCancel()
		}
		<-doneCh
		inFlight = false
		buildCancel = nil
	}

	defer func() {
		if buildCancel != nil {
			buildCancel()
		}
	}()

	for {
		if launch {
			launch = false
			if cfg.ClearScreen && cfg.Theme != nil && cfg.Theme.Interactive() {
				_, _ = fmt.Fprint(out, "\x1b[2J\x1b[H")
			}
			// #nosec G118 -- buildCancel is always invoked by stopInFlight, doneCh handler, defer, and the worker goroutine.
			bctx, cancel := context.WithCancel(ctx)
			buildCancel = cancel
			inFlight = true
			go func(buildCtx context.Context, c []string, cancelFn context.CancelFunc) {
				defer cancelFn()
				err := cfg.BuildFunc(buildCtx, c)
				doneCh <- buildOutcome{changed: c, err: err}
			}(bctx, pendingChanged, cancel)
		}

		select {
		case <-ctx.Done():
			stopInFlight()
			return ctx.Err()

		case res := <-doneCh:
			inFlight = false
			if buildCancel != nil {
				buildCancel()
				buildCancel = nil
			}
			if cfg.OnBuildDone != nil {
				cfg.OnBuildDone(res.changed, res.err)
			}

		case changed, ok := <-cfg.Events:
			if !ok {
				stopInFlight()
				return nil
			}
			// Drain any buffered bursts already waiting in channel so we build latest state.
			for drained := true; drained; {
				select {
				case more, open := <-cfg.Events:
					if !open {
						stopInFlight()
						return nil
					}
					changed = append(changed, more...)
				default:
					drained = false
				}
			}
			stopInFlight()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			pendingChanged = changed
			launch = true
		}
	}
}
