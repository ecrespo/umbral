package fyneapp_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
)

func TestEmbeddedIconMatchesKitChecksum_REQ_PKG_006(t *testing.T) {
	t.Parallel()

	checksumPath := filepath.Join("..", "..", "..", "assets", "branding", "umbral-icons", "CHECKSUMS.sha256")
	wantHash := lookupKitChecksum(t, checksumPath, "./linux/share/icons/hicolor/256x256/apps/io.github.ecrespo.Umbral.png")

	res := fyneapp.AppIcon()
	if res == nil {
		t.Fatal("AppIcon() returned nil")
	}
	if res.Name() != "io.github.ecrespo.Umbral.png" {
		t.Fatalf("AppIcon().Name() = %q, want %q", res.Name(), "io.github.ecrespo.Umbral.png")
	}

	raw := res.Content()
	sum := sha256.Sum256(raw)
	gotHash := hex.EncodeToString(sum[:])
	if gotHash != wantHash {
		t.Fatalf("embedded icon SHA-256 = %s, want kit checksum %s", gotHash, wantHash)
	}

	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("embedded icon is not a valid PNG: %v", err)
	}
	if cfg.Width != 256 || cfg.Height != 256 {
		t.Fatalf("embedded icon dimensions = %dx%d, want 256x256", cfg.Width, cfg.Height)
	}
}

func lookupKitChecksum(t *testing.T, checksumPath, target string) string {
	t.Helper()
	f, err := os.Open(checksumPath)
	if err != nil {
		t.Fatalf("open %s: %v", checksumPath, err)
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && fields[1] == target {
			return fields[0]
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", checksumPath, err)
	}
	t.Fatalf("checksum entry for %s not found in %s", target, checksumPath)
	return ""
}
