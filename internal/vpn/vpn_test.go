package vpn

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

// fakeCircuits records dialled addresses and serves them from in-memory handlers,
// standing in for real ShadowLink circuits.
type fakeCircuits struct {
	mu     sync.Mutex
	dialed []string
	serve  func(addr string, c net.Conn)
}

func (f *fakeCircuits) dial(_ context.Context, network, addr string) (net.Conn, error) {
	if network != "tcp" {
		return nil, errors.New("circuits carry tcp only")
	}
	f.mu.Lock()
	f.dialed = append(f.dialed, addr)
	f.mu.Unlock()
	local, remote := net.Pipe()
	go f.serve(addr, remote)
	return local, nil
}

func (f *fakeCircuits) addrs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.dialed...)
}

// shuttle moves packets written to from into to, like a TUN device would.
func shuttle(ctx context.Context, from, to *channel.Endpoint) {
	for {
		pkt := from.ReadContext(ctx)
		if pkt == nil {
			return
		}
		view := pkt.ToView()
		proto := pkt.NetworkProtocolNumber
		pkt.DecRef()
		in := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithView(view)})
		to.InjectInbound(proto, in)
		in.DecRef()
	}
}

// newDevice starts an Engine and returns a client stack playing the role of the
// phone's operating system, whose every packet goes into the engine.
func newDevice(t *testing.T, f *fakeCircuits) *stack.Stack {
	t.Helper()
	const mtu = 1500
	osLink := channel.New(512, mtu, "")
	tunLink := channel.New(512, mtu, "")

	eng, err := Start(tunLink, nil, f.dial, "")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	osStack := stack.New(stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
	})
	if err := osStack.CreateNIC(1, osLink); err != nil {
		t.Fatalf("CreateNIC: %v", err)
	}
	addr := tcpip.ProtocolAddress{
		Protocol:          ipv4.ProtocolNumber,
		AddressWithPrefix: tcpip.AddrFrom4([4]byte{10, 111, 222, 1}).WithPrefix(),
	}
	if err := osStack.AddProtocolAddress(1, addr, stack.AddressProperties{}); err != nil {
		t.Fatalf("AddProtocolAddress: %v", err)
	}
	osStack.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}})

	ctx, cancel := context.WithCancel(context.Background())
	go shuttle(ctx, osLink, tunLink)
	go shuttle(ctx, tunLink, osLink)

	t.Cleanup(func() {
		cancel()
		eng.Stop()
		osStack.Close()
	})
	return osStack
}

func TestEngine_TCPFlowGoesThroughCircuit(t *testing.T) {
	f := &fakeCircuits{serve: func(_ string, c net.Conn) {
		defer c.Close()
		_, _ = io.Copy(c, c) // echo server at the far end of the circuit
	}}
	osStack := newDevice(t, f)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dst := tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte{93, 184, 216, 34}), Port: 443}
	conn, err := gonet.DialContextTCP(ctx, osStack, dst, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatalf("app dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	payload := bytes.Repeat([]byte("onion"), 20000) // 100 KB, many segments
	go func() { _, _ = conn.Write(payload) }()
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, got); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("echoed bytes differ")
	}
	if a := f.addrs(); len(a) != 1 || a[0] != "93.184.216.34:443" {
		t.Errorf("circuit dialled %v, want [93.184.216.34:443]", a)
	}
}

// dnsServer answers DNS-over-TCP queries with a response carrying the query ID.
func dnsServer(answer byte) func(string, net.Conn) {
	return func(_ string, c net.Conn) {
		defer c.Close()
		for {
			var l [2]byte
			if _, err := io.ReadFull(c, l[:]); err != nil {
				return
			}
			q := make([]byte, binary.BigEndian.Uint16(l[:]))
			if _, err := io.ReadFull(c, q); err != nil {
				return
			}
			resp := append([]byte{q[0], q[1]}, bytes.Repeat([]byte{answer}, 14)...)
			out := binary.BigEndian.AppendUint16(nil, uint16(len(resp)))
			if _, err := c.Write(append(out, resp...)); err != nil {
				return
			}
		}
	}
}

func TestEngine_DNSResolvedThroughExit(t *testing.T) {
	f := &fakeCircuits{serve: dnsServer(0xAB)}
	osStack := newDevice(t, f)

	// The app queries whatever resolver the VPN advertised; the engine sends it
	// to the upstream resolver over a circuit instead.
	dst := &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte{10, 111, 222, 2}), Port: 53}
	conn, err := gonet.DialUDP(osStack, nil, dst, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatalf("app dial udp: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	for i, id := range [][2]byte{{0x12, 0x34}, {0x56, 0x78}} {
		query := append([]byte{id[0], id[1]}, make([]byte, 20)...)
		if _, err := conn.Write(query); err != nil {
			t.Fatalf("write query %d: %v", i, err)
		}
		buf := make([]byte, 512)
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatalf("read response %d: %v", i, err)
		}
		if n != 16 || buf[0] != id[0] || buf[1] != id[1] || buf[2] != 0xAB {
			t.Fatalf("response %d = %x", i, buf[:n])
		}
	}

	a := f.addrs()
	if len(a) != 1 || a[0] != DefaultDNSUpstream {
		t.Errorf("circuits dialled %v, want one pooled circuit to %s", a, DefaultDNSUpstream)
	}
}

func TestEngine_OtherUDPIsDropped(t *testing.T) {
	f := &fakeCircuits{serve: func(_ string, c net.Conn) { _ = c.Close() }}
	osStack := newDevice(t, f)

	dst := &tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFrom4([4]byte{8, 8, 8, 8}), Port: 443}
	conn, err := gonet.DialUDP(osStack, nil, dst, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatalf("app dial udp: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("quic initial")); err != nil {
		t.Fatalf("write: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, err := conn.Read(make([]byte, 64)); err == nil {
		t.Error("expected no reply for non-DNS UDP")
	}
	if a := f.addrs(); len(a) != 0 {
		t.Errorf("non-DNS UDP must not open circuits, dialled %v", a)
	}
}

func TestDNSClient_SkipsStaleAnswers(t *testing.T) {
	local, remote := net.Pipe()
	go func() {
		defer remote.Close()
		var l [2]byte
		_, _ = io.ReadFull(remote, l[:])
		q := make([]byte, binary.BigEndian.Uint16(l[:]))
		_, _ = io.ReadFull(remote, q)
		for _, id := range [][2]byte{{0xde, 0xad}, {q[0], q[1]}} { // late answer first
			resp := append([]byte{id[0], id[1]}, make([]byte, 10)...)
			_, _ = remote.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(resp))), resp...))
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := roundTrip(ctx, local, append([]byte{0x01, 0x02}, make([]byte, 10)...))
	if err != nil {
		t.Fatalf("roundTrip: %v", err)
	}
	if resp[0] != 0x01 || resp[1] != 0x02 {
		t.Errorf("got answer for ID %x%x, want 0102", resp[0], resp[1])
	}
}

func TestDNSClient_RejectsBadQueries(t *testing.T) {
	d := newDNSClient(func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("must not dial for an invalid query")
		return nil, nil
	}, DefaultDNSUpstream)
	if _, err := d.exchange(context.Background(), []byte{1, 2, 3}); err == nil {
		t.Error("expected an error for a truncated query")
	}
}

// TestDNSClient_DeadPool verifies one query survives a pool full of dead
// connections, whether they fail at once or just never answer.
func TestDNSClient_DeadPool(t *testing.T) {
	for name, silent := range map[string]bool{"closed": false, "silent": true} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &fakeCircuits{serve: dnsServer(0xAB)}
				d := newDNSClient(f.dial, DefaultDNSUpstream)
				defer d.close()
				for range dnsPoolSize {
					local, remote := net.Pipe()
					if !silent {
						_ = remote.Close()
					}
					d.put(local)
				}
				start := time.Now()
				resp, err := d.exchange(context.Background(), append([]byte{1, 2}, make([]byte, 10)...))
				if err != nil {
					t.Fatalf("exchange: %v", err)
				}
				if resp[2] != 0xAB {
					t.Errorf("response = %x", resp)
				}
				if a := f.addrs(); len(a) != 1 {
					t.Errorf("dialled %v, want one fresh connection", a)
				}
				if took := time.Since(start); took > dnsPooledTimeout {
					t.Errorf("took %v, want at most %v", took, dnsPooledTimeout)
				}
			})
		})
	}
}

// TestHandleTCP_StopEndsFlow verifies cancelling the engine ends an idle flow.
func TestHandleTCP_StopEndsFlow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app, c := net.Pipe()
		defer app.Close()
		circuit, far := net.Pipe()
		defer far.Close()
		ctx, cancel := context.WithCancel(context.Background())
		h := &handler{ctx: ctx, cancel: cancel, dial: func(context.Context, string, string) (net.Conn, error) {
			return circuit, nil
		}}
		done := make(chan struct{})
		go func() { h.handleTCP(c, "192.0.2.1:443"); close(done) }()
		synctest.Wait() // both directions are now waiting for data
		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Error("flow still open after the engine stopped")
			_ = app.Close()
			<-done
		}
	})
}
