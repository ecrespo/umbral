package main

import (
	"context"
	"flag"
	"strconv"
	"strings"
)

type wireSSHForward struct {
	ID         string `json:"id"`
	Host       string `json:"host"`
	LocalAddr  string `json:"local_addr"`
	RemoteHost string `json:"remote_host"`
	RemotePort int    `json:"remote_port"`
	State      string `json:"state"`
	CreatedAt  int64  `json:"created_at"`
}

// cmdForward implements `umb forward list|add|remove` (API §5.59, REQ-RMT-011, DD-036).
func cmdForward(ctx context.Context, args []string, stdout, stderr *printer) int {
	const usageText = "umb forward: list [--host NAME] | add HOST REMOTE_PORT [--local-port 0] [--remote-host 127.0.0.1] | remove ID"
	if len(args) == 0 {
		stderr.println(usageText)
		return exitFailure
	}
	sub := args[0]
	if sub == "help" || sub == "-h" || sub == "--help" {
		stdout.println(usageText)
		return exitOK
	}

	fs := flag.NewFlagSet("umb forward "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr.w)
	var f commonFlags
	f.register(fs)
	hostFilter := fs.String("host", "", "filter by SSH host alias")
	localPort := fs.Int("local-port", 0, "local 127.0.0.1 port (0 = ephemeral)")
	remoteHost := fs.String("remote-host", "127.0.0.1", "remote loopback host (127.0.0.1, localhost, ::1)")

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
		params := map[string]any{}
		if h := strings.TrimSpace(*hostFilter); h != "" {
			params["host"] = h
		}
		var out struct {
			Forwards []wireSSHForward `json:"forwards"`
		}
		if err := c.Call(ctx, "ssh.forward.list", params, &out); err != nil {
			stderr.printf("umb forward list: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		if len(out.Forwards) == 0 {
			stdout.println("no active SSH port forwards")
			return exitOK
		}
		for _, fwd := range out.Forwards {
			stdout.printf("%s\t%s\t%s -> %s:%d\t%s\n", fwd.ID, fwd.Host, fwd.LocalAddr, fwd.RemoteHost, fwd.RemotePort, fwd.State)
		}
		return exitOK

	case verbAdd:
		if len(pos) < 2 {
			stderr.println("umb forward add: HOST and REMOTE_PORT are required")
			return exitFailure
		}
		rp, err := strconv.Atoi(strings.TrimSpace(pos[1]))
		if err != nil || rp < 1 || rp > 65535 {
			stderr.printf("umb forward add: invalid remote port %q\n", pos[1])
			return exitFailure
		}
		var out struct {
			Forward wireSSHForward `json:"forward"`
		}
		params := map[string]any{
			"host":        strings.TrimSpace(pos[0]),
			"remote_port": rp,
			"remote_host": strings.TrimSpace(*remoteHost),
			"local_port":  *localPort,
		}
		if err := c.Call(ctx, "ssh.forward.add", params, &out); err != nil {
			stderr.printf("umb forward add: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		stdout.printf("forwarding %s -> %s (%s:%d) [%s]\n",
			out.Forward.LocalAddr, out.Forward.Host, out.Forward.RemoteHost, out.Forward.RemotePort, out.Forward.ID)
		return exitOK

	case pluginRemove, "rm":
		if len(pos) < 1 || strings.TrimSpace(pos[0]) == "" {
			stderr.println("umb forward remove: ID is required")
			return exitFailure
		}
		id := strings.TrimSpace(pos[0])
		var out struct {
			Removed bool `json:"removed"`
		}
		if err := c.Call(ctx, "ssh.forward.remove", map[string]any{"id": id}, &out); err != nil {
			stderr.printf("umb forward remove: %v\n", err)
			return exitFailure
		}
		if f.asJSON {
			return printJSON(stdout, stderr, out)
		}
		stdout.printf("removed %s: %v\n", id, out.Removed)
		return exitOK

	default:
		stderr.printf("umb forward: unknown subcommand %q\n%s\n", sub, usageText)
		return exitFailure
	}
}
