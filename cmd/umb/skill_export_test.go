package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	builtinskills "github.com/ecrespo/umbral/assets/skills"
	"github.com/ecrespo/umbral/internal/context/adapters/skills"
)

func TestUmbSkillExportBuiltinsAndSlashSkill_REQ_SKL_009(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "exported-skills")

	var out, errBuf bytes.Buffer
	code := run([]string{"skill", "export-builtins", dest}, &out, &errBuf)
	if code != exitOK {
		t.Fatalf("export-builtins exit=%d stderr=%q", code, errBuf.String())
	}
	for _, name := range builtinskills.Names {
		b, err := skills.ReadBundle(filepath.Join(dest, name))
		if err != nil {
			t.Fatalf("exported skill %q failed ReadBundle: %v", name, err)
		}
		if b.Name != name {
			t.Errorf("exported skill name = %q, want %q", b.Name, name)
		}
	}

	// Second export without --force must fail cleanly rather than overwrite.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"skill", "export-builtins", dest}, &out, &errBuf); code == exitOK {
		t.Fatalf("expected non-zero exit when overwriting without --force, stdout=%q", out.String())
	}

	// With --force --json succeeds and prints structured JSON listing exported skills.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"skill", "export-builtins", dest, "--force", "--json"}, &out, &errBuf); code != exitOK {
		t.Fatalf("export-builtins --force --json exit=%d stderr=%q", code, errBuf.String())
	}
	var res struct {
		Destination string   `json:"destination"`
		Skills      []string `json:"skills"`
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal json: %v (raw=%q)", err, out.String())
	}
	if res.Destination != dest || len(res.Skills) != len(builtinskills.Names) {
		t.Fatalf("unexpected export json: %+v", res)
	}
	if !strings.Contains(out.String(), "umbral-core-guide") {
		t.Fatalf("missing umbral-core-guide in json output: %s", out.String())
	}
}
