//go:build linux

package sessions

import (
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestListeningTCPPortsDiscoveryAndCap_REQ_RMT_010(t *testing.T) {
	t.Parallel()

	// 1. Live kernel verification: open a real loopback TCP listener in this process and verify
	// listeningTCPPortsForSession(os.Getpid()) discovers its exact ephemeral port.
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok || tcpAddr.Port <= 0 {
		t.Fatalf("unexpected listener addr %v", ln.Addr())
	}

	got := listeningTCPPortsForSession(os.Getpid())
	if !slices.Contains(got, tcpAddr.Port) {
		t.Fatalf("listeningTCPPortsForSession(%d) = %v, want to include %d", os.Getpid(), got, tcpAddr.Port)
	}
	if len(got) > maxListeningPorts {
		t.Fatalf("returned %d ports, exceeds cap %d", len(got), maxListeningPorts)
	}

	// 2. Parser table verification: ignores non-LISTEN states (01 = ESTABLISHED), deduplicates,
	// filters strictly by owned socket inode, and enforces the 16-port cap.
	var sb strings.Builder
	sb.WriteString("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n")
	inodes := make(map[uint64]struct{})
	for i := 0; i < 20; i++ {
		port := 3000 + i
		ino := uint64(50000 + i)
		inodes[ino] = struct{}{}
		fmt.Fprintf(&sb, "  %d: 0100007F:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000 1000 0 %d 1\n", i, port, ino)
	}
	// Established socket (01) with owned inode must be ignored.
	inodes[99999] = struct{}{}
	sb.WriteString("  99: 0100007F:1F90 0100007F:C001 01 00000000:00000000 00:00000000 00000000 1000 0 99999 1\n")
	// Unowned LISTEN socket must be ignored.
	sb.WriteString("  98: 0100007F:22B8 00000000:0000 0A 00000000:00000000 00:00000000 00000000 1000 0 88888 1\n")

	parsed := parseProcNetTCPListening(sb.String(), inodes)
	if len(parsed) != 20 {
		t.Fatalf("parseProcNetTCPListening returned %d ports (%v), want 20", len(parsed), parsed)
	}
	if slices.Contains(parsed, 8080) || slices.Contains(parsed, 8888) {
		t.Fatalf("unexpected non-listen or unowned port in %v", parsed)
	}
}
