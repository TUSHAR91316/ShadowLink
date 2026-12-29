package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	libp2pnet "github.com/libp2p/go-libp2p/core/network"
	"github.com/shadowlink/core/internal/config"
	"github.com/shadowlink/core/internal/discovery"
	"github.com/shadowlink/core/internal/network"
	"github.com/shadowlink/core/internal/socks5"
	"github.com/shadowlink/core/internal/sysproxy"
	"github.com/shadowlink/core/internal/telemetry"
)

// statusPrefix starts every machine-readable status line written in --gui mode.
// The GUI parses lines of the form "SLSTAT {json}" from stdout.
const statusPrefix = "SLSTAT "

func printBanner(guiMode bool) {
	if guiMode {
		return
	}
	useColor := os.Getenv("NO_COLOR") == ""
	lilac, deep, mint, dim, reset := "", "", "", "", ""
	if useColor {
		lilac = "\x1b[38;2;180;162;255m"
		deep = "\x1b[38;2;123;104;224m"
		mint = "\x1b[38;2;95;217;160m"
		dim = "\x1b[38;2;154;162;178m"
		reset = "\x1b[0m"
	}
	fmt.Printf(
		"\n"+
			"  %s  /\\  %s   %sSHADOWLINK%s %sdVPN%s\n"+
			"  %s /%s()%s\\ %s   %sMulti-Hop Onion-Routed Network%s\n"+
			"  %s \\%s**%s/ %s   %sXChaCha20-Poly1305 · X25519 · Kad-DHT%s\n"+
			"  %s  \\/  %s\n\n",
		deep, reset, lilac, reset, mint, reset,
		deep, lilac, deep, reset, dim, reset,
		deep, mint, deep, reset, dim, reset,
		deep, reset,
	)
}

func main() {
	// CLI flags — defaults sourced from config so they are never hardcoded here.
	port := flag.Int("port", config.DefaultP2PPort, "Port for incoming P2P connections (0 = OS-assigned)")
	socksPort := flag.Int("socks", config.DefaultSOCKSPort, "Port for the local SOCKS5 proxy")
	isEntry := flag.Bool("entry", false, "Run as an entry node (client-side proxy)")
	isRelay := flag.Bool("relay", false, "Run as a relay node (middleman hop)")
	isExit := flag.Bool("exit", false, "Run as an exit node (internet egress)")
	setProxy := flag.Bool("sysproxy", false, "Automatically configure the OS system proxy (Windows, macOS, Linux GNOME)")
	resetProxy := flag.Bool("reset-proxy", false, "Reset the OS system proxy and exit immediately")
	acceptEULA := flag.Bool("accept-eula", false, "Accept the EULA non-interactively (for headless servers and containers)")
	guiMode := flag.Bool("gui", false, "Report status as JSON lines on stdout and shut down when stdin closes (used by the desktop app)")
	flag.Parse()

	// Handle --reset-proxy before anything else so it exits cleanly.
	if *resetProxy {
		if err := sysproxy.Disable(); err != nil {
			log.Printf("Warning: failed to reset system proxy: %v", err)
		}
		return
	}

	// Default to entry node if no role is specified.
	if !*isEntry && !*isRelay && !*isExit {
		log.Println("No role specified — defaulting to --entry")
		*isEntry = true
	}

	checkEULA(*acceptEULA)
	printBanner(*guiMode)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	stats := &telemetry.Stats{}
	started := time.Now()
	var phase atomic.Value
	phase.Store("starting")
	var hostRef atomic.Pointer[discovery.DiscoveryService]
	var boundSOCKS atomic.Int64 // actual proxy port once listening (entry only)

	// In --gui mode the desktop app holds our stdin open. When the app exits or
	// asks us to stop, stdin reaches EOF and we shut down gracefully, which also
	// restores the system proxy. Without this, a closed GUI left an orphaned
	// daemon behind with the OS proxy still pointing at it.
	stdinClosed := make(chan struct{})
	if *guiMode {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			close(stdinClosed)
		}()
		go reportStatus(ctx, stats, &phase, &hostRef, &boundSOCKS, started)
	}

	log.Printf("Starting ShadowLink (entry=%v relay=%v exit=%v port=%d socks=%d)",
		*isEntry, *isRelay, *isExit, *port, *socksPort)

	// Initialise the libp2p host and Kad-DHT discovery service.
	// Relay and exit nodes accept inbound streams, so they need AutoRelay to
	// obtain a publicly reachable /p2p-circuit address when behind NAT. Entry
	// nodes only dial out and stay lightweight (hole punching is always on).
	var discoveryOpts []discovery.DiscoveryOption
	if *isRelay || *isExit {
		discoveryOpts = append(discoveryOpts, discovery.WithAutoRelay())
		// Keep the node ID across restarts; otherwise every restart leaves a dead
		// record in the DHT for clients to try. Named by port, so several nodes on
		// one machine stay distinct. Clients keep a new ID per run on purpose.
		if dir, err := os.UserConfigDir(); err != nil {
			log.Printf("Warning: no config folder, so this node gets a new ID on every start: %v", err)
		} else if *port != 0 {
			path := filepath.Join(dir, "shadowlink", fmt.Sprintf("node-%d.key", *port))
			discoveryOpts = append(discoveryOpts, discovery.WithIdentityFile(path))
		}
	}
	if *isRelay {
		discoveryOpts = append(discoveryOpts, discovery.WithRelayService())
	}
	ds, err := discovery.NewDiscoveryService(ctx, *port, config.DefaultBootstrapPeers, discoveryOpts...)
	if err != nil {
		log.Fatalf("Failed to initialise discovery service: %v", err)
	}
	defer ds.Host.Close()
	hostRef.Store(ds)

	// ── Relay / Exit node setup ────────────────────────────────────────────
	if *isRelay || *isExit {
		// Determine the role HandleStream enforces for incoming commands.
		role := config.RoleRelay
		if *isExit && !*isRelay {
			role = config.RoleExit
		} else if *isRelay && *isExit {
			role = config.RoleRelayExit
		}

		// Register the handler before announcing so peers that discover us
		// immediately are not rejected with "protocol not supported".
		// ctx is captured correctly here — the closure is set once, not per-call.
		ds.Host.SetStreamHandler(config.ProtocolID, func(s libp2pnet.Stream) {
			done := stats.TrackServed()
			defer done()
			network.HandleStream(ctx, s, role, ds)
		})

		// Announce in the background: each DHT provide can take up to a minute and
		// Announce keeps re-advertising for the lifetime of ctx.
		if *isRelay {
			go func() {
				if err := ds.Announce(ctx, config.RendezvousRelay); err != nil {
					log.Printf("Warning: failed to announce relay role (will retry): %v", err)
				}
			}()
		}
		if *isExit {
			go announceExit(ctx, config.ExitProbeInterval, network.ProbeTorEgress, func(ctx context.Context) {
				if err := ds.Announce(ctx, config.RendezvousExit); err != nil {
					log.Printf("Warning: failed to announce exit role (will retry): %v", err)
				}
			})
		}

		log.Printf("ShadowLink node ready (role=%s)", role)
	}

	var proxyConfigured bool
	defer func() {
		if proxyConfigured {
			if err := sysproxy.Disable(); err != nil {
				log.Printf("Warning: failed to reset system proxy: %v", err)
			}
		}
	}()

	proxyErrCh := make(chan error, 1)

	// ── Entry node setup ───────────────────────────────────────────────────
	if *isEntry {
		log.Printf("Starting SOCKS5 proxy on 127.0.0.1:%d", *socksPort)

		circuitDial := func(dialCtx context.Context, _, addr string) (net.Conn, error) {
			return network.DialCircuit(dialCtx, ds, addr, stats.SetNoRelay)
		}
		if *isExit {
			// Circuits never exit through this node itself. When it is the only exit
			// online, send this device's own traffic straight out rather than failing
			// every connection; the GUI is told so it can say so.
			circuitDial = network.NewLocalExitFallback(ctx, ds, stats.SetDirect, stats.SetNoRelay).Dial
		}
		dialer := stats.WrapDialer(circuitDial)

		proxy, err := socks5.NewServer(*socksPort, socks5.DialerFunc(dialer))
		if err != nil {
			log.Fatalf("Failed to create SOCKS5 proxy: %v", err)
		}

		go func() {
			if err := proxy.ListenAndServe(ctx); err != nil {
				log.Printf("SOCKS5 proxy error: %v", err)
				proxyErrCh <- err
			}
		}()

		// Only point the OS at the proxy once it is actually listening; otherwise a
		// port conflict would leave the whole system without internet access.
		select {
		case <-proxy.Ready():
		case err := <-proxyErrCh:
			log.Fatalf("Local proxy could not start on 127.0.0.1:%d: %v", *socksPort, err)
		}

		boundSOCKS.Store(int64(proxy.Port()))

		if *setProxy {
			if err := sysproxy.EnableSOCKS5("127.0.0.1", proxy.Port()); err != nil {
				log.Printf("Warning: failed to set system proxy: %v", err)
			} else {
				proxyConfigured = true
				stats.SetProxySet(true)
				log.Println("System proxy configured")
			}
		}
	}

	phase.Store("ready")

	// ── Block until SIGINT / SIGTERM or unexpected proxy fatal error ───────────
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-sigCh:
		log.Printf("Received signal %s — shutting down gracefully...", sig)
	case err := <-proxyErrCh:
		log.Printf("Fatal proxy error encountered: %v — terminating...", err)
	case <-stdinClosed:
		log.Println("Desktop app closed the control pipe — shutting down gracefully...")
	}
	cancel() // Cancel all active dials and DHT operations.
}

// announceExit advertises the exit role only while its egress works. An exit whose
// Tor proxy is down would otherwise attract traffic and fail all of it.
func announceExit(ctx context.Context, interval time.Duration, probe func(context.Context) (string, error), announce func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var stop context.CancelFunc // non-nil while announcing
	warned := false
	for {
		addr, err := probe(ctx)
		if ctx.Err() != nil {
			if stop != nil {
				stop()
			}
			return
		}
		switch {
		case err == nil && stop == nil:
			if addr == "" {
				log.Printf("Exit: Tor egress disabled — traffic leaves this node directly (sites see this node's IP)")
			} else {
				log.Printf("Exit: Tor egress proxy reachable at %s", addr)
			}
			var announceCtx context.Context
			announceCtx, stop = context.WithCancel(ctx)
			go announce(announceCtx)
			warned = false
		case err != nil:
			if stop != nil {
				stop()
				stop = nil
			}
			if !warned {
				log.Printf("Exit: WARNING: Tor SOCKS5 proxy at %s is unreachable: %v", addr, err)
				log.Printf("Exit: not advertising this node until Tor is running (checked every %s)", interval)
				log.Printf("Exit: start Tor, or set SHADOWLINK_TOR_SOCKS=direct to egress without Tor")
				warned = true
			}
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}

// checkEULA prompts the user to accept the Terms & Conditions on first run.
// A sentinel file (config.EULAFileName) is written to disk on acceptance.
// If the file already exists or autoAccept/env var is provided, the function returns immediately.
func checkEULA(autoAccept bool) {
	if _, err := os.Stat(config.EULAFileName); err == nil {
		return // Already accepted
	}

	if autoAccept || os.Getenv(config.EULAEnvVar) == "1" || strings.ToLower(os.Getenv(config.EULAEnvVar)) == "true" {
		if err := os.WriteFile(config.EULAFileName, []byte("accepted\n"), 0o600); err != nil {
			log.Printf("Warning: could not write EULA acceptance file: %v", err)
		}
		log.Println("Terms & Conditions accepted non-interactively.")
		return
	}

	fmt.Println("================================================================================")
	fmt.Println("         SHADOWLINK END USER LICENSE AGREEMENT & TERMS OF SERVICE")
	fmt.Println("================================================================================")
	fmt.Println("WARNING: By using this software, you agree to the following terms:")
	fmt.Println()
	fmt.Println("1. NO INFRASTRUCTURE: ShadowLink is an open-source protocol. The developers")
	fmt.Println("   operate NO network servers and have NO control over peer-to-peer traffic.")
	fmt.Println("2. ABSOLUTE LIMITATION OF LIABILITY: The developers assume ABSOLUTELY ZERO")
	fmt.Println("   LIABILITY for any damages, legal repercussions, or network traffic.")
	fmt.Println("3. COMPLIANCE: You assume 100% of the legal risk. You agree NOT to use this")
	fmt.Println("   software to violate any local, national, or international laws.")
	fmt.Println("4. EXIT NODES: Running an Exit Node exposes your IP to third-party traffic.")
	fmt.Println("   You do so ENTIRELY at your own personal and legal risk.")
	fmt.Println()
	fmt.Println("Read the full TERMS_AND_CONDITIONS.md before proceeding.")
	fmt.Println("================================================================================")
	fmt.Print("Type 'I ACCEPT' and press Enter to agree: ")

	reader := bufio.NewReader(os.Stdin)
	input, err := reader.ReadString('\n')
	if err != nil {
		fmt.Println("\nFailed to read input. Exiting.")
		os.Exit(1)
	}
	input = strings.TrimSpace(input)

	if input != "I ACCEPT" {
		fmt.Println("You did not accept the Terms & Conditions. Exiting.")
		os.Exit(1)
	}

	if err := os.WriteFile(config.EULAFileName, []byte("accepted\n"), 0o600); err != nil {
		log.Printf("Warning: could not write EULA acceptance file: %v", err)
	}
	fmt.Println("Terms accepted. Starting ShadowLink...")
}

// reportStatus prints one status line per second until ctx is cancelled.
func reportStatus(ctx context.Context, stats *telemetry.Stats, phase *atomic.Value, ds *atomic.Pointer[discovery.DiscoveryService], socksPort *atomic.Int64, started time.Time) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		var snap telemetry.Snapshot
		p, _ := phase.Load().(string)
		if d := ds.Load(); d != nil {
			snap = stats.NodeSnapshot(d.Host, p, int(socksPort.Load()), started)
		} else {
			snap = stats.NodeSnapshot(nil, p, int(socksPort.Load()), started)
		}
		fmt.Println(statusPrefix + telemetry.MarshalLine(snap))
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
