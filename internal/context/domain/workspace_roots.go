package domain

import "sort"

// WorkspaceRoot summarizes one folder/repository attached to a thread's workspace
// (REQ-CTX-006).
type WorkspaceRoot struct {
	Label         string
	Path          string
	WriteApproved bool
	Branch        string
	Dirty         bool
	Ecosystems    []string
}

const ecoJava = "java"

var ecosystemMarkers = map[string]string{
	"go.mod":           "go",
	"package.json":     "node",
	"pyproject.toml":   "python",
	"requirements.txt": "python",
	"Cargo.toml":       "rust",
	"pom.xml":          ecoJava,
	"build.gradle":     ecoJava,
	"build.gradle.kts": ecoJava,
	"Gemfile":          "ruby",
	"composer.json":    "php",
	"Makefile":         "make",
}

// DetectEcosystems identifies package/build ecosystems from a folder's top-level file names,
// returning a sorted, deduplicated slice.
func DetectEcosystems(entries []string) []string {
	seen := make(map[string]struct{}, len(entries))
	out := make([]string, 0, 4)
	for _, name := range entries {
		eco, ok := ecosystemMarkers[name]
		if !ok {
			continue
		}
		if _, dup := seen[eco]; dup {
			continue
		}
		seen[eco] = struct{}{}
		out = append(out, eco)
	}
	sort.Strings(out)
	return out
}
