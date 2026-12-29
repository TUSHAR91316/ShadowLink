package vpn

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// dnsClient sends DNS queries over TCP (RFC 7766 framing) through circuits.
//
// Building a circuit costs a DHT lookup plus two key exchanges, so idle
// connections are pooled and reused instead of opening one per query.
type dnsClient struct {
	dial     Dialer
	upstream string

	mu     sync.Mutex
	idle   []net.Conn
	closed bool
}

const dnsPoolSize = 4

func newDNSClient(dial Dialer, upstream string) *dnsClient {
	return &dnsClient{dial: dial, upstream: upstream}
}

// exchange sends one query and returns the response, retrying once on a fresh
// connection if a pooled one turned out to be dead.
func (d *dnsClient) exchange(ctx context.Context, query []byte) ([]byte, error) {
	if len(query) < 12 || len(query) > dnsMaxMessage {
		return nil, fmt.Errorf("dns: invalid query length %d", len(query))
	}
	ctx, cancel := context.WithTimeout(ctx, dnsQueryTimeout)
	defer cancel()

	for attempt := 0; attempt < 2; attempt++ {
		conn, pooled, err := d.get(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}
		timeout := dnsQueryTimeout
		if pooled {
			timeout = dnsPooledTimeout
		}
		tripCtx, cancelTrip := context.WithTimeout(ctx, timeout)
		resp, err := roundTrip(tripCtx, conn, query)
		cancelTrip()
		if err == nil {
			d.put(conn)
			return resp, nil
		}
		_ = conn.Close()
		if !pooled || ctx.Err() != nil {
			return nil, err
		}
	}
	return nil, errors.New("dns: no usable connection")
}

// get returns a pooled connection, or a new one if none is idle or fresh is set.
func (d *dnsClient) get(ctx context.Context, fresh bool) (net.Conn, bool, error) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil, false, net.ErrClosed
	}
	if n := len(d.idle); n > 0 && !fresh {
		c := d.idle[n-1]
		d.idle = d.idle[:n-1]
		d.mu.Unlock()
		return c, true, nil
	}
	d.mu.Unlock()
	c, err := d.dial(ctx, "tcp", d.upstream)
	if err != nil {
		return nil, false, fmt.Errorf("dns: open circuit to resolver: %w", err)
	}
	return c, false, nil
}

func (d *dnsClient) put(c net.Conn) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed || len(d.idle) >= dnsPoolSize {
		_ = c.Close()
		return
	}
	d.idle = append(d.idle, c)
}

func (d *dnsClient) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	for _, c := range d.idle {
		_ = c.Close()
	}
	d.idle = nil
}

// roundTrip writes one length-prefixed query and reads the matching response.
func roundTrip(ctx context.Context, c net.Conn, query []byte) ([]byte, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(dnsQueryTimeout)
	}
	_ = c.SetDeadline(deadline)
	defer func() { _ = c.SetDeadline(time.Time{}) }()

	msg := make([]byte, 2+len(query))
	binary.BigEndian.PutUint16(msg, uint16(len(query))) // #nosec G115 -- bounded by dnsMaxMessage
	copy(msg[2:], query)
	if _, err := c.Write(msg); err != nil {
		return nil, fmt.Errorf("dns: write query: %w", err)
	}

	for {
		var lenBuf [2]byte
		if _, err := io.ReadFull(c, lenBuf[:]); err != nil {
			return nil, fmt.Errorf("dns: read response length: %w", err)
		}
		n := int(binary.BigEndian.Uint16(lenBuf[:]))
		if n < 12 {
			return nil, fmt.Errorf("dns: short response (%d bytes)", n)
		}
		resp := make([]byte, n)
		if _, err := io.ReadFull(c, resp); err != nil {
			return nil, fmt.Errorf("dns: read response: %w", err)
		}
		// A reused connection may still hold a late answer to an earlier,
		// timed-out query; skip anything whose ID does not match.
		if resp[0] == query[0] && resp[1] == query[1] {
			return resp, nil
		}
	}
}
