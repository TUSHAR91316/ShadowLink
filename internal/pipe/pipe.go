// Package pipe copies data both ways between two connections. The proxy, the
// VPN and the relay/exit bridge all use it, so connections end the same way
// everywhere.
package pipe

import (
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// HalfClosedIdle is how long the remaining direction may stay silent once the
// other one has finished. A closed client looks exactly like one that has only
// finished sending, so without a limit an idle server would keep the circuit open.
const HalfClosedIdle = 60 * time.Second

var halfClosedIdle = HalfClosedIdle // shortened by tests

var buffers = sync.Pool{
	New: func() any {
		b := make([]byte, 32*1024)
		return &b
	},
}

var errNoHalfClose = errors.New("pipe: connection cannot half-close")

// CloseWrite tells c's peer that no more data will be sent, leaving the other
// direction open. It returns an error if c cannot do that.
func CloseWrite(c net.Conn) error {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return errNoHalfClose
}

// Both copies a → b and b → a until both directions finish, then closes both
// connections. When one side finishes sending, the end of data is passed on and
// the reply may still arrive. An error on either side ends the pipe at once.
func Both(a, b net.Conn) error {
	var moved atomic.Int64
	done := make(chan error, 2)
	copyDir := func(dst, src net.Conn) {
		buf := buffers.Get().(*[]byte)
		defer buffers.Put(buf)
		// Hiding src's WriterTo keeps io.CopyBuffer on the pooled buffer.
		_, err := io.CopyBuffer(progressWriter{dst, &moved}, struct{ io.Reader }{src}, *buf)
		if err == nil {
			err = CloseWrite(dst)
		}
		done <- err
	}
	go copyDir(b, a)
	go copyDir(a, b)

	err := <-done
	finished := false
	if err == nil {
		err, finished = waitForOther(done, &moved)
	}
	_ = a.Close()
	_ = b.Close()
	if !finished {
		<-done
	}
	if errors.Is(err, errNoHalfClose) {
		return nil
	}
	return err
}

// waitForOther waits for the second direction, giving up once no data has moved
// for halfClosedIdle.
func waitForOther(done <-chan error, moved *atomic.Int64) (err error, finished bool) {
	tick := time.NewTicker(halfClosedIdle)
	defer tick.Stop()
	last := moved.Load()
	for {
		select {
		case err := <-done:
			return err, true
		case <-tick.C:
			now := moved.Load()
			if now == last {
				return nil, false
			}
			last = now
		}
	}
}

// progressWriter counts the bytes written so idle pipes can be told from busy ones.
type progressWriter struct {
	io.Writer
	moved *atomic.Int64
}

func (w progressWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.moved.Add(int64(n))
	return n, err
}
