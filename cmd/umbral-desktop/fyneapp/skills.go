package fyneapp

import (
	"errors"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

// SkillsView renders the Skills management tab in the Fyne desktop shell: list installed
// skills, toggle enable/disable, inspect local skill manifests before digest-pinned install,
// and remove skills (REQ-SKL-001, parity with TUI `alt+e`).
type SkillsView struct {
	bridge BridgeClient
	status *StatusBar

	root      *fyne.Container
	listBox   *fyne.Container
	reviewBox *fyne.Container
	pathEntry *widget.Entry

	skills    []desktop.SkillView
	inspected *desktop.SkillManifestView
	inspPath  string
}

// NewSkillsView builds a SkillsView backed by bridge.
func NewSkillsView(bridge BridgeClient, status *StatusBar) *SkillsView {
	v := &SkillsView{
		bridge:    bridge,
		status:    status,
		listBox:   container.NewVBox(),
		reviewBox: container.NewVBox(),
		pathEntry: widget.NewEntry(),
	}
	v.pathEntry.SetPlaceHolder("/path/to/skill or SKILL.md")

	inspectBtn := widget.NewButton("Inspect", func() {
		_ = v.Inspect(v.pathEntry.Text)
	})
	installBar := container.NewBorder(nil, nil, nil, inspectBtn, v.pathEntry)

	header := container.NewVBox(
		container.NewBorder(
			nil, nil,
			widget.NewLabelWithStyle("Skills", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			widget.NewButton("Refresh", func() { _ = v.Refresh() }),
		),
		installBar,
		v.reviewBox,
		widget.NewSeparator(),
	)
	v.root = container.NewBorder(header, nil, nil, nil, container.NewVScroll(v.listBox))
	return v
}

// Object returns the root canvas object for the Skills tab.
func (v *SkillsView) Object() fyne.CanvasObject { return v.root }

// Skills returns the most recently fetched list of installed skills.
func (v *SkillsView) Skills() []desktop.SkillView {
	out := make([]desktop.SkillView, len(v.skills))
	copy(out, v.skills)
	return out
}

// InspectedManifest returns the currently inspected skill manifest awaiting confirmation, or nil.
func (v *SkillsView) InspectedManifest() *desktop.SkillManifestView {
	if v.inspected == nil {
		return nil
	}
	cp := *v.inspected
	return &cp
}

// Refresh loads `skill.list` and redraws the list of installed skills.
func (v *SkillsView) Refresh() error {
	if v.bridge == nil {
		return nil
	}
	items, err := v.bridge.Skills()
	if err != nil {
		if v.status != nil {
			v.status.SetStatus("skills list failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}
	v.skills = items
	v.listBox.Objects = nil
	if len(items) == 0 {
		v.listBox.Add(widget.NewLabel("No skills installed."))
	} else {
		for _, sk := range items {
			v.listBox.Add(v.buildSkillRow(sk))
		}
	}
	v.listBox.Refresh()
	return nil
}

func (v *SkillsView) buildSkillRow(sk desktop.SkillView) fyne.CanvasObject {
	name := sk.Name
	badge := "[off]"
	toggleLabel := "Enable"
	if sk.Enabled {
		badge = "[on]"
		toggleLabel = "Disable"
	}
	title := fmt.Sprintf("%s %s", badge, SanitizeLine(sk.Name, 0))
	if sk.Origin == "builtin" {
		title += " [builtin]"
	}
	if sk.Version != "" {
		title += " v" + SanitizeLine(sk.Version, 0)
	}
	titleLbl := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	titleLbl.Wrapping = fyne.TextWrapWord

	toggleBtn := widget.NewButton(toggleLabel, func() {
		_ = v.SetEnabled(name, !sk.Enabled)
	})
	var actions fyne.CanvasObject
	if sk.Origin == "builtin" {
		actions = container.NewHBox(toggleBtn)
	} else {
		removeBtn := widget.NewButton("Remove", func() {
			_ = v.Remove(name)
		})
		actions = container.NewHBox(toggleBtn, removeBtn)
	}

	row := container.NewVBox(container.NewBorder(nil, nil, nil, actions, titleLbl))
	if sk.Description != "" {
		descLbl := widget.NewLabel(SanitizeLine(sk.Description, 180))
		descLbl.Wrapping = fyne.TextWrapWord
		row.Add(descLbl)
	}
	row.Add(widget.NewSeparator())
	return row
}

// Inspect calls `skill.inspect` on path and renders the manifest + SHA-256 digest before install.
func (v *SkillsView) Inspect(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("skill path is required")
	}
	if v.bridge == nil {
		return nil
	}
	man, err := v.bridge.InspectSkill(path)
	if err != nil {
		v.inspected = nil
		v.inspPath = ""
		v.reviewBox.Objects = []fyne.CanvasObject{widget.NewLabel("Inspect failed: " + SanitizeLine(err.Error(), 120))}
		v.reviewBox.Refresh()
		if v.status != nil {
			v.status.SetStatus("skill inspect failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}
	v.inspected = &man
	v.inspPath = path

	summary := fmt.Sprintf("Inspect: %s (%d files, %d bytes) · %s",
		SanitizeLine(man.Name, 0), len(man.Files), man.SizeBytes, SanitizeLine(man.SHA256, 0))
	summaryLbl := widget.NewLabel(summary)
	summaryLbl.Wrapping = fyne.TextWrapWord

	installBtn := widget.NewButton("Install (pinned)", func() {
		_ = v.ConfirmInstall(false)
	})
	installBtn.Importance = widget.HighImportance
	cancelBtn := widget.NewButton("Cancel", func() {
		v.clearInspect()
	})
	v.reviewBox.Objects = []fyne.CanvasObject{summaryLbl, container.NewHBox(installBtn, cancelBtn)}
	v.reviewBox.Refresh()
	return nil
}

// ConfirmInstall installs the previously inspected skill pinned to its exact SHA-256 digest.
func (v *SkillsView) ConfirmInstall(replace bool) error {
	if v.inspected == nil || v.inspPath == "" {
		return errors.New("inspect a skill before installing")
	}
	if v.bridge == nil {
		return nil
	}
	path, digest, name := v.inspPath, v.inspected.SHA256, v.inspected.Name
	if err := v.bridge.InstallSkill(path, digest, replace); err != nil {
		if v.status != nil {
			v.status.SetStatus("skill install failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}
	v.clearInspect()
	v.pathEntry.SetText("")
	if v.status != nil {
		v.status.SetStatus("installed skill " + SanitizeLine(name, 0))
	}
	return v.Refresh()
}

// SetEnabled toggles an installed skill's enabled state.
func (v *SkillsView) SetEnabled(name string, enabled bool) error {
	if v.bridge == nil {
		return nil
	}
	if err := v.bridge.SetSkillEnabled(name, enabled); err != nil {
		if v.status != nil {
			v.status.SetStatus("skill toggle failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}
	return v.Refresh()
}

// Remove uninstalls a skill by name.
func (v *SkillsView) Remove(name string) error {
	if v.bridge == nil {
		return nil
	}
	if err := v.bridge.RemoveSkill(name); err != nil {
		if v.status != nil {
			v.status.SetStatus("skill remove failed: " + SanitizeLine(err.Error(), 120))
		}
		return err
	}
	if v.status != nil {
		v.status.SetStatus("removed skill " + SanitizeLine(name, 0))
	}
	return v.Refresh()
}

func (v *SkillsView) clearInspect() {
	v.inspected = nil
	v.inspPath = ""
	v.reviewBox.Objects = nil
	v.reviewBox.Refresh()
}
