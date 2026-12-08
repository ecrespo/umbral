//go:build !windows

package winjob

import (
	"errors"

	"github.com/ecrespo/umbral/internal/sandbox/domain"
)

func probe(_ string) domain.Status {
	return domain.Status{State: domain.StateUnavailable, Reason: domain.ReasonUnsupportedOS}
}

// Exec is only supported on Windows.
func Exec(_ string, _ []string) error {
	return errors.New("sandbox: winjob is only supported on Windows")
}
