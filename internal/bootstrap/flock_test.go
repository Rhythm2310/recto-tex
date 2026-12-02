package bootstrap_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rhythm2310/recto-tex/internal/bootstrap"
)

func TestAcquireLockSerializesAndHonorsCancel(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "bootstrap.lock")

	lock1, err := bootstrap.AcquireLock(context.Background(), lockPath, nil)
	if err != nil {
		t.Fatalf("AcquireLock(lock1) error: %v", err)
	}

	// Second caller with short timeout should hit onWait and fail with DeadlineExceeded.
	var waited atomic.Bool
	shortCtx, cancelShort := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancelShort()
	_, err = bootstrap.AcquireLock(shortCtx, lockPath, func() {
		waited.Store(true)
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		_ = lock1.Close()
		t.Fatalf("expected DeadlineExceeded while lock1 held, got %v", err)
	}
	if !waited.Load() {
		_ = lock1.Close()
		t.Fatal("expected onWait callback to be invoked while lock is held")
	}

	// Release lock1 while lock2 is waiting, and verify lock2 acquires cleanly.
	var acquired2 atomic.Bool
	errCh := make(chan error, 1)
	go func() {
		l2, err2 := bootstrap.AcquireLock(context.Background(), lockPath, nil)
		if err2 == nil {
			acquired2.Store(true)
			_ = l2.Close()
		}
		errCh <- err2
	}()

	time.Sleep(50 * time.Millisecond)
	if acquired2.Load() {
		_ = lock1.Close()
		t.Fatal("lock2 acquired before lock1 was released")
	}

	if err := lock1.Close(); err != nil {
		t.Fatalf("lock1.Close() error: %v", err)
	}

	select {
	case err2 := <-errCh:
		if err2 != nil {
			t.Fatalf("lock2 failed after lock1 release: %v", err2)
		}
		if !acquired2.Load() {
			t.Fatal("expected lock2 to acquire after release")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for lock2 after lock1 release")
	}
}
