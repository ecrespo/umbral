package domain

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ParseAgentEvents decodes newline-delimited AgentEvent JSONL records, ignoring blank lines.
func ParseAgentEvents(raw []byte) []AgentEvent {
	var out []AgentEvent
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev AgentEvent
		if err := json.Unmarshal([]byte(line), &ev); err == nil {
			out = append(out, ev)
		}
	}
	return out
}

// RenderMarkdown formats a recording (metadata, chronological agent events, and
// sanitized terminal transcript excerpt) as a readable Markdown document (REQ-REC-003).
func RenderMarkdown(rec Recording, events []AgentEvent, castRaw []byte) string {
	var b strings.Builder
	title := rec.Title
	if title == "" {
		title = "Umbral Session Recording " + rec.ID
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "- **Recording ID:** `%s`\n", rec.ID)
	fmt.Fprintf(&b, "- **Kind:** `%s`\n", rec.Kind)
	fmt.Fprintf(&b, "- **State:** `%s`\n", rec.State)
	if rec.SessionID != "" {
		fmt.Fprintf(&b, "- **Session:** `%s` (%dx%d)\n", rec.SessionID, rec.Cols, rec.Rows)
	}
	if rec.ThreadID != "" {
		fmt.Fprintf(&b, "- **Thread:** `%s`\n", rec.ThreadID)
	}
	fmt.Fprintf(&b, "- **Started (UTC):** %s\n", time.UnixMilli(rec.StartedAt).UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "- **Duration:** %.2fs\n", float64(rec.DurationMS)/1000.0)
	fmt.Fprintf(&b, "- **Redactions:** %d\n\n", rec.RedactionCount)

	if len(events) > 0 {
		b.WriteString("## Timeline\n\n")
		for _, ev := range events {
			fmt.Fprintf(&b, "- **[+%0.2fs] `%s`**", ev.T, ev.Type)
			if ev.Summary != "" {
				fmt.Fprintf(&b, " — %s", ev.Summary)
			}
			b.WriteByte('\n')
			if strings.TrimSpace(ev.Text) != "" {
				b.WriteString("\n  ```text\n")
				for _, line := range strings.Split(strings.TrimRight(ev.Text, "\n"), "\n") {
					b.WriteString("  " + line + "\n")
				}
				b.WriteString("  ```\n")
			}
		}
		b.WriteByte('\n')
	}

	if plain := extractCastOutput(castRaw); strings.TrimSpace(plain) != "" {
		b.WriteString("## Terminal Output\n\n```text\n")
		b.WriteString(strings.TrimRight(plain, "\n"))
		b.WriteString("\n```\n")
	}
	return b.String()
}

func extractCastOutput(castRaw []byte) string {
	if len(castRaw) == 0 {
		return ""
	}
	var out strings.Builder
	sc := bufio.NewScanner(bytes.NewReader(castRaw))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			continue // skip asciicast v2 header
		}
		var tuple []json.RawMessage
		if err := json.Unmarshal([]byte(line), &tuple); err != nil || len(tuple) < 3 {
			continue
		}
		var code, data string
		if json.Unmarshal(tuple[1], &code) == nil && code == "o" && json.Unmarshal(tuple[2], &data) == nil {
			out.WriteString(ansiSGRRe.ReplaceAllString(data, ""))
		}
	}
	return out.String()
}

// BundleManifest is stored as `manifest.json` inside a `.tar.gz` recording bundle (REQ-REC-003).
type BundleManifest struct {
	Version   int               `json:"version"`
	Recording Recording         `json:"recording"`
	Files     map[string]string `json:"files_sha256"`
}

// BuildBundleTarGz creates a self-contained `.tar.gz` bundle holding `.cast`, `.agent.jsonl`,
// `transcript.md`, and `manifest.json` with SHA-256 digests, returning archive bytes and SHA-256.
func BuildBundleTarGz(rec Recording, castBytes, agentBytes, markdownBytes []byte) ([]byte, string, error) {
	files := map[string][]byte{
		"transcript.md": markdownBytes,
	}
	if len(castBytes) > 0 {
		files["terminal.cast"] = castBytes
	}
	if len(agentBytes) > 0 {
		files["agent.jsonl"] = agentBytes
	}
	digests := make(map[string]string, len(files))
	for name, data := range files {
		sum := sha256.Sum256(data)
		digests[name] = hex.EncodeToString(sum[:])
	}
	manifestBytes, err := json.MarshalIndent(BundleManifest{
		Version:   1,
		Recording: rec,
		Files:     digests,
	}, "", "  ")
	if err != nil {
		return nil, "", fmt.Errorf("recordings: encode bundle manifest: %w", err)
	}
	manifestBytes = append(manifestBytes, '\n')
	files["manifest.json"] = manifestBytes

	order := []string{"manifest.json", "terminal.cast", "agent.jsonl", "transcript.md"}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	modTime := time.UnixMilli(rec.StartedAt).UTC()
	for _, name := range order {
		data, ok := files[name]
		if !ok {
			continue
		}
		hdr := &tar.Header{
			Name:    name,
			Mode:    0o644,
			Size:    int64(len(data)),
			ModTime: modTime,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return nil, "", fmt.Errorf("recordings: tar header %s: %w", name, err)
		}
		if _, err := tw.Write(data); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			return nil, "", fmt.Errorf("recordings: tar write %s: %w", name, err)
		}
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		return nil, "", fmt.Errorf("recordings: close tar: %w", err)
	}
	if err := gz.Close(); err != nil {
		return nil, "", fmt.Errorf("recordings: close gzip: %w", err)
	}
	archive := buf.Bytes()
	sum := sha256.Sum256(archive)
	return archive, hex.EncodeToString(sum[:]), nil
}
