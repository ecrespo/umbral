package daemon

import (
	"context"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

type wireSSHHost struct {
	ID                   string `json:"id"`
	Name                 string `json:"name"`
	Hostname             string `json:"hostname"`
	Port                 int    `json:"port"`
	Username             string `json:"username"`
	IdentityFile         string `json:"identity_file"`
	RemoteCWD            string `json:"remote_cwd"`
	Mode                 string `json:"mode"`
	KnownHostFingerprint string `json:"known_host_fingerprint"`
	Source               string `json:"source"`
	State                string `json:"state"`
}

func toPortSSHHost(h wireSSHHost) ports.SSHHost {
	return ports.SSHHost{
		ID:                   h.ID,
		Name:                 h.Name,
		Hostname:             h.Hostname,
		Port:                 h.Port,
		Username:             h.Username,
		IdentityFile:         h.IdentityFile,
		RemoteCWD:            h.RemoteCWD,
		Mode:                 h.Mode,
		KnownHostFingerprint: h.KnownHostFingerprint,
		Source:               h.Source,
		State:                h.State,
	}
}

// SSHHostList lists saved direct SSH hosts (`ssh.host.list`).
func (d *Daemon) SSHHostList(ctx context.Context) ([]ports.SSHHost, error) {
	var out struct {
		Hosts []wireSSHHost `json:"hosts"`
	}
	if err := d.current().Call(ctx, "ssh.host.list", map[string]any{}, &out); err != nil {
		return nil, notImplementedIsEmpty(err)
	}
	res := make([]ports.SSHHost, 0, len(out.Hosts))
	for _, h := range out.Hosts {
		res = append(res, toPortSSHHost(h))
	}
	return res, nil
}

// SSHHostDiscover reads candidate hosts from ~/.ssh/config (`ssh.host.discover`).
func (d *Daemon) SSHHostDiscover(ctx context.Context) ([]ports.SSHHost, error) {
	var out struct {
		Hosts []wireSSHHost `json:"hosts"`
	}
	if err := d.current().Call(ctx, "ssh.host.discover", map[string]any{}, &out); err != nil {
		return nil, notImplementedIsEmpty(err)
	}
	res := make([]ports.SSHHost, 0, len(out.Hosts))
	for _, h := range out.Hosts {
		res = append(res, toPortSSHHost(h))
	}
	return res, nil
}

// SSHHostAdd adds a direct SSH host (`ssh.host.add`).
func (d *Daemon) SSHHostAdd(ctx context.Context, host ports.SSHHost) (ports.SSHHost, error) {
	var out struct {
		Host wireSSHHost `json:"host"`
	}
	params := map[string]any{
		fieldName:       host.Name,
		"hostname":      host.Hostname,
		"port":          host.Port,
		"username":      host.Username,
		"identity_file": host.IdentityFile,
		"remote_cwd":    host.RemoteCWD,
		"mode":          host.Mode,
	}
	if err := d.current().Call(ctx, "ssh.host.add", params, &out); err != nil {
		return ports.SSHHost{}, err
	}
	return toPortSSHHost(out.Host), nil
}

// SSHHostTest tests connectivity and host-key trust for an SSH host (`ssh.host.test`).
func (d *Daemon) SSHHostTest(ctx context.Context, name string) (ports.SSHTestResult, error) {
	var out struct {
		Name            string `json:"name"`
		OK              bool   `json:"ok"`
		Fingerprint     string `json:"fingerprint"`
		UnknownHostKey  bool   `json:"unknown_host_key"`
		HostKeyMismatch bool   `json:"host_key_mismatch"`
		Message         string `json:"message"`
	}
	if err := d.current().Call(ctx, "ssh.host.test", map[string]any{fieldName: name}, &out); err != nil {
		return ports.SSHTestResult{}, err
	}
	return ports.SSHTestResult{
		Name:            out.Name,
		OK:              out.OK,
		Fingerprint:     out.Fingerprint,
		UnknownHostKey:  out.UnknownHostKey,
		HostKeyMismatch: out.HostKeyMismatch,
		Message:         out.Message,
	}, nil
}

// SSHHostTrustFingerprint records a user-confirmed SHA-256 host key (`ssh.host.trust_fingerprint`).
func (d *Daemon) SSHHostTrustFingerprint(ctx context.Context, name, fingerprint string) (ports.SSHHost, error) {
	var out struct {
		Host wireSSHHost `json:"host"`
	}
	if err := d.current().Call(ctx, "ssh.host.trust_fingerprint", map[string]any{
		fieldName:     name,
		"fingerprint": fingerprint,
	}, &out); err != nil {
		return ports.SSHHost{}, err
	}
	return toPortSSHHost(out.Host), nil
}
