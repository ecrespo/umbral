package skills

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	builtinskills "github.com/ecrespo/umbral/assets/skills"
	"github.com/ecrespo/umbral/internal/context/domain"
	"github.com/ecrespo/umbral/internal/store"
)

var refPathRe = regexp.MustCompile(`references/[a-zA-Z0-9._-]+\.md`)

// TestEmbeddedUmbralBaseSkillsValidateCleanly_REQ_SKL_010 verifies that every embedded
// first-party Umbral base skill passes ReadBundleFS / BundleBuilder validation and that
// every referenced file exists inside the bundle.
func TestEmbeddedUmbralBaseSkillsValidateCleanly_REQ_SKL_010(t *testing.T) {
	if len(builtinskills.Names) < 5 {
		t.Fatalf("expected at least 5 embedded base skills, got %d", len(builtinskills.Names))
	}
	for _, name := range builtinskills.Names {
		t.Run(name, func(t *testing.T) {
			b, err := ReadBundleFS(builtinskills.FS, name)
			if err != nil {
				t.Fatalf("ReadBundleFS(%q): %v", name, err)
			}
			if b.Name != name {
				t.Fatalf("manifest name = %q, want %q", b.Name, name)
			}
			if b.Description == "" {
				t.Fatalf("skill %q has empty description", name)
			}
			if b.Version == "" {
				t.Fatalf("skill %q has empty version", name)
			}
			if b.SHA256 == "" {
				t.Fatalf("skill %q has empty sha256", name)
			}
			if strings.TrimSpace(b.Body) == "" {
				t.Fatalf("skill %q has empty SKILL.md body", name)
			}
			for _, ref := range refPathRe.FindAllString(b.Body, -1) {
				if _, ok := b.Contents[ref]; !ok {
					t.Errorf("skill %q references %q which is missing from bundle contents", name, ref)
				}
			}
		})
	}
}

// TestBuiltinSkillsOverlayToggleAndTaint_REQ_SKL_008 verifies that embedded built-in skills
// appear alongside user skills without writing copies to disk, persist enable/disable toggles
// across restarts, refuse removal while unshadowed, and report distinct origins ("builtin" vs "user").
func TestBuiltinSkillsOverlayToggleAndTaint_REQ_SKL_008(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	db, err := store.Open(ctx, store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	dir := filepath.Join(tmp, "skills")
	newSvc := func() *Service {
		s, err := New(Config{
			DB:       db,
			Dir:      dir,
			Builtins: builtinskills.FS,
			NewID:    func() string { return store.NewID(store.PrefixSkill) },
		})
		if err != nil {
			t.Fatalf("skills.New: %v", err)
		}
		if err := s.Recover(ctx); err != nil {
			t.Fatalf("skills.Recover: %v", err)
		}
		return s
	}

	svc := newSvc()

	// 1. All embedded skills listed with Origin == "builtin", Enabled == true, zero disk copies.
	list, err := svc.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != len(builtinskills.Names) {
		t.Fatalf("List len = %d, want %d", len(list), len(builtinskills.Names))
	}
	for _, sk := range list {
		if sk.Origin != domain.SkillOriginBuiltin {
			t.Errorf("skill %q origin = %q, want %q", sk.Name, sk.Origin, domain.SkillOriginBuiltin)
		}
		if !sk.Enabled {
			t.Errorf("built-in skill %q should be enabled by default", sk.Name)
		}
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.Name() != ownerMarker {
				t.Errorf("unexpected on-disk entry %q for embedded built-in skills", e.Name())
			}
		}
	}

	// 2. Get with body and ReadSkillWithOrigin on a reference file.
	got, body, err := svc.Get(ctx, "umbral-core-guide", true)
	if err != nil {
		t.Fatalf("Get(umbral-core-guide): %v", err)
	}
	if got.Origin != domain.SkillOriginBuiltin || !strings.Contains(body, "Umbral Core Guide") {
		t.Fatalf("unexpected Get result: origin=%q bodyLen=%d", got.Origin, len(body))
	}
	refBytes, origin, err := svc.ReadSkillWithOrigin(ctx, "umbral-core-guide", "references/cli-cheatsheet.md")
	if err != nil {
		t.Fatalf("ReadSkillWithOrigin: %v", err)
	}
	if origin != domain.SkillOriginBuiltin || !strings.Contains(string(refBytes), "umb about") {
		t.Fatalf("unexpected ReadSkillWithOrigin: origin=%q len=%d", origin, len(refBytes))
	}

	// 3. Remove refuses unshadowed built-in skill.
	if err := svc.Remove(ctx, "umbral-core-guide"); !errors.Is(err, domain.ErrSkillValidation) {
		t.Fatalf("Remove built-in err = %v, want ErrSkillValidation", err)
	}

	// 4. Disable persists across restart + Recover().
	toggled, err := svc.SetEnabled(ctx, "umbral-core-guide", false)
	if err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	if toggled.Enabled || toggled.Origin != domain.SkillOriginBuiltin {
		t.Fatalf("unexpected toggled skill: %+v", toggled)
	}
	svc2 := newSvc()
	reloaded, _, err := svc2.Get(ctx, "umbral-core-guide", false)
	if err != nil {
		t.Fatalf("Get after restart: %v", err)
	}
	if reloaded.Enabled {
		t.Fatal("disabled built-in skill became enabled after restart")
	}
	if _, _, err := svc2.ReadSkillWithOrigin(ctx, "umbral-core-guide", ""); !errors.Is(err, domain.ErrSkillNotFound) {
		t.Fatalf("reading disabled built-in err = %v, want ErrSkillNotFound", err)
	}

	// 5. Installing a user skill returns Origin == "user".
	userDir := filepath.Join(tmp, "user-skill")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "SKILL.md"), []byte("---\nname: custom-helper\ndescription: Custom user skill\n---\nHello user.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	man, err := svc2.Inspect(ctx, userDir)
	if err != nil {
		t.Fatalf("Inspect user skill: %v", err)
	}
	installed, err := svc2.Install(ctx, domain.InstallParams{Path: userDir, ExpectedSHA256: man.SHA256})
	if err != nil {
		t.Fatalf("Install user skill: %v", err)
	}
	if installed.Origin != domain.SkillOriginUser {
		t.Fatalf("user skill origin = %q, want %q", installed.Origin, domain.SkillOriginUser)
	}
	_, userOrigin, err := svc2.ReadSkillWithOrigin(ctx, "custom-helper", "")
	if err != nil {
		t.Fatalf("ReadSkillWithOrigin(custom-helper): %v", err)
	}
	if userOrigin != domain.SkillOriginUser {
		t.Fatalf("userOrigin = %q, want %q", userOrigin, domain.SkillOriginUser)
	}
}
