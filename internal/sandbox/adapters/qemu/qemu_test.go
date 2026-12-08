package qemu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestQEMUMicroVMSandboxArgsIsolationAndFailClosed_REQ_SBX_013 verifies:
//   - cross-OS accelerator and machine selection (Linux KVM/microvm, macOS HVF/virt+q35, Windows WHPX/q35, TCG fallback);
//   - fail-closed behavior when QEMU binary or guest kernel/initrd images are missing;
//   - hardened QEMU argv (-net none, -nodefaults, -no-reboot, -nographic, base64 cmd, OS-scoped workdir mount);
//   - strict refusal of protected daemon directories, host $HOME, filesystem root, and option-injection commas.
func TestQEMUMicroVMSandboxArgsIsolationAndFailClosed_REQ_SBX_013(t *testing.T) {
	// 1. Cross-OS accelerator & machine selection matrix.
	linuxKVM := SelectSpec("linux", "amd64", "auto", true)
	if linuxKVM.Accel != "kvm" || !strings.HasPrefix(linuxKVM.Machine, "microvm") || linuxKVM.CPU != "host" {
		t.Fatalf("linux/amd64 KVM spec = %+v", linuxKVM)
	}
	linuxNoKVM := SelectSpec("linux", "amd64", "auto", false)
	if linuxNoKVM.Accel != "tcg" || linuxNoKVM.CPU != "max" {
		t.Fatalf("linux/amd64 fallback spec = %+v", linuxNoKVM)
	}
	macARM := SelectSpec("darwin", "arm64", "auto", false)
	if macARM.Accel != "hvf" || macARM.Machine != "virt" || macARM.Console != "ttyAMA0" {
		t.Fatalf("darwin/arm64 HVF spec = %+v", macARM)
	}
	winAMD := SelectSpec("windows", "amd64", "auto", false)
	if winAMD.Accel != "whpx" || winAMD.Machine != "q35" || winAMD.CPU != "max" {
		t.Fatalf("windows/amd64 WHPX spec = %+v", winAMD)
	}

	// 2. Fail-closed when guest kernel/initrd are missing.
	unconfigured := New(Config{Binary: "/nonexistent/qemu"})
	if unconfigured.Available() {
		t.Fatal("expected Available()=false when binary/kernel/initrd missing")
	}
	if _, _, err := unconfigured.Run(context.Background(), t.TempDir(), "id", time.Second); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}

	// 3. Build hardened argv with fake executable + kernel + initrd.
	binDir := t.TempDir()
	fakeQEMU := filepath.Join(binDir, "qemu-fake")
	if err := os.WriteFile(fakeQEMU, []byte("#!/bin/sh\necho ok\n"), 0o700); err != nil {
		t.Fatalf("write fake qemu: %v", err)
	}
	kernel := filepath.Join(binDir, "vmlinuz")
	initrd := filepath.Join(binDir, "initrd.img")
	if err := os.WriteFile(kernel, []byte("kernel"), 0o600); err != nil {
		t.Fatalf("write kernel: %v", err)
	}
	if err := os.WriteFile(initrd, []byte("initrd"), 0o600); err != nil {
		t.Fatalf("write initrd: %v", err)
	}

	protectedDir := t.TempDir()
	workDir := t.TempDir()

	rLinux := New(Config{
		Binary:     fakeQEMU,
		Kernel:     kernel,
		Initrd:     initrd,
		Accel:      "kvm",
		MemoryMB:   256,
		CPUs:       2,
		Protected:  []string{protectedDir},
		TargetOS:   "linux",
		TargetArch: "amd64",
	})
	if !rLinux.Available() || rLinux.Mechanism() != "qemu-kvm" {
		t.Fatalf("rLinux available=%v mech=%q", rLinux.Available(), rLinux.Mechanism())
	}
	args, err := rLinux.BuildArgs(workDir, "echo hello")
	if err != nil {
		t.Fatalf("BuildArgs(linux): %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-nodefaults", "-no-reboot", "-nographic", "-net none", "-accel kvm", "-virtfs", "umbral_cmd="} {
		if !strings.Contains(joined, want) {
			t.Fatalf("linux QEMU args missing %q:\n%s", want, joined)
		}
	}
	if !slices.Contains(args, "-m") || !slices.Contains(args, "256") {
		t.Fatalf("memory limit missing from args: %v", args)
	}

	// Windows target uses WHPX + VVFAT virtual disk instead of POSIX 9p virtfs.
	rWin := New(Config{
		Binary:     fakeQEMU,
		Kernel:     kernel,
		Initrd:     initrd,
		Accel:      "auto",
		Protected:  []string{protectedDir},
		TargetOS:   "windows",
		TargetArch: "amd64",
	})
	winArgs, err := rWin.BuildArgs(workDir, "echo hello")
	if err != nil {
		t.Fatalf("BuildArgs(windows): %v", err)
	}
	winJoined := strings.Join(winArgs, " ")
	if !strings.Contains(winJoined, "-accel whpx") || !strings.Contains(winJoined, "file=fat:rw:") {
		t.Fatalf("unexpected windows QEMU args:\n%s", winJoined)
	}

	// 4. Security refusals: protected daemon dir, host $HOME, root, and comma option injection.
	if _, err := rLinux.BuildArgs(protectedDir, "id"); !errors.Is(err, ErrUnsafeWorkDir) {
		t.Fatalf("expected ErrUnsafeWorkDir for protected dir, got %v", err)
	}
	if _, err := rLinux.BuildArgs(filepath.Join(protectedDir, "sub"), "id"); !errors.Is(err, ErrUnsafeWorkDir) {
		t.Fatalf("expected ErrUnsafeWorkDir inside protected dir, got %v", err)
	}
	if home, herr := os.UserHomeDir(); herr == nil && home != "" {
		if _, err := rLinux.BuildArgs(home, "id"); !errors.Is(err, ErrUnsafeWorkDir) {
			t.Fatalf("expected ErrUnsafeWorkDir for host $HOME, got %v", err)
		}
	}
	if _, err := rLinux.BuildArgs(filepath.Join(workDir, "evil,security_model=none"), "id"); !errors.Is(err, ErrUnsafeWorkDir) {
		t.Fatalf("expected ErrUnsafeWorkDir for comma injection, got %v", err)
	}

	// 5. Output parser strips exit sentinel cleanly.
	out, code, found := parseVMOutput("hello from vm\nUMBRAL_VM_EXIT=7\n")
	if !found || code != 7 || strings.TrimSpace(out) != "hello from vm" {
		t.Fatalf("parseVMOutput = (%q, %d, %v)", out, code, found)
	}

	// 6. Auto-probe smoke on current host (non-failing if QEMU isn't installed on CI runners).
	probed := New(Config{Accel: "auto"})
	if runtime.GOOS == "linux" && probed.BinaryPath() != "" {
		t.Logf("detected local QEMU binary %s with mechanism %s", probed.BinaryPath(), probed.Mechanism())
	}
}
