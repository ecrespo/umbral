package evals

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ecrespo/umbral/internal/evals/domain"
	"github.com/goccy/go-yaml"
)

// DatasetSpec is the declarative YAML/JSON representation of a versioned eval dataset
// checked into evals/datasets/*.yaml (REQ-EVL-001).
type DatasetSpec struct {
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Cases       []domain.Case `json:"cases"`
}

// LoadDatasetFile reads and validates a declarative YAML or JSON eval dataset file.
func LoadDatasetFile(path string) (DatasetSpec, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return DatasetSpec{}, fmt.Errorf("evals: read dataset %s: %w", path, err)
	}
	jsonBytes := raw
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".yaml" || ext == ".yml" {
		jsonBytes, err = yaml.YAMLToJSON(raw)
		if err != nil {
			return DatasetSpec{}, fmt.Errorf("evals: parse yaml dataset %s: %w", path, err)
		}
	}
	var spec DatasetSpec
	if err := json.Unmarshal(jsonBytes, &spec); err != nil {
		return DatasetSpec{}, fmt.Errorf("evals: decode dataset %s: %w", path, err)
	}
	ds := domain.Dataset{Name: spec.Name, Description: spec.Description}
	if err := ds.Validate(); err != nil {
		return DatasetSpec{}, fmt.Errorf("evals: dataset %s: %w", path, err)
	}
	if len(spec.Cases) == 0 {
		return DatasetSpec{}, fmt.Errorf("evals: dataset %s has no cases", path)
	}
	for i, c := range spec.Cases {
		if err := c.Validate(); err != nil {
			return DatasetSpec{}, fmt.Errorf("evals: dataset %s case[%d]: %w", path, i, err)
		}
	}
	return spec, nil
}
