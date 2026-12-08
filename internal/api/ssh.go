package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	sshdomain "github.com/ecrespo/umbral/internal/ssh/domain"
	sshports "github.com/ecrespo/umbral/internal/ssh/ports"
)

// SSHHost is the wire shape of one direct SSH host (`ssh.host.*`, API §5.57, DD-032).
type SSHHost struct {
	ID                   string `json:"id,omitempty"`
	Name                 string `json:"name"`
	Hostname             string `json:"hostname"`
	Port                 int    `json:"port"`
	Username             string `json:"username,omitempty"`
	IdentityFile         string `json:"identity_file,omitempty"`
	RemoteCWD            string `json:"remote_cwd,omitempty"`
	Mode                 string `json:"mode"`
	KnownHostFingerprint string `json:"known_host_fingerprint,omitempty"`
	CreatedAt            int64  `json:"created_at,omitempty"`
	LastConnectedAt      int64  `json:"last_connected_at,omitempty"`
	Source               string `json:"source,omitempty"`
	State                string `json:"state,omitempty"`
}

func toWireSSHHost(h sshdomain.Host) SSHHost {
	return SSHHost{
		ID:                   h.ID,
		Name:                 h.Name,
		Hostname:             h.Hostname,
		Port:                 h.Port,
		Username:             h.Username,
		IdentityFile:         h.IdentityFile,
		RemoteCWD:            h.RemoteCWD,
		Mode:                 h.Mode,
		KnownHostFingerprint: h.KnownHostFingerprint,
		CreatedAt:            h.CreatedAt,
		LastConnectedAt:      h.LastConnectedAt,
		Source:               h.Source,
		State:                h.State,
	}
}

type sshHostListResult struct {
	Hosts []SSHHost `json:"hosts"`
}

type sshHostAddParams struct {
	Name         string `json:"name"`
	Hostname     string `json:"hostname"`
	Port         int    `json:"port" api:"optional"`
	Username     string `json:"username" api:"optional"`
	IdentityFile string `json:"identity_file" api:"optional"`
	RemoteCWD    string `json:"remote_cwd" api:"optional"`
	Mode         string `json:"mode" api:"optional"`
}

type sshHostResult struct {
	Host SSHHost `json:"host"`
}

type sshHostNameParams struct {
	Name string `json:"name"`
}

type sshHostRemoveResult struct {
	Removed bool `json:"removed"`
}

type sshHostTestResult struct {
	Name            string `json:"name"`
	OK              bool   `json:"ok"`
	Fingerprint     string `json:"fingerprint,omitempty"`
	UnknownHostKey  bool   `json:"unknown_host_key,omitempty"`
	HostKeyMismatch bool   `json:"host_key_mismatch,omitempty"`
	Message         string `json:"message"`
}

type sshHostTrustParams struct {
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
}

type sshHostStateChangedPayload struct {
	Name        string `json:"name"`
	State       string `json:"state"`
	Fingerprint string `json:"fingerprint,omitempty"`
	LastError   string `json:"last_error,omitempty"`
}

func hasSSH(cfg Config) bool { return cfg.SSH != nil }

func sshSvc(c *conn, method string) (sshports.Service, error) {
	if c.server.cfg.SSH == nil {
		return nil, fmt.Errorf("%w: %s", ErrNotImplemented, method)
	}
	return c.server.cfg.SSH, nil
}

func mapSSHError(err error) error {
	if err == nil {
		return nil
	}
	var unk *sshdomain.UnknownHostKeyError
	if errors.As(err, &unk) {
		return &apiError{err: ErrPermissionDenied, message: unk.Error()}
	}
	var mm *sshdomain.HostKeyMismatchError
	if errors.As(err, &mm) {
		return &apiError{err: ErrPermissionDenied, message: mm.Error()}
	}
	switch {
	case errors.Is(err, sshdomain.ErrValidation):
		return ValidationError(err.Error())
	case errors.Is(err, sshdomain.ErrNotFound):
		return fmt.Errorf("%w: %s", ErrNotFound, err.Error())
	case errors.Is(err, sshdomain.ErrConflict):
		return &apiError{err: ErrConflict, message: err.Error()}
	case errors.Is(err, sshdomain.ErrAuthFailed):
		return &apiError{err: ErrPermissionDenied, message: err.Error()}
	case errors.Is(err, sshdomain.ErrUnavailable):
		return &apiError{err: ErrProviderUnavailable, message: err.Error()}
	default:
		return err
	}
}

const capabilitySSH = "ssh"

func sshMethods() map[string]method {
	return map[string]method{
		"ssh.host.list": {
			handle:     handleSSHHostList,
			kinds:      treeClients,
			params:     struct{}{},
			result:     sshHostListResult{},
			capability: capabilitySSH,
		},
		"ssh.host.discover": {
			handle:     handleSSHHostDiscover,
			kinds:      treeClients,
			params:     struct{}{},
			result:     sshHostListResult{},
			capability: capabilitySSH,
		},
		"ssh.host.add": {
			handle:     handleSSHHostAdd,
			kinds:      treeClients,
			params:     sshHostAddParams{},
			result:     sshHostResult{},
			userOnly:   true,
			capability: capabilitySSH,
		},
		"ssh.host.remove": {
			handle:     handleSSHHostRemove,
			kinds:      treeClients,
			params:     sshHostNameParams{},
			result:     sshHostRemoveResult{},
			userOnly:   true,
			capability: capabilitySSH,
		},
		"ssh.host.test": {
			handle:     handleSSHHostTest,
			kinds:      treeClients,
			params:     sshHostNameParams{},
			result:     sshHostTestResult{},
			userOnly:   true,
			capability: capabilitySSH,
		},
		"ssh.host.trust_fingerprint": {
			handle:     handleSSHHostTrust,
			kinds:      treeClients,
			params:     sshHostTrustParams{},
			result:     sshHostResult{},
			userOnly:   true,
			capability: capabilitySSH,
		},
	}
}

func handleSSHHostList(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	svc, err := sshSvc(c, "ssh.host.list")
	if err != nil {
		return nil, err
	}
	hosts, err := svc.List(ctx)
	if err != nil {
		return nil, mapSSHError(err)
	}
	out := make([]SSHHost, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, toWireSSHHost(h))
	}
	return sshHostListResult{Hosts: out}, nil
}

func handleSSHHostDiscover(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	svc, err := sshSvc(c, "ssh.host.discover")
	if err != nil {
		return nil, err
	}
	hosts, err := svc.Discover(ctx)
	if err != nil {
		return nil, mapSSHError(err)
	}
	out := make([]SSHHost, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, toWireSSHHost(h))
	}
	return sshHostListResult{Hosts: out}, nil
}

func handleSSHHostAdd(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := sshSvc(c, "ssh.host.add")
	if err != nil {
		return nil, err
	}
	var p sshHostAddParams
	if err := decode(raw, &p, "ssh.host.add"); err != nil {
		return nil, err
	}
	host, err := svc.Add(ctx, sshdomain.AddParams{
		Name:         p.Name,
		Hostname:     p.Hostname,
		Port:         p.Port,
		Username:     p.Username,
		IdentityFile: p.IdentityFile,
		RemoteCWD:    p.RemoteCWD,
		Mode:         p.Mode,
	})
	if err != nil {
		return nil, mapSSHError(err)
	}
	return sshHostResult{Host: toWireSSHHost(host)}, nil
}

func handleSSHHostRemove(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := sshSvc(c, "ssh.host.remove")
	if err != nil {
		return nil, err
	}
	var p sshHostNameParams
	if err := decode(raw, &p, "ssh.host.remove"); err != nil {
		return nil, err
	}
	removed, err := svc.Remove(ctx, p.Name)
	if err != nil {
		return nil, mapSSHError(err)
	}
	return sshHostRemoveResult{Removed: removed}, nil
}

func handleSSHHostTest(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := sshSvc(c, "ssh.host.test")
	if err != nil {
		return nil, err
	}
	var p sshHostNameParams
	if err := decode(raw, &p, "ssh.host.test"); err != nil {
		return nil, err
	}
	res, err := svc.Test(ctx, p.Name)
	if err != nil && !res.UnknownHostKey && !res.HostKeyMismatch {
		// Return structured failure details for unreachable/auth errors when host exists,
		// or map validation/not_found errors cleanly.
		if errors.Is(err, sshdomain.ErrValidation) || errors.Is(err, sshdomain.ErrNotFound) {
			return nil, mapSSHError(err)
		}
	}
	return sshHostTestResult{
		Name:            res.Name,
		OK:              res.OK,
		Fingerprint:     res.Fingerprint,
		UnknownHostKey:  res.UnknownHostKey,
		HostKeyMismatch: res.HostKeyMismatch,
		Message:         res.Message,
	}, nil
}

func handleSSHHostTrust(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := sshSvc(c, "ssh.host.trust_fingerprint")
	if err != nil {
		return nil, err
	}
	var p sshHostTrustParams
	if err := decode(raw, &p, "ssh.host.trust_fingerprint"); err != nil {
		return nil, err
	}
	host, err := svc.TrustFingerprint(ctx, p.Name, p.Fingerprint)
	if err != nil {
		return nil, mapSSHError(err)
	}
	return sshHostResult{Host: toWireSSHHost(host)}, nil
}
