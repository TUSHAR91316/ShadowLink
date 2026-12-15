package network

import (
	"bufio"
	"io"
	"net"
	"strings"
	"testing"
)

// benchReadLine measures the cost of reading one control line from a stream.
// The peers write a peer-ID-length line (52 chars + newline) in a single write,
// which is the shape of the EXTEND line in a real 3-hop handshake.
func benchReadLine(b *testing.B, wrap func(net.Conn) io.Reader) {
	b.Helper()
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	line := []byte(strings.Repeat("Q", 52) + "\n")
	r := wrap(server)

	go func() {
		for i := 0; i < b.N; i++ {
			if _, err := client.Write(line); err != nil {
				return
			}
		}
	}()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := readLineRaw(r)
		if err != nil {
			b.Fatalf("readLineRaw: %v", err)
		}
		if len(got) != len(line)-1 {
			b.Fatalf("read %d bytes, want %d", len(got), len(line)-1)
		}
	}
}

// BenchmarkReadLineRaw_Unbuffered is the pre-optimization behaviour: one stream
// read per byte because bufio would over-read into the ECDH key that follows.
func BenchmarkReadLineRaw_Unbuffered(b *testing.B) {
	benchReadLine(b, func(c net.Conn) io.Reader { return c })
}

// BenchmarkReadLineRaw_Buffered wraps the stream once so the per-byte scan is
// served from memory and the buffered remainder feeds the subsequent ECDH and
// payload reads.
func BenchmarkReadLineRaw_Buffered(b *testing.B) {
	benchReadLine(b, func(c net.Conn) io.Reader {
		return bufio.NewReaderSize(c, handshakeReadBuffer)
	})
}

// BenchmarkCryptoShuffle measures peer-list randomisation during circuit setup.
func BenchmarkCryptoShuffle(b *testing.B) {
	src := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}
	dst := make([]int, len(src))

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		copy(dst, src)
		cryptoShuffle(dst)
	}
}
