package appinfo

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCurrentPopulatesCanonicalMetadata_REQ_CLI_011(t *testing.T) {
	info := Current("0.1.0-rc.3")
	if info.Name != "Umbral" {
		t.Fatalf("Name = %q, want Umbral", info.Name)
	}
	if info.AppID != "io.github.ecrespo.Umbral" {
		t.Fatalf("AppID = %q, want io.github.ecrespo.Umbral", info.AppID)
	}
	if info.Version != "0.1.0-rc.3" {
		t.Fatalf("Version = %q, want 0.1.0-rc.3", info.Version)
	}
	if info.Copyright != "Copyright © 2026 Ernesto Crespo" {
		t.Fatalf("Copyright = %q", info.Copyright)
	}
	if info.License != "Apache-2.0" {
		t.Fatalf("License = %q, want Apache-2.0", info.License)
	}
	if info.Developer != "Ernesto Crespo" {
		t.Fatalf("Developer = %q, want Ernesto Crespo", info.Developer)
	}
	if info.ContactEmail != "ecrespo@gmail.com" {
		t.Fatalf("ContactEmail = %q, want ecrespo@gmail.com", info.ContactEmail)
	}
	if info.RepositoryURL != "https://github.com/ecrespo/umbral" {
		t.Fatalf("RepositoryURL = %q", info.RepositoryURL)
	}
	if info.GoVersion == "" || info.OS == "" || info.Arch == "" {
		t.Fatalf("runtime fields missing: go=%q os=%q arch=%q", info.GoVersion, info.OS, info.Arch)
	}

	txt := info.FormatText()
	for _, want := range []string{
		"Umbral",
		"0.1.0-rc.3",
		"Copyright © 2026 Ernesto Crespo",
		"Apache-2.0",
		"Ernesto Crespo",
		"ecrespo@gmail.com",
		"https://github.com/ecrespo/umbral",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("FormatText() missing %q:\n%s", want, txt)
		}
	}

	raw, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var decoded Info
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if decoded.License != "Apache-2.0" || decoded.ContactEmail != "ecrespo@gmail.com" {
		t.Fatalf("round-trip mismatch: %+v", decoded)
	}
}

func TestResolveVersionFallback_REQ_CLI_011(t *testing.T) {
	if got := ResolveVersion("1.2.3"); got != "1.2.3" {
		t.Fatalf("ResolveVersion(1.2.3) = %q, want 1.2.3", got)
	}
	if got := ResolveVersion(""); !strings.HasPrefix(got, "0.0.0-dev") {
		t.Fatalf("ResolveVersion(\"\") = %q, want prefix 0.0.0-dev", got)
	}
	if got := ResolveVersion("0.0.0-dev"); !strings.HasPrefix(got, "0.0.0-dev") {
		t.Fatalf("ResolveVersion(0.0.0-dev) = %q, want prefix 0.0.0-dev", got)
	}
}
