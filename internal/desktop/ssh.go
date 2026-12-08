package desktop

import "context"

// SSHHostView is the typed desktop view of one direct SSH host (`ssh.host.*`, DD-032).
type SSHHostView struct {
	ID                   string `json:"id,omitempty"`
	Name                 string `json:"name"`
	Hostname             string `json:"hostname"`
	Port                 int    `json:"port"`
	Username             string `json:"username,omitempty"`
	IdentityFile         string `json:"identity_file,omitempty"`
	RemoteCWD            string `json:"remote_cwd,omitempty"`
	Mode                 string `json:"mode"`
	KnownHostFingerprint string `json:"known_host_fingerprint,omitempty"`
	Source               string `json:"source,omitempty"`
	State                string `json:"state,omitempty"`
}

// SSHHostAddParams carries user input for `ssh.host.add`.
type SSHHostAddParams struct {
	Name         string `json:"name"`
	Hostname     string `json:"hostname"`
	Port         int    `json:"port,omitempty"`
	Username     string `json:"username,omitempty"`
	IdentityFile string `json:"identity_file,omitempty"`
	RemoteCWD    string `json:"remote_cwd,omitempty"`
	Mode         string `json:"mode,omitempty"`
}

// SSHHostTestView reports the result of `ssh.host.test` (including SHA-256 TOFU prompts).
type SSHHostTestView struct {
	Name            string `json:"name"`
	OK              bool   `json:"ok"`
	Fingerprint     string `json:"fingerprint,omitempty"`
	UnknownHostKey  bool   `json:"unknown_host_key,omitempty"`
	HostKeyMismatch bool   `json:"host_key_mismatch,omitempty"`
	Message         string `json:"message"`
}

// SSHHostList lists saved direct SSH hosts (`ssh.host.list`).
func (b *Bridge) SSHHostList() ([]SSHHostView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var res struct {
		Hosts []SSHHostView `json:"hosts"`
	}
	if err := b.stream.Call(ctx, "ssh.host.list", map[string]any{}, &res); err != nil {
		return nil, err
	}
	return res.Hosts, nil
}

// SSHHostDiscover reads candidate hosts from ~/.ssh/config (`ssh.host.discover`).
func (b *Bridge) SSHHostDiscover() ([]SSHHostView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var res struct {
		Hosts []SSHHostView `json:"hosts"`
	}
	if err := b.stream.Call(ctx, "ssh.host.discover", map[string]any{}, &res); err != nil {
		return nil, err
	}
	return res.Hosts, nil
}

// SSHHostAdd adds a direct SSH host (`ssh.host.add`).
func (b *Bridge) SSHHostAdd(p SSHHostAddParams) (SSHHostView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var res struct {
		Host SSHHostView `json:"host"`
	}
	if err := b.stream.Call(ctx, "ssh.host.add", p, &res); err != nil {
		return SSHHostView{}, err
	}
	return res.Host, nil
}

// SSHHostRemove removes a direct SSH host (`ssh.host.remove`).
func (b *Bridge) SSHHostRemove(name string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var res struct {
		Removed bool `json:"removed"`
	}
	if err := b.stream.Call(ctx, "ssh.host.remove", map[string]any{paramName: name}, &res); err != nil {
		return false, err
	}
	return res.Removed, nil
}

// SSHHostTest tests connectivity and host-key trust for an SSH host (`ssh.host.test`).
func (b *Bridge) SSHHostTest(name string) (SSHHostTestView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var res SSHHostTestView
	if err := b.stream.Call(ctx, "ssh.host.test", map[string]any{paramName: name}, &res); err != nil {
		return SSHHostTestView{}, err
	}
	return res, nil
}

// SSHHostTrustFingerprint records a user-confirmed SHA-256 host key (`ssh.host.trust_fingerprint`).
func (b *Bridge) SSHHostTrustFingerprint(name, fingerprint string) (SSHHostView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var res struct {
		Host SSHHostView `json:"host"`
	}
	if err := b.stream.Call(ctx, "ssh.host.trust_fingerprint", map[string]any{
		paramName:     name,
		"fingerprint": fingerprint,
	}, &res); err != nil {
		return SSHHostView{}, err
	}
	return res.Host, nil
}
