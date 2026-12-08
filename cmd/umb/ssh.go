package main

import (
	"context"
	"flag"
	"strings"
)

const (
	paramFingerprint = "fingerprint"
	paramMode        = "mode"
)

type wireSSHHost struct {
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

func cmdSSH(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb ssh: list | discover | add NAME HOSTNAME [--port 22] [--user USER] [--identity PATH] [--cwd DIR] [--mode direct|daemon] | remove NAME | test NAME | trust NAME FINGERPRINT"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	sub := args[0]
	fs := flag.NewFlagSet("umb ssh "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	port := fs.Int("port", 22, "SSH port (1-65535)")
	username := fs.String("user", "", "SSH username")
	identity := fs.String("identity", "", "optional private key path or keyring:<path>")
	remoteCWD := fs.String("cwd", "", "default remote working directory")
	mode := fs.String("mode", "direct", "connection mode (direct or daemon)")

	pos, more, err := parseInterleaved(fs, args[1:])
	if err != nil {
		return exitFailure
	}
	pos = append(pos, more...)

	c, code := connect(ctx, f.options(), stderr)
	if code != exitOK {
		return code
	}
	defer func() { _ = c.Close() }()

	switch sub {
	case pluginList:
		var out struct {
			Hosts []wireSSHHost `json:"hosts"`
		}
		if err := c.Call(ctx, "ssh.host.list", map[string]any{}, &out); err != nil {
			stderr.printf("umb ssh list: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		if len(out.Hosts) == 0 {
			stdout.println("no SSH hosts configured (use `umb ssh discover` or `umb ssh add`)")
			return exitOK
		}
		for _, h := range out.Hosts {
			userAt := h.Hostname
			if h.Username != "" {
				userAt = h.Username + "@" + h.Hostname
			}
			stdout.printf("%s\t%s:%d\tmode=%s\tstate=%s\tcwd=%s\n", h.Name, userAt, h.Port, h.Mode, h.State, h.RemoteCWD)
		}
		return exitOK

	case "discover":
		var out struct {
			Hosts []wireSSHHost `json:"hosts"`
		}
		if err := c.Call(ctx, "ssh.host.discover", map[string]any{}, &out); err != nil {
			stderr.printf("umb ssh discover: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		if len(out.Hosts) == 0 {
			stdout.println("no concrete hosts discovered in ~/.ssh/config")
			return exitOK
		}
		for _, h := range out.Hosts {
			userAt := h.Hostname
			if h.Username != "" {
				userAt = h.Username + "@" + h.Hostname
			}
			stdout.printf("%s\t%s:%d\tsource=%s\n", h.Name, userAt, h.Port, h.Source)
		}
		return exitOK

	case verbAdd:
		if len(pos) < 2 {
			stderr.println("umb ssh add: NAME and HOSTNAME are required")
			return exitFailure
		}
		params := map[string]any{
			paramName:  strings.TrimSpace(pos[0]),
			"hostname": strings.TrimSpace(pos[1]),
			"port":     *port,
		}
		if m := strings.TrimSpace(*mode); m != "" {
			params[paramMode] = m
		}
		if *username != "" {
			params["username"] = *username
		}
		if *identity != "" {
			params["identity_file"] = *identity
		}
		if *remoteCWD != "" {
			params["remote_cwd"] = *remoteCWD
		}
		var out struct {
			Host wireSSHHost `json:"host"`
		}
		if err := c.Call(ctx, "ssh.host.add", params, &out); err != nil {
			stderr.printf("umb ssh add: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		stdout.printf("added ssh host %s (%s:%d)\n", out.Host.Name, out.Host.Hostname, out.Host.Port)
		return exitOK

	case pluginRemove:
		if len(pos) < 1 {
			stderr.println("umb ssh remove: NAME is required")
			return exitFailure
		}
		var out struct {
			Removed bool `json:"removed"`
		}
		if err := c.Call(ctx, "ssh.host.remove", map[string]any{paramName: strings.TrimSpace(pos[0])}, &out); err != nil {
			stderr.printf("umb ssh remove: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		stdout.printf("removed %s: %v\n", pos[0], out.Removed)
		return exitOK

	case "test":
		if len(pos) < 1 {
			stderr.println("umb ssh test: NAME is required")
			return exitFailure
		}
		var out struct {
			Name            string `json:"name"`
			OK              bool   `json:"ok"`
			Fingerprint     string `json:"fingerprint,omitempty"`
			UnknownHostKey  bool   `json:"unknown_host_key,omitempty"`
			HostKeyMismatch bool   `json:"host_key_mismatch,omitempty"`
			Message         string `json:"message"`
		}
		if err := c.Call(ctx, "ssh.host.test", map[string]any{paramName: strings.TrimSpace(pos[0])}, &out); err != nil {
			stderr.printf("umb ssh test: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			code := printJSON(stdout, stderr, out)
			if !out.OK {
				return exitFailure
			}
			return code
		}
		if out.OK {
			stdout.printf("ok: %s (%s)\n", out.Name, out.Fingerprint)
			return exitOK
		}
		if out.UnknownHostKey {
			stderr.printf("unknown host key for %s: %s\nrun: umb ssh trust %s %s\n", out.Name, out.Fingerprint, out.Name, out.Fingerprint)
			return exitFailure
		}
		stderr.printf("failed: %s: %s\n", out.Name, out.Message)
		return exitFailure

	case subMcpTrust:
		if len(pos) < 2 {
			stderr.println("umb ssh trust: NAME and FINGERPRINT are required")
			return exitFailure
		}
		var out struct {
			Host wireSSHHost `json:"host"`
		}
		if err := c.Call(ctx, "ssh.host.trust_fingerprint", map[string]any{
			paramName:        strings.TrimSpace(pos[0]),
			paramFingerprint: strings.TrimSpace(pos[1]),
		}, &out); err != nil {
			stderr.printf("umb ssh trust: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		stdout.printf("trusted %s (%s)\n", out.Host.Name, out.Host.KnownHostFingerprint)
		return exitOK

	default:
		stderr.println(usageText)
		return exitFailure
	}
}
