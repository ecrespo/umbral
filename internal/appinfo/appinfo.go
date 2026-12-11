// Package appinfo provides the canonical application metadata for Umbral across
// umbrald, umb, umbral-code, and umbral-desktop (DD-029, DD-034). It imports only the
// Go standard library so every client and packaging check shares one source of
// truth without violating Art. 3 architecture boundaries.
package appinfo

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

// Canonical product identity, licensing, copyright, and contact metadata.
const (
	Name          = "Umbral"
	AppID         = "io.github.ecrespo.Umbral"
	Tagline       = "Local-first agentic terminal in Go"
	Copyright     = "Copyright © 2026 Ernesto Crespo"
	License       = "Apache-2.0"
	LicenseName   = "Apache License, Version 2.0"
	LicenseURL    = "https://www.apache.org/licenses/LICENSE-2.0"
	Developer     = "Ernesto Crespo"
	ContactEmail  = "ecrespo@gmail.com"
	RepositoryURL = "https://github.com/ecrespo/umbral"
	IssuesURL     = "https://github.com/ecrespo/umbral/issues"
	devVersion    = "0.0.0-dev"
)

// Info describes the running Umbral binary and project metadata.
type Info struct {
	Name          string `json:"name"`
	AppID         string `json:"app_id"`
	Tagline       string `json:"tagline"`
	Version       string `json:"version"`
	Commit        string `json:"commit,omitempty"`
	GoVersion     string `json:"go_version"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	Copyright     string `json:"copyright"`
	License       string `json:"license"`
	LicenseName   string `json:"license_name"`
	LicenseURL    string `json:"license_url"`
	Developer     string `json:"developer"`
	ContactEmail  string `json:"contact_email"`
	RepositoryURL string `json:"repository_url"`
	IssuesURL     string `json:"issues_url"`
}

// Current returns the populated Info for the running binary given its
// build-time stamped version string (e.g. from -ldflags "-X main.version=…").
func Current(stampedVersion string) Info {
	return Info{
		Name:          Name,
		AppID:         AppID,
		Tagline:       Tagline,
		Version:       ResolveVersion(stampedVersion),
		Commit:        Commit(),
		GoVersion:     runtime.Version(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		Copyright:     Copyright,
		License:       License,
		LicenseName:   LicenseName,
		LicenseURL:    LicenseURL,
		Developer:     Developer,
		ContactEmail:  ContactEmail,
		RepositoryURL: RepositoryURL,
		IssuesURL:     IssuesURL,
	}
}

// ResolveVersion returns stamped when set to a release/custom version, or
// appends the short VCS commit from Go build info to 0.0.0-dev when available.
func ResolveVersion(stamped string) string {
	v := strings.TrimSpace(stamped)
	if v != "" && v != devVersion {
		return v
	}
	if rev := Commit(); rev != "" {
		return devVersion + "+" + rev
	}
	return devVersion
}

// Commit returns the short VCS revision (with "-dirty" when modified) embedded
// by the Go toolchain, or "" when unavailable.
func Commit() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	var rev string
	var dirty bool
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return ""
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		rev += "-dirty"
	}
	return rev
}

// FormatText formats Info as a clean human-readable multi-line summary.
func (i Info) FormatText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", i.Name, i.Version)
	fmt.Fprintf(&b, "%s\n\n", i.Tagline)
	fmt.Fprintf(&b, "Copyright:  %s\n", i.Copyright)
	fmt.Fprintf(&b, "License:    %s (%s)\n", i.License, i.LicenseURL)
	fmt.Fprintf(&b, "Developer:  %s\n", i.Developer)
	fmt.Fprintf(&b, "Contact:    %s\n", i.ContactEmail)
	fmt.Fprintf(&b, "Repository: %s\n", i.RepositoryURL)
	fmt.Fprintf(&b, "Issues:     %s\n", i.IssuesURL)
	if i.Commit != "" {
		fmt.Fprintf(&b, "Commit:     %s\n", i.Commit)
	}
	fmt.Fprintf(&b, "Runtime:    %s (%s/%s)\n", i.GoVersion, i.OS, i.Arch)
	return b.String()
}

// DiagnosticsText returns a compact clipboard-friendly diagnostic block for bug reports.
func (i Info) DiagnosticsText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s", i.Name, i.Version)
	if i.Commit != "" && !strings.Contains(i.Version, i.Commit) {
		fmt.Fprintf(&b, " (%s)", i.Commit)
	}
	fmt.Fprintf(&b, "\nPlatform: %s/%s · %s\nLicense: %s · %s\nRepository: %s\nContact: %s",
		i.OS, i.Arch, i.GoVersion, i.License, i.Copyright, i.RepositoryURL, i.ContactEmail)
	return b.String()
}
