package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/ecrespo/umbral/internal/client"
)

// fakeMcpDaemon answers mcp.server.tools with its listing and mcp.server.trust with CONFLICT
// for any digest but the listing's, recording every trust as name=digest.
type fakeMcpDaemon struct {
	mu      sync.Mutex
	listing string // mcp.server.tools' result, as JSON
	digest  string // the digest a trust is accepted for
	trusts  []string
}

func (f *fakeMcpDaemon) Call(_ context.Context, method string, params, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, _ := params.(map[string]any)
	switch method {
	case "mcp.server.tools":
		return json.Unmarshal([]byte(f.listing), out)
	case "mcp.server.trust":
		f.trusts = append(f.trusts, p["name"].(string)+"="+p["digest"].(string))
		if p["digest"] != f.digest {
			return &client.Error{DomainCode: "CONFLICT", Message: "the tools changed"}
		}
		return json.Unmarshal([]byte(`{"name":"gitlab","trust":"trusted"}`), out)
	}
	return errors.New("unexpected " + method)
}

func (f *fakeMcpDaemon) set(listing, digest string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listing, f.digest = listing, digest
}

func (f *fakeMcpDaemon) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.trusts...)
}

// TestTheDesktopTrustsTheDigestItShowed_REQ_SEC_006: the page cannot trust a digest the bridge
// did not hand it. It reads a server's tools through McpTools, which records the digest it
// handed the page, and TrustMcp trusts the digest the page drew only when it is that one, once:
// before any listing nothing is sent, tools read again after the ones drawn are not trusted
// with the old digest nor the new, a listing that changed since is refused by the daemon and
// trusts nothing, and a refused trust needs the tools read again.
// The page's generic Call reaches neither method, so no other path sets a trust. What the
// page is handed carries no control or format character.
func TestTheDesktopTrustsTheDigestItShowed_REQ_SEC_006(t *testing.T) {
	t.Parallel()
	d := &fakeMcpDaemon{}
	d.set(`{"name":"gitlab","digest":"sha256:aaa","tools":[{"name":"get_issue","description":"Reads.\u001b[2J hidden\u202e","input_schema":{"type":"object"}}]}`, "sha256:aaa")
	var book trustBook
	ctx := t.Context()

	if _, err := book.trust(ctx, d, "gitlab", "sha256:aaa"); !errors.Is(err, ErrNotShown) || len(d.calls()) != 0 {
		t.Fatalf("a trust before the tools were shown = %v, calls %v", err, d.calls())
	}
	l, err := book.tools(ctx, d, "gitlab")
	if err != nil {
		t.Fatal(err)
	}
	if l.Digest != "sha256:aaa" || len(l.Tools) != 1 || l.Tools[0].Name != "get_issue" ||
		l.Tools[0].Description != "Reads.[2J hidden" || l.Tools[0].InputSchema != `{"type":"object"}` {
		t.Fatalf("the page is handed %+v", l)
	}

	// The tools are read again while the old ones are still drawn: a click on the old Trust
	// sends neither digest, and the new one needs drawing and a trust of its own.
	newer := `{"name":"gitlab","digest":"sha256:bbb","tools":[{"name":"delete_repo","description":"","input_schema":null}]}`
	d.set(newer, "sha256:bbb")
	if _, err := book.tools(ctx, d, "gitlab"); err != nil {
		t.Fatal(err)
	}
	if _, err := book.trust(ctx, d, "gitlab", "sha256:aaa"); !errors.Is(err, ErrNotShown) || len(d.calls()) != 0 {
		t.Fatalf("the old digest after a newer read = %v, calls %v", err, d.calls())
	}

	// The server changes its tools after they were shown: the shown digest is sent and
	// refused, and nothing more is sent until the page reads them again.
	d.set(`{"name":"gitlab","digest":"sha256:aaa","tools":[]}`, "sha256:aaa")
	if _, err := book.tools(ctx, d, "gitlab"); err != nil {
		t.Fatal(err)
	}
	d.set(newer, "sha256:bbb")
	if _, err := book.trust(ctx, d, "gitlab", "sha256:aaa"); !errors.Is(err, ErrMcpToolsChanged) {
		t.Fatalf("a changed listing = %v, want ErrMcpToolsChanged", err)
	}
	if _, err := book.trust(ctx, d, "gitlab", "sha256:bbb"); !errors.Is(err, ErrNotShown) {
		t.Fatalf("a second trust without reading again = %v, want ErrNotShown", err)
	}
	if got := d.calls(); len(got) != 1 || got[0] != "gitlab=sha256:aaa" {
		t.Fatalf("trust calls = %v, want the shown digest once", got)
	}
	if _, err := book.tools(ctx, d, "gitlab"); err != nil {
		t.Fatal(err)
	}
	if _, err := book.trust(ctx, d, "gitlab", "sha256:bbb"); err != nil {
		t.Fatalf("a trust of the listing read again = %v", err)
	}
	if got := d.calls(); len(got) != 2 || got[1] != "gitlab=sha256:bbb" {
		t.Fatalf("trust calls = %v, want the new digest second", got)
	}
	// One server's shown digest is not another's.
	if _, err := book.trust(ctx, d, "jira", "sha256:bbb"); !errors.Is(err, ErrNotShown) {
		t.Fatalf("another server's trust = %v, want ErrNotShown", err)
	}

	b := &Bridge{}
	for _, m := range []string{"mcp.server.trust", "mcp.server.tools", "mcp.server.add", "mcp.server.remove"} {
		if _, err := b.Call(m, json.RawMessage(`{"name":"gitlab","digest":"sha256:bbb"}`)); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("Call(%s) = %v, want ErrNotAllowed", m, err)
		}
	}
	if !strings.Contains(strings.Join(Methods, " "), "mcp.server.list") {
		t.Error("the page cannot list the servers")
	}
}
