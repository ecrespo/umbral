// Package qemu provides an optional, pure-Go cross-OS QEMU MicroVM sandbox adapter
// (Linux KVM, macOS HVF, Windows WHPX, or explicit TCG fallback) for strong hypervisor-level
// command isolation on demand (`sandbox_run` with `isolation="vm"`, REQ-SBX-013, DD-027).
package qemu

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/sandbox/domain"
)

const (
	defaultMemoryMB = 256
	minMemoryMB     = 64
	maxMemoryMB     = 16384
	defaultCPUs     = 2
	maxCPUs         = 32
	exitMarker      = "UMBRAL_VM_EXIT="

	osLinux   = "linux"
	osDarwin  = "darwin"
	osWindows = "windows"

	accelKVM  = "kvm"
	accelHVF  = "hvf"
	accelWHPX = "whpx"
	accelTCG  = "tcg"

	cpuHost = "host"
	cpuMax  = "max"

	machineQ35 = "q35"
)

// Domain errors returned by the QEMU MicroVM adapter.
var (
	ErrUnavailable   = errors.New("sandbox: qemu: hypervisor sandbox is not configured or unavailable")
	ErrUnsafeWorkDir = errors.New("sandbox: qemu: working directory cannot be mounted safely")
)

// Config configures the cross-OS QEMU MicroVM sandbox adapter (`[sandbox.qemu]` in config.toml).
type Config struct {
	Binary    string
	Kernel    string
	Initrd    string
	Accel     string // "auto" (default), "kvm", "hvf", "whpx", or "tcg"
	MemoryMB  int
	CPUs      int
	Protected []string
	// TargetOS and TargetArch default to runtime.GOOS/runtime.GOARCH (overridable in unit tests).
	TargetOS   string
	TargetArch string
}

// Spec describes the resolved QEMU machine, accelerator, and CPU flags for a host OS/arch.
type Spec struct {
	Machine string
	Accel   string
	CPU     string
	Console string
}

// Runner launches ephemeral, network-isolated QEMU MicroVMs scoped to a single work directory.
type Runner struct {
	cfg    Config
	goos   string
	goarch string
	binary string
	spec   Spec
	ready  bool
}

// New resolves the QEMU binary, guest kernel/initrd, and host hardware accelerator once.
// If any required piece is absent, Ready/Available returns false and Run fails closed.
func New(cfg Config) *Runner {
	goos := cfg.TargetOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := cfg.TargetArch
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	if cfg.MemoryMB <= 0 {
		cfg.MemoryMB = defaultMemoryMB
	}
	if cfg.MemoryMB < minMemoryMB {
		cfg.MemoryMB = minMemoryMB
	}
	if cfg.MemoryMB > maxMemoryMB {
		cfg.MemoryMB = maxMemoryMB
	}
	if cfg.CPUs <= 0 {
		cfg.CPUs = defaultCPUs
	}
	if cfg.CPUs > maxCPUs {
		cfg.CPUs = maxCPUs
	}

	r := &Runner{
		cfg:    cfg,
		goos:   goos,
		goarch: goarch,
	}
	r.spec = SelectSpec(goos, goarch, cfg.Accel, hasKVMDevice(goos))
	r.binary = resolveBinary(cfg.Binary, goos, goarch)
	r.ready = r.binary != "" && regularFileExists(cfg.Kernel) && regularFileExists(cfg.Initrd)
	return r
}

// Available reports whether QEMU and the configured guest kernel/initrd are ready to run VMs.
func (r *Runner) Available() bool { return r != nil && r.ready }

// BinaryPath returns the resolved QEMU executable path, or "" if not found.
func (r *Runner) BinaryPath() string {
	if r == nil {
		return ""
	}
	return r.binary
}

// Mechanism returns the truthful sandbox mechanism name (e.g. "qemu-kvm", "qemu-hvf",
// "qemu-whpx", or "qemu-tcg").
func (r *Runner) Mechanism() string {
	if r == nil || r.spec.Accel == "" {
		return "qemu"
	}
	return "qemu-" + r.spec.Accel
}

// SelectSpec picks the safest QEMU machine, accelerator, CPU, and serial console for
// Linux (KVM), macOS (HVF), and Windows (WHPX), falling back to TCG when unavailable or requested.
func SelectSpec(goos, goarch, requestedAccel string, kvmAccessible bool) Spec {
	req := strings.ToLower(strings.TrimSpace(requestedAccel))
	if req == "" || req == "auto" {
		switch goos {
		case osLinux:
			if kvmAccessible {
				req = accelKVM
			} else {
				req = accelTCG
			}
		case osDarwin:
			req = accelHVF
		case osWindows:
			req = accelWHPX
		default:
			req = accelTCG
		}
	}

	spec := Spec{Accel: req, Console: "ttyS0"}
	if goarch == "arm64" {
		spec.Machine = "virt"
		spec.Console = "ttyAMA0"
		if req == accelKVM || req == accelHVF {
			spec.CPU = cpuHost
		} else {
			spec.CPU = cpuMax
		}
		return spec
	}

	// x86_64 / amd64
	switch goos {
	case osLinux:
		spec.Machine = "microvm,x-option-roms=off,pit=off,pic=off,rtc=off"
		if req == accelKVM {
			spec.CPU = cpuHost
		} else {
			spec.CPU = cpuMax
		}
	case osDarwin:
		spec.Machine = machineQ35
		if req == accelHVF {
			spec.CPU = cpuHost
		} else {
			spec.CPU = cpuMax
		}
	case osWindows:
		spec.Machine = machineQ35
		spec.CPU = cpuMax
	default:
		spec.Machine = machineQ35
		spec.CPU = cpuMax
	}
	return spec
}

// BuildArgs validates workDir against protected directories and builds a hardened,
// network-disabled (`-net none`) QEMU invocation scoped strictly to workDir.
func (r *Runner) BuildArgs(workDir, command string) ([]string, error) {
	if !r.Available() {
		return nil, ErrUnavailable
	}
	if strings.TrimSpace(command) == "" {
		return nil, errors.New("sandbox: qemu: empty command")
	}
	cleanDir, err := r.validateWorkDir(workDir)
	if err != nil {
		return nil, err
	}

	encodedCmd := base64.StdEncoding.EncodeToString([]byte(command))
	appendLine := fmt.Sprintf("console=%s quiet panic=-1 rdinit=/init umbral_cmd=%s", r.spec.Console, encodedCmd)

	args := []string{
		"-nodefaults",
		"-no-reboot",
		"-nographic",
		"-display", "none",
		"-M", r.spec.Machine,
		"-accel", r.spec.Accel,
		"-cpu", r.spec.CPU,
		"-m", strconv.Itoa(r.cfg.MemoryMB),
		"-smp", strconv.Itoa(r.cfg.CPUs),
		"-net", "none",
		"-serial", "stdio",
		"-kernel", r.cfg.Kernel,
		"-initrd", r.cfg.Initrd,
		"-append", appendLine,
	}

	// Scope host filesystem visibility strictly to cleanDir (never host $HOME or daemon dirs).
	if r.goos == osWindows {
		args = append(args, "-drive", fmt.Sprintf("file=fat:rw:%s,format=raw,media=disk,if=virtio", cleanDir))
	} else {
		args = append(args, "-virtfs", fmt.Sprintf("local,path=%s,mount_tag=umbral_work,security_model=mapped-xattr", cleanDir))
	}
	return args, nil
}

// Run executes command inside an ephemeral QEMU MicroVM scoped to workDir, enforcing timeout
// and returning the guest exit code and serial output. Fails closed if QEMU is unavailable.
func (r *Runner) Run(ctx context.Context, workDir, command string, timeout time.Duration) (int, string, error) {
	args, err := r.BuildArgs(workDir, command)
	if err != nil {
		return 0, "", err
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, r.binary, args...) // #nosec G204 -- hardened QEMU hypervisor invocation
	cmd.Dir = workDir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}

	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	runErr := cmd.Run()
	output, exitCode, foundMarker := parseVMOutput(buf.String())
	if runErr != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return 124, output + fmt.Sprintf("\n[qemu-vm stopped: timed out after %v]\n", timeout), nil
		}
		if foundMarker {
			return exitCode, output, nil
		}
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			return ee.ExitCode(), output, nil
		}
		return 0, output, fmt.Errorf("sandbox: qemu: %w", runErr)
	}
	return exitCode, output, nil
}

func (r *Runner) validateWorkDir(workDir string) (string, error) {
	if workDir == "" || !filepath.IsAbs(workDir) {
		return "", fmt.Errorf("%w: %q must be an absolute path", ErrUnsafeWorkDir, workDir)
	}
	clean := resolvePath(workDir)
	// Reject commas and control chars which could inject QEMU option fields in -virtfs / -drive.
	if strings.ContainsAny(clean, ",\n\r\x00") {
		return "", fmt.Errorf("%w: %q contains forbidden characters", ErrUnsafeWorkDir, workDir)
	}
	if clean == string(filepath.Separator) || clean == filepath.VolumeName(clean)+string(filepath.Separator) {
		return "", fmt.Errorf("%w: refusing to mount filesystem root", ErrUnsafeWorkDir)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cleanHome := resolvePath(home)
		if clean == cleanHome || domain.Within(cleanHome, clean) {
			return "", fmt.Errorf("%w: refusing to mount host home directory %s", ErrUnsafeWorkDir, clean)
		}
	}
	for _, prot := range r.cfg.Protected {
		if prot == "" {
			continue
		}
		p := resolvePath(prot)
		if domain.Within(p, clean) || domain.Within(clean, p) {
			return "", fmt.Errorf("%w: %s reaches protected directory %s", ErrUnsafeWorkDir, clean, p)
		}
	}
	return clean, nil
}

// resolvePath resolves symlinks through the nearest existing ancestor so non-existent child
// paths under symlinked roots (e.g. macOS /var -> /private/var) match protected prefixes.
func resolvePath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for dir := p; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			if rest == "" {
				return resolved
			}
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return p
		}
		if rest == "" {
			rest = filepath.Base(dir)
		} else {
			rest = filepath.Join(filepath.Base(dir), rest)
		}
	}
}

func resolveBinary(configured, goos, goarch string) string {
	if configured != "" {
		if filepath.IsAbs(configured) || strings.ContainsAny(configured, `/\`) {
			if regularFileExists(configured) {
				return configured
			}
			return ""
		}
		if p, err := exec.LookPath(configured); err == nil {
			return p
		}
		return ""
	}
	name := "qemu-system-x86_64"
	if goarch == "arm64" {
		name = "qemu-system-aarch64"
	}
	if goos == osWindows {
		name += ".exe"
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

func regularFileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func hasKVMDevice(goos string) bool {
	if goos != osLinux {
		return false
	}
	f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func parseVMOutput(raw string) (cleaned string, exitCode int, found bool) {
	lines := strings.Split(raw, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if val, ok := strings.CutPrefix(trimmed, exitMarker); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(val)); err == nil {
				exitCode = n
				found = true
				continue
			}
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n"), exitCode, found
}
