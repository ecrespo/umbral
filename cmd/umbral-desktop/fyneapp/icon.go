// Package fyneapp implements the pure-Go Fyne v2 desktop client over internal/desktop.Bridge
// (ADR-0003, REQ-DSK-001, REQ-DSK-004).
package fyneapp

import (
	_ "embed"

	"fyne.io/fyne/v2"
)

//go:embed assets/icon_256.png
var embeddedIconPNG []byte

// AppIcon returns the verified 256px Umbral icon from the branding kit (REQ-PKG-006).
func AppIcon() fyne.Resource {
	return fyne.NewStaticResource("io.github.ecrespo.Umbral.png", embeddedIconPNG)
}
