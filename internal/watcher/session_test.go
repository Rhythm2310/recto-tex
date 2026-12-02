package watcher_test

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/watcher"
)

func TestRunSessionCancelsInFlightBuildOnFreshSave(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	events := make(chan []string, 4)
	build1Started := make(chan struct{})
	build1Canceled := make(chan struct{})
	build2Done := make(chan struct{})
	var callNum atomic.Int32

	var out bytes.Buffer
	sessionDone := make(chan error, 1)
	go func() {
		sessionDone <- watcher.RunSession(ctx, watcher.SessionConfig{
			Events: events,
			Out:    &out,
			BuildFunc: func(bctx context.Context, changed []string) error {
				n := callNum.Add(1)
				if n == 1 {
					close(build1Started)
					<-bctx.Done()
					close(build1Canceled)
					return bctx.Err()
				}
				if n == 2 {
					close(build2Done)
				}
				return nil
			},
		})
	}()

	// Wait until initial build #1 is actively running.
	select {
	case <-build1Started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial build to start")
	}

	// Send a fresh save event -> must immediately cancel build #1 and wait for reap before running build #2.
	events <- []string{"main.tex"}

	select {
	case <-build1Canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("expected build #1 context to be canceled on fresh save")
	}

	select {
	case <-build2Done:
	case <-time.After(2 * time.Second):
		t.Fatal("expected build #2 to complete after build #1 canceled")
	}

	cancel()
	select {
	case err := <-sessionDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled on shutdown, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunSession did not exit on context cancel")
	}
}
