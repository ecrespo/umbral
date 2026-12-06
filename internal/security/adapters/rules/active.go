package rules

import (
	"sync"

	"github.com/ecrespo/umbral/internal/security/domain"
)

// Active is the rule set in force: a base — the built-in rules, or a verified bundle — with
// the local overrides always added on top, never removing a base rule (REQ-SEC-010,
// REQ-SEC-011: a bundle never overrides the local directory). The agent runtime,
// policy.explain and every redaction read it, so all three apply the same rules.
type Active struct {
	mu      sync.RWMutex
	local   domain.RuleSet
	current domain.RuleSet
	// protected are the directories a write into asks in every mode: Umbral's configuration,
	// which holds the overrides (T-HRD-27).
	protected []string
}

// NewActive starts from the built-in rules with the given local overrides added, and makes a
// write into any of protected ask in every mode.
func NewActive(local domain.RuleSet, protected ...string) *Active {
	return &Active{local: local, current: domain.Layer(domain.BuiltinRules(), local), protected: protected}
}

// HasLocal reports whether the override directory contributed any rule (`rules.status`'s
// `local_override`).
func (a *Active) HasLocal() bool {
	return len(a.local.Redaction)+len(a.local.Destructive) > 0
}

// SetBase replaces the base — a verified bundle replaces the built-in rules whole, so a name it
// leaves out is gone — keeping the local overrides added on top (DD-016).
func (a *Active) SetBase(base domain.RuleSet) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.current = domain.Layer(base, a.local)
}

// Rules is the set in force.
func (a *Active) Rules() domain.RuleSet {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.current
}

// AddProtected appends additional protected directories at runtime (e.g. once the final
// database path is resolved after -db or -takeover, REQ-SEC-025).
func (a *Active) AddProtected(dirs ...string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, d := range dirs {
		if d == "" {
			continue
		}
		dup := false
		for _, existing := range a.protected {
			if existing == d {
				dup = true
				break
			}
		}
		if !dup {
			a.protected = append(a.protected, d)
		}
	}
}

// Policy is the engine over the destructive patterns in force, with the protected directories.
func (a *Active) Policy() domain.Policy {
	a.mu.RLock()
	rules := a.current
	protected := append([]string(nil), a.protected...)
	a.mu.RUnlock()
	p := rules.Policy()
	p.ProtectedWrites = protected
	return p
}

// Redact applies the redaction rules in force and the entropy detector.
func (a *Active) Redact(text string) domain.Redaction { return a.Rules().Redactor().Redact(text) }
