package fyneapp

import (
	"fmt"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

const executionTargetLocal = "local"

// ExecutionTarget returns the composer's active execution target ("local" or "ssh:<name>").
func (v *ThreadsView) ExecutionTarget() string {
	v.mu.RLock()
	t := v.executionTarget
	v.mu.RUnlock()
	if strings.TrimSpace(t) == "" {
		return executionTargetLocal
	}
	return t
}

// TargetBadge returns "[SSH: <host>]" when targeting a direct SSH host, or "" for local.
func (v *ThreadsView) TargetBadge() string {
	t := v.ExecutionTarget()
	if strings.HasPrefix(t, "ssh:") {
		return fmt.Sprintf("[SSH: %s]", strings.TrimPrefix(t, "ssh:"))
	}
	return ""
}

// SetExecutionTarget switches the active composer target ("local" or "ssh:<name>") and updates
// the Antigravity-style target selector button label (REQ-RMT-008, REQ-DSK-011).
func (v *ThreadsView) SetExecutionTarget(target string) {
	t := strings.TrimSpace(target)
	if t == "" {
		t = executionTargetLocal
	}
	v.mu.Lock()
	v.executionTarget = t
	v.mu.Unlock()
	v.refreshTargetButton()
}

// SwitchExecutionTarget updates the active execution target and, when an open thread targets a
// different host (for example switching from local to ssh:<host> or vice versa), creates and
// opens a new thread bound to that target while carrying over any unsent draft text.
func (v *ThreadsView) SwitchExecutionTarget(target string) error {
	t := strings.TrimSpace(target)
	if t == "" {
		t = executionTargetLocal
	}
	v.SetExecutionTarget(t)

	v.mu.RLock()
	activeID := v.activeThreadID
	activeTarget := strings.TrimSpace(v.activeDetail.ExecutionTarget)
	if activeTarget == "" {
		activeTarget = executionTargetLocal
	}
	v.mu.RUnlock()

	if activeID == "" || activeTarget == t {
		return nil
	}

	carryDraft := v.PromptText()
	if carryDraft != "" {
		v.mu.Lock()
		if v.drafts != nil {
			delete(v.drafts, activeID)
		}
		v.mu.Unlock()
	}
	if err := v.CreateThread("", ""); err != nil {
		return err
	}
	if carryDraft != "" {
		v.SetPromptText(carryDraft)
	}
	if v.status != nil {
		if badge := v.TargetBadge(); badge != "" {
			v.status.SetStatus("Switched to " + badge + " (new thread)")
		} else {
			v.status.SetStatus("Switched to " + v.tr("target.local", "This Computer") + " (new thread)")
		}
	}
	return nil
}

func (v *ThreadsView) refreshTargetButton() {
	v.mu.RLock()
	btn := v.targetBtn
	v.mu.RUnlock()
	if btn == nil {
		return
	}
	label := v.targetButtonLabel()
	fyne.Do(func() {
		btn.SetText(label)
	})
}

func (v *ThreadsView) targetButtonLabel() string {
	if badge := v.TargetBadge(); badge != "" {
		return badge + " ▾"
	}
	return v.tr("target.local", "This Computer") + " ▾"
}

// TargetSelectorOptions returns the top-level Antigravity-style execution target choices
// ("This Computer" and "SSH Host >", omitting Cloud/Remote per DD-032, REQ-DSK-011).
func (v *ThreadsView) TargetSelectorOptions() []string {
	return []string{
		v.tr("target.local", "This Computer"),
		v.tr("target.ssh", "SSH Host") + " >",
	}
}

// RefreshSSHHosts reloads saved SSH hosts and ~/.ssh/config discovered candidates.
func (v *ThreadsView) RefreshSSHHosts() (saved, discovered []desktop.SSHHostView, err error) {
	if v.bridge == nil {
		return nil, nil, nil
	}
	saved, err = v.bridge.SSHHostList()
	if err != nil {
		return nil, nil, err
	}
	discovered, _ = v.bridge.SSHHostDiscover()
	v.mu.Lock()
	v.sshHosts = saved
	v.sshDiscovered = discovered
	v.mu.Unlock()
	return saved, discovered, nil
}

// AddSSHHost adds a direct SSH host through the daemon bridge.
func (v *ThreadsView) AddSSHHost(p desktop.SSHHostAddParams) (desktop.SSHHostView, error) {
	if v.bridge == nil {
		return desktop.SSHHostView{}, fmt.Errorf("bridge unavailable")
	}
	host, err := v.bridge.SSHHostAdd(p)
	if err != nil {
		return desktop.SSHHostView{}, err
	}
	_, _, _ = v.RefreshSSHHosts()
	return host, nil
}

// TestSSHHost tests an SSH host and surfaces SHA-256 TOFU fingerprint prompts if unknown.
func (v *ThreadsView) TestSSHHost(name string) (desktop.SSHHostTestView, error) {
	if v.bridge == nil {
		return desktop.SSHHostTestView{}, fmt.Errorf("bridge unavailable")
	}
	return v.bridge.SSHHostTest(name)
}

// TrustSSHHostFingerprint confirms a SHA-256 host key fingerprint via explicit user TOFU action.
func (v *ThreadsView) TrustSSHHostFingerprint(name, fingerprint string) (desktop.SSHHostView, error) {
	if v.bridge == nil {
		return desktop.SSHHostView{}, fmt.Errorf("bridge unavailable")
	}
	h, err := v.bridge.SSHHostTrustFingerprint(name, fingerprint)
	if err != nil {
		return desktop.SSHHostView{}, err
	}
	_, _, _ = v.RefreshSSHHosts()
	return h, nil
}

func (v *ThreadsView) showTargetSelectorDialog() {
	v.mu.RLock()
	win := v.win
	v.mu.RUnlock()
	if win == nil {
		return
	}
	saved, discovered, _ := v.RefreshSSHHosts()

	var dlg dialog.Dialog
	dismiss := func() {
		if dlg != nil {
			dlg.Hide()
		}
	}
	body := v.BuildTargetSelectorBody(dismiss, saved, discovered)
	dlg = dialog.NewCustom(v.tr("target.title", "Execution Target"), v.tr("about.close", "Close"), body, win)
	dlg.Resize(fyne.NewSize(560, 460))
	dlg.Show()
}

// BuildTargetSelectorBody constructs the Execution Target dialog body with local target
// selection, quick local Folder/Files/Images context pickers, and a properly bounded
// scrollable SSH hosts list (REQ-DSK-009, REQ-DSK-011).
func (v *ThreadsView) BuildTargetSelectorBody(
	onDismiss func(), saved, discovered []desktop.SSHHostView,
) fyne.CanvasObject {
	dismiss := func() {
		if onDismiss != nil {
			onDismiss()
		}
	}
	v.mu.RLock()
	win := v.win
	v.mu.RUnlock()

	localTitle := v.tr("target.local", "This Computer")
	localDesc := v.tr("target.local_desc", "Runs on this machine")
	localBtn := widget.NewButton(localTitle+" — "+localDesc, func() {
		dismiss()
		_ = v.SwitchExecutionTarget(executionTargetLocal)
	})
	if v.ExecutionTarget() == executionTargetLocal {
		localBtn.Importance = widget.HighImportance
	}

	localCtxLabel := widget.NewLabel(v.tr("target.local_context", "Attach local context on this computer:"))
	folderBtn := widget.NewButton("📁 "+v.tr("context.folder", "Folder (Repository)"), func() {
		v.SetExecutionTarget(executionTargetLocal)
		dismiss()
		v.openFolderPicker()
	})
	fileBtn := widget.NewButton("📄 "+v.tr("context.files", "Files"), func() {
		v.SetExecutionTarget(executionTargetLocal)
		dismiss()
		v.openFilePicker(ctxKindFile)
	})
	imageBtn := widget.NewButton("🖼 "+v.tr("context.images", "Images"), func() {
		v.SetExecutionTarget(executionTargetLocal)
		dismiss()
		v.openFilePicker(ctxKindImage)
	})
	localCtxRow := container.NewGridWithColumns(3, folderBtn, fileBtn, imageBtn)

	sshHeader := widget.NewLabelWithStyle(
		v.tr("target.ssh", "SSH Host")+" > — "+v.tr("target.ssh_desc", "Run terminal & agent on a remote SSH server"),
		fyne.TextAlignLeading, fyne.TextStyle{Bold: true},
	)

	listBox := container.NewVBox()
	if len(saved) > 0 {
		listBox.Add(widget.NewLabel(v.tr("target.saved", "Saved SSH Hosts")))
		for _, h := range saved {
			host := h
			label := fmt.Sprintf("%s (%s:%d · %s)", host.Name, host.Hostname, host.Port, host.State)
			selectBtn := widget.NewButton("Select", func() {
				dismiss()
				_ = v.SwitchExecutionTarget("ssh:" + host.Name)
			})
			testBtn := widget.NewButton("Test", func() {
				if win == nil {
					return
				}
				res, err := v.TestSSHHost(host.Name)
				if err != nil {
					dialog.ShowError(err, win)
					return
				}
				if res.UnknownHostKey && res.Fingerprint != "" {
					v.showTOFUConfirmDialog(win, host.Name, res.Fingerprint)
					return
				}
				if !res.OK {
					dialog.ShowError(fmt.Errorf("%s", res.Message), win)
					return
				}
				dialog.ShowInformation(host.Name, res.Message, win)
			})
			rmBtn := widget.NewButton("✕", func() {
				if v.bridge != nil {
					_, _ = v.bridge.SSHHostRemove(host.Name)
					if v.ExecutionTarget() == "ssh:"+host.Name {
						v.SetExecutionTarget(executionTargetLocal)
					}
					dismiss()
					v.showTargetSelectorDialog()
				}
			})
			listBox.Add(container.NewBorder(nil, nil, nil, container.NewHBox(selectBtn, testBtn, rmBtn), widget.NewLabel(label)))
		}
	}

	var onlyDiscovered []desktop.SSHHostView
	for _, d := range discovered {
		if d.Source == "ssh_config" {
			onlyDiscovered = append(onlyDiscovered, d)
		}
	}
	if len(onlyDiscovered) > 0 {
		if len(saved) > 0 {
			listBox.Add(widget.NewSeparator())
		}
		listBox.Add(widget.NewLabel(v.tr("target.discovered", "Discovered in ~/.ssh/config")))
		for _, d := range onlyDiscovered {
			cand := d
			impBtn := widget.NewButton(fmt.Sprintf("Import %s (%s:%d)", cand.Name, cand.Hostname, cand.Port), func() {
				if _, err := v.AddSSHHost(desktop.SSHHostAddParams{
					Name:         cand.Name,
					Hostname:     cand.Hostname,
					Port:         cand.Port,
					Username:     cand.Username,
					IdentityFile: cand.IdentityFile,
					Mode:         "direct",
				}); err != nil {
					if win != nil {
						dialog.ShowError(err, win)
					}
					return
				}
				dismiss()
				_ = v.SwitchExecutionTarget("ssh:" + cand.Name)
			})
			listBox.Add(impBtn)
		}
	}

	addBtn := widget.NewButton(v.tr("target.add_ssh", "+ Add SSH Host…"), func() {
		dismiss()
		if win != nil {
			v.showAddSSHHostDialog(win)
		}
	})

	topSection := container.NewVBox(
		localBtn,
		localCtxLabel,
		localCtxRow,
		widget.NewSeparator(),
		sshHeader,
	)
	return container.NewBorder(topSection, addBtn, nil, nil, container.NewVScroll(listBox))
}

func (v *ThreadsView) showAddSSHHostDialog(win fyne.Window) {
	nameEntry := widget.NewEntry()
	nameEntry.SetPlaceHolder("prod-api")
	hostEntry := widget.NewEntry()
	hostEntry.SetPlaceHolder("10.0.1.5 or api.example.com")
	portEntry := widget.NewEntry()
	portEntry.SetText("22")
	userEntry := widget.NewEntry()
	userEntry.SetPlaceHolder("deploy")
	cwdEntry := widget.NewEntry()
	cwdEntry.SetPlaceHolder("/srv/app")
	idEntry := widget.NewEntry()
	idEntry.SetPlaceHolder("~/.ssh/id_ed25519 (optional; uses ssh-agent)")

	items := []*widget.FormItem{
		widget.NewFormItem("Alias", nameEntry),
		widget.NewFormItem("Hostname", hostEntry),
		widget.NewFormItem("Port", portEntry),
		widget.NewFormItem("Username", userEntry),
		widget.NewFormItem("Remote CWD", cwdEntry),
		widget.NewFormItem("Identity File", idEntry),
	}
	dlg := dialog.NewForm(v.tr("target.add_ssh", "+ Add SSH Host…"), "Save", "Cancel", items, func(ok bool) {
		if !ok {
			return
		}
		port := 22
		if p, err := strconv.Atoi(strings.TrimSpace(portEntry.Text)); err == nil && p > 0 {
			port = p
		}
		h, err := v.AddSSHHost(desktop.SSHHostAddParams{
			Name:         strings.TrimSpace(nameEntry.Text),
			Hostname:     strings.TrimSpace(hostEntry.Text),
			Port:         port,
			Username:     strings.TrimSpace(userEntry.Text),
			RemoteCWD:    strings.TrimSpace(cwdEntry.Text),
			IdentityFile: strings.TrimSpace(idEntry.Text),
			Mode:         "direct",
		})
		if err != nil {
			dialog.ShowError(err, win)
			return
		}
		_ = v.SwitchExecutionTarget("ssh:" + h.Name)
	}, win)
	dlg.Resize(fyne.NewSize(460, 340))
	dlg.Show()
}

func (v *ThreadsView) showTOFUConfirmDialog(win fyne.Window, hostName, fingerprint string) {
	msg := fmt.Sprintf("Host %q presented an unknown SSH host key:\n\n%s\n\nVerify this SHA-256 fingerprint out-of-band before trusting.", hostName, fingerprint)
	dialog.ShowConfirm(v.tr("target.tofu_title", "Verify SSH Host Key (TOFU)"), msg, func(ok bool) {
		if !ok {
			return
		}
		if _, err := v.TrustSSHHostFingerprint(hostName, fingerprint); err != nil {
			dialog.ShowError(err, win)
			return
		}
		_ = v.SwitchExecutionTarget("ssh:" + hostName)
	}, win)
}

func (v *ThreadsView) remoteCWDForTarget(target string) string {
	if !strings.HasPrefix(target, "ssh:") {
		return ""
	}
	name := strings.TrimPrefix(target, "ssh:")
	v.mu.RLock()
	defer v.mu.RUnlock()
	for _, h := range v.sshHosts {
		if h.Name == name && strings.TrimSpace(h.RemoteCWD) != "" {
			return h.RemoteCWD
		}
	}
	return "/"
}
