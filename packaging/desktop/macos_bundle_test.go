package desktop_test

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	macosKitDir   = "../../assets/branding/umbral-icons/macos"
	kitChecksums  = "../../assets/branding/umbral-icons/CHECKSUMS.sha256"
	buildDMGPath  = "../macos/build_dmg.sh"
	checkDMGPath  = "../macos/check_dmg.sh"
	selftestPath  = "../macos/check_selftest.sh"
	bomStoreMagic = "BOMStore"
)

type iconComposerDoc struct {
	Groups []struct {
		Layers []struct {
			ImageName string `json:"image-name"`
		} `json:"layers"`
	} `json:"groups"`
}

// TestMacOSBundleIncludesAssetsCarAndIconName_REQ_PKG_007 verifies that the macOS branding kit
// ships appicon.icon and compiled Assets.car alongside the macOS <= 15 umbral.icns fallback,
// and that packaging/macos/build_dmg.sh --app-only emits an Umbral.app carrying Assets.car,
// icons.icns, and CFBundleIconName = appicon, passing both check_dmg.sh and check_selftest.sh.
func TestMacOSBundleIncludesAssetsCarAndIconName_REQ_PKG_007(t *testing.T) {
	t.Parallel()

	// 1. Verify appicon.icon/icon.json and its four SVG layers against icon-composer-layers.
	iconDir := filepath.Join(macosKitDir, "appicon.icon")
	rawDoc, err := os.ReadFile(filepath.Join(iconDir, "icon.json"))
	if err != nil {
		t.Fatalf("read appicon.icon/icon.json: %v", err)
	}
	var doc iconComposerDoc
	if err := json.Unmarshal(rawDoc, &doc); err != nil {
		t.Fatalf("parse appicon.icon/icon.json: %v", err)
	}
	gotLayers := make(map[string]bool)
	for _, g := range doc.Groups {
		for _, l := range g.Layers {
			gotLayers[l.ImageName] = true
		}
	}
	wantLayers := []string{
		"0-background.svg",
		"1-spill-and-sill.svg",
		"2-door-light.svg",
		"3-prompt.svg",
	}
	for _, name := range wantLayers {
		if !gotLayers[name] {
			t.Errorf("appicon.icon/icon.json missing layer %q", name)
		}
		bundledLayer, err := os.ReadFile(filepath.Join(iconDir, "Assets", name))
		if err != nil {
			t.Fatalf("read appicon.icon/Assets/%s: %v", name, err)
		}
		srcLayer, err := os.ReadFile(filepath.Join(macosKitDir, "icon-composer-layers", name))
		if err != nil {
			t.Fatalf("read icon-composer-layers/%s: %v", name, err)
		}
		if !bytes.Equal(bundledLayer, srcLayer) {
			t.Errorf("appicon.icon/Assets/%s differs from icon-composer-layers/%s", name, name)
		}
	}

	// 2. Verify Assets.car (Liquid Glass catalog) and umbral.icns (macOS <= 15 fallback)
	// exist and match CHECKSUMS.sha256.
	assetsCarKit, err := os.ReadFile(filepath.Join(macosKitDir, "Assets.car"))
	if err != nil {
		t.Fatalf("read kit Assets.car: %v", err)
	}
	if len(assetsCarKit) < len(bomStoreMagic) || string(assetsCarKit[:len(bomStoreMagic)]) != bomStoreMagic {
		t.Fatalf("kit Assets.car does not start with %q magic", bomStoreMagic)
	}
	assertSHA256MatchesKit(t, assetsCarKit, "./macos/Assets.car")

	icnsKit, err := os.ReadFile(filepath.Join(macosKitDir, "umbral.icns"))
	if err != nil {
		t.Fatalf("read kit umbral.icns: %v", err)
	}
	assertSHA256MatchesKit(t, icnsKit, "./macos/umbral.icns")

	if runtime.GOOS == "windows" {
		// Shell packaging scripts require POSIX bash/python3; kit integrity above still ran.
		return
	}

	// 3. Build Umbral.app via build_dmg.sh --app-only with dummy executables and inspect the bundle.
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "bin")
	outDir := filepath.Join(tmp, "out")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatalf("mkdir binDir: %v", err)
	}
	for _, name := range []string{"umbral-desktop", "umbrald", "umb", "umbral-code"} {
		stub := filepath.Join(binDir, name)
		if err := os.WriteFile(stub, []byte("#!/bin/sh\necho 0.0.0-test\n"), 0o755); err != nil {
			t.Fatalf("write stub %s: %v", name, err)
		}
	}

	buildScript, err := filepath.Abs(buildDMGPath)
	if err != nil {
		t.Fatalf("abs build_dmg.sh: %v", err)
	}
	buildCmd := exec.CommandContext(t.Context(), buildScript, "--app-only", binDir, "0.0.0-test", outDir)
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build_dmg.sh --app-only failed: %v\n%s", err, out)
	}

	appDir := filepath.Join(outDir, "Umbral.app")
	plistBytes, err := os.ReadFile(filepath.Join(appDir, "Contents", "Info.plist"))
	if err != nil {
		t.Fatalf("read Info.plist: %v", err)
	}
	plist := parsePlistStringDict(t, plistBytes)
	if got := plist["CFBundleIdentifier"]; got != "io.github.ecrespo.Umbral" {
		t.Errorf("CFBundleIdentifier = %q, want %q", got, "io.github.ecrespo.Umbral")
	}
	if got := plist["CFBundleIconName"]; got != "appicon" {
		t.Errorf("CFBundleIconName = %q, want %q", got, "appicon")
	}
	if got := plist["CFBundleIconFile"]; got != "icons.icns" {
		t.Errorf("CFBundleIconFile = %q, want %q", got, "icons.icns")
	}
	if got := plist["NSMicrophoneUsageDescription"]; got == "" {
		t.Errorf("NSMicrophoneUsageDescription missing from Info.plist (required for macOS voice notes)")
	}

	bundledCar, err := os.ReadFile(filepath.Join(appDir, "Contents", "Resources", "Assets.car"))
	if err != nil {
		t.Fatalf("read bundled Assets.car: %v", err)
	}
	if !bytes.Equal(bundledCar, assetsCarKit) {
		t.Error("bundled Contents/Resources/Assets.car differs from branding kit")
	}

	bundledICNS, err := os.ReadFile(filepath.Join(appDir, "Contents", "Resources", "icons.icns"))
	if err != nil {
		t.Fatalf("read bundled icons.icns: %v", err)
	}
	if !bytes.Equal(bundledICNS, icnsKit) {
		t.Error("bundled Contents/Resources/icons.icns differs from branding kit")
	}

	// 4. Verify check_dmg.sh and check_selftest.sh both pass in --app mode.
	checkScript, err := filepath.Abs(checkDMGPath)
	if err != nil {
		t.Fatalf("abs check_dmg.sh: %v", err)
	}
	if out, err := exec.CommandContext(t.Context(), checkScript, "--app", appDir, "0.0.0-test").CombinedOutput(); err != nil {
		t.Fatalf("check_dmg.sh --app failed: %v\n%s", err, out)
	}

	selftestScript, err := filepath.Abs(selftestPath)
	if err != nil {
		t.Fatalf("abs check_selftest.sh: %v", err)
	}
	if out, err := exec.CommandContext(t.Context(), selftestScript, "--app", appDir, "0.0.0-test").CombinedOutput(); err != nil {
		t.Fatalf("check_selftest.sh --app failed: %v\n%s", err, out)
	}
}

func assertSHA256MatchesKit(t *testing.T, data []byte, kitRelPath string) {
	t.Helper()
	f, err := os.Open(kitChecksums)
	if err != nil {
		t.Fatalf("open %s: %v", kitChecksums, err)
	}
	defer func() { _ = f.Close() }()

	var want string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && fields[1] == kitRelPath {
			want = fields[0]
			break
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan %s: %v", kitChecksums, err)
	}
	if want == "" {
		t.Fatalf("%s not listed in %s", kitRelPath, kitChecksums)
	}
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("%s sha256 = %s, want %s", kitRelPath, got, want)
	}
}

// parsePlistStringDict extracts top-level <key>/<string> pairs from an Apple XML plist.
func parsePlistStringDict(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(raw))
	out := make(map[string]string)
	var curKey string
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("decode plist XML: %v", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "key":
			var k string
			if err := dec.DecodeElement(&k, &se); err != nil {
				t.Fatalf("decode plist key: %v", err)
			}
			curKey = k
		case "string":
			var v string
			if err := dec.DecodeElement(&v, &se); err != nil {
				t.Fatalf("decode plist string: %v", err)
			}
			if curKey != "" {
				out[curKey] = v
				curKey = ""
			}
		default:
			if se.Name.Local != "plist" && se.Name.Local != "dict" {
				curKey = ""
			}
		}
	}
	return out
}
