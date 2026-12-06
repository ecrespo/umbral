package config

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultMaxConfigBytes bounds configuration files (config.toml, models.toml, agents/*.toml)
// read by umbrald (REQ-SEC-037).
const DefaultMaxConfigBytes int64 = 1 << 20 // 1 MiB

const (
	osWindows = "windows"
	osDarwin  = "darwin"
)

// ReadConfigFile reads a configuration file while enforcing REQ-SEC-037:
//   - rejects symlinks whose target escapes the file's parent config directory;
//   - rejects non-regular files (directories, FIFOs, sockets, devices);
//   - rejects group- or world-writable files on Unix (mode & 0o022 != 0);
//   - enforces a strict byte ceiling (maxBytes).
//
// Missing files return os.ErrNotExist unwrapped so callers preserve default-config behavior.
func ReadConfigFile(path string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxConfigBytes
	}
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	target := path
	if linfo.Mode()&os.ModeSymlink != 0 {
		allowedRoot, err := configSymlinkRoot(path)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: resolve config directory: %w", ErrSettingsInvalid, path, err)
		}
		realTarget, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: resolve config symlink: %w", ErrSettingsInvalid, path, err)
		}
		if !pathWithinDir(allowedRoot, realTarget) {
			return nil, fmt.Errorf("%w: %s: symlink escapes configuration directory", ErrSettingsInvalid, path)
		}
		target = realTarget
	}

	// #nosec G304 -- target is validated to stay inside the daemon's own configuration directory
	f, err := os.Open(target)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s: not a regular file", ErrSettingsInvalid, path)
	}
	if runtime.GOOS != osWindows && info.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("%w: %s: mode %04o is group- or world-writable (must not have 0022 bits)",
			ErrSettingsInvalid, path, info.Mode().Perm())
	}
	if info.Size() > maxBytes {
		return nil, fmt.Errorf("%w: %s: size %d exceeds %d byte limit", ErrSettingsInvalid, path, info.Size(), maxBytes)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, fmt.Errorf("%w: %s: exceeds %d byte limit", ErrSettingsInvalid, path, maxBytes)
	}
	return raw, nil
}

func configSymlinkRoot(path string) (string, error) {
	realDir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		if realXDG, err := filepath.EvalSymlinks(xdg); err == nil && pathWithinDir(realXDG, realDir) {
			return realXDG, nil
		}
	}
	return realDir, nil
}

func pathWithinDir(dir, target string) bool {
	d, t := filepath.Clean(dir), filepath.Clean(target)
	if runtime.GOOS == osWindows || runtime.GOOS == osDarwin {
		d, t = strings.ToLower(d), strings.ToLower(t)
	}
	rel, err := filepath.Rel(d, t)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

// Snapshot holds a validated Settings + Models pair and reloads atomically so a
// failing reload leaves the last known-good configuration intact (REQ-SEC-037).
type Snapshot struct {
	Settings Settings
	Models   Models
}

// LoadSnapshot loads and validates both config.toml and models.toml.
func LoadSnapshot(logger *slog.Logger, settingsPath, modelsPath string) (Snapshot, error) {
	settings, err := LoadSettings(logger, settingsPath)
	if err != nil {
		return Snapshot{}, err
	}
	models, err := LoadModels(modelsPath)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Settings: settings, Models: models}, nil
}

// Reload validates both files before replacing s; on any error s is left unchanged.
func (s *Snapshot) Reload(logger *slog.Logger, settingsPath, modelsPath string) error {
	next, err := LoadSnapshot(logger, settingsPath, modelsPath)
	if err != nil {
		return err
	}
	*s = next
	return nil
}
