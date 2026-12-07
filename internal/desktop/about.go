package desktop

import "github.com/ecrespo/umbral/internal/appinfo"

// AboutInfo exposes canonical application metadata to `cmd/umbral-desktop`
// while preserving `scripts/desktop_imports.sh`'s strict module import boundary
// (DD-029, REQ-DSK-010).
type AboutInfo = appinfo.Info

// ResolveVersion resolves the build-time stamped version string with VCS fallback.
func ResolveVersion(stamped string) string {
	return appinfo.ResolveVersion(stamped)
}

// CurrentAboutInfo returns the populated canonical AboutInfo for the desktop binary.
func CurrentAboutInfo(stampedVersion string) AboutInfo {
	return appinfo.Current(stampedVersion)
}
