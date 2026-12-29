package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestAnnounceExit follows an exit whose Tor proxy is down, comes up, and goes
// down again.
func TestAnnounceExit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	results := make(chan error)
	announced := make(chan context.Context, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		announceExit(ctx, time.Millisecond, func(ctx context.Context) (string, error) {
			select {
			case err := <-results:
				return "proxy", err
			case <-ctx.Done():
				return "proxy", ctx.Err()
			}
		}, func(ctx context.Context) { announced <- ctx })
	}()

	down := errors.New("refused")
	results <- down
	results <- down // the first probe has been handled by now
	select {
	case <-announced:
		t.Fatal("announced while the egress was down")
	default:
	}

	results <- nil
	announceCtx := <-announced
	results <- down
	select {
	case <-announceCtx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("kept announcing after the egress went down")
	}

	results <- nil
	announceCtx = <-announced
	cancel()
	<-finished
	if announceCtx.Err() == nil {
		t.Error("announcing outlived the node")
	}
}
