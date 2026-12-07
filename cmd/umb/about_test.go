package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/appinfo"
)

func TestUmbAboutCommand_REQ_CLI_011(t *testing.T) {
	t.Run("human text output", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := run([]string{"about"}, &out, &errBuf)
		if code != exitOK {
			t.Fatalf("umb about exit=%d, stderr=%q", code, errBuf.String())
		}
		got := out.String()
		for _, want := range []string{
			"Umbral",
			"Copyright © 2026 Ernesto Crespo",
			"Apache-2.0",
			"Ernesto Crespo",
			"ecrespo@gmail.com",
			"https://github.com/ecrespo/umbral",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("umb about missing %q:\n%s", want, got)
			}
		}
	})

	t.Run("json output", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := run([]string{"about", "--json"}, &out, &errBuf)
		if code != exitOK {
			t.Fatalf("umb about --json exit=%d, stderr=%q", code, errBuf.String())
		}
		var info appinfo.Info
		if err := json.Unmarshal(out.Bytes(), &info); err != nil {
			t.Fatalf("unmarshal json: %v (raw: %q)", err, out.String())
		}
		if info.Name != "Umbral" || info.License != "Apache-2.0" || info.Developer != "Ernesto Crespo" || info.ContactEmail != "ecrespo@gmail.com" {
			t.Fatalf("unexpected info: %+v", info)
		}
	})

	t.Run("version command stays single-line bare version", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := run([]string{"version"}, &out, &errBuf)
		if code != exitOK {
			t.Fatalf("umb version exit=%d, stderr=%q", code, errBuf.String())
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if len(lines) != 1 || lines[0] == "" {
			t.Fatalf("umb version output changed contract: %q", out.String())
		}
	})
}
