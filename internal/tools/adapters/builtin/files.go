package builtin

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/aymanbagabas/go-udiff"

	"github.com/ecrespo/umbral/internal/hunks"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

// maxReadBytes bounds what read_file returns: a model's context is the scarce thing.
// maxFileBytes bounds what any file tool reads at all: a file past it is refused rather than
// read into the daemon's memory, which every session shares.
const (
	maxReadBytes = 256 << 10
	maxFileBytes = 16 << 20
)

// openRegular opens a file for reading without blocking on a FIFO, and refuses anything that
// is not a regular file — a device such as /dev/zero would never end.
func openRegular(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // the path is the call's target, which the policy decided on
	if err != nil {
		return nil, err
	}
	return regular(f, path)
}

// regular is f, or an error and f closed when it is not a regular file.
func regular(f *os.File, path string) (*os.File, error) {
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return f, nil
}

// under opens the directory a decided target is reached from, and gives the target's path
// below it. The target's links were resolved when the policy decided on it; what is opened
// afterwards goes through an os.Root, which refuses a link that leads out of its directory
// whenever the link appeared. A target inside root — the thread's write root, where a write
// runs unasked under `auto-edit` and `full-auto` and a hosted agent's read is not asked about
// — is reached from root itself: a process confined to the write root can replace any
// directory below it by a link between the decision and the open, and none of them then
// leads anywhere else (T-HRD-22). Inside is the policy's test (security/domain's
// withinWriteRoot), so what ran unasked is what is bounded. Any other target is one a person approved or a read that
// needs no approval, and is reached from its nearest existing directory.
func under(root, target string) (*os.Root, string, error) {
	anchor := ""
	if root != "" {
		// The policy tests the target against the write root with its links resolved
		// (writeAction), and the target's are: a root held through a link — a temporary
		// directory on macOS is — would otherwise never contain its own files here.
		real := realPath(root)
		if rel, err := filepath.Rel(real, target); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			anchor = real
		}
	}
	if anchor == "" {
		anchor = filepath.Dir(target)
		for {
			if info, err := os.Lstat(anchor); err == nil && info.IsDir() {
				break
			}
			parent := filepath.Dir(anchor)
			if parent == anchor {
				return nil, "", fmt.Errorf("no directory of %s exists", target)
			}
			anchor = parent
		}
	}
	rel, err := filepath.Rel(anchor, target)
	if err != nil {
		return nil, "", err
	}
	dir, err := os.OpenRoot(anchor)
	if err != nil {
		return nil, "", err
	}
	return dir, rel, nil
}

// readBounded reads a regular file of at most maxFileBytes: path, reached as under reaches it
// for the write root.
func readBounded(root, path string) ([]byte, error) {
	dir, rel, err := under(root, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	f, err := dir.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if f, err = regular(f, path); err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, fmt.Errorf("%s is larger than %d MiB; search it with grep instead", path, maxFileBytes>>20)
	}
	return data, nil
}

// readFile is read_file: a text file, or a window of its lines.
type readFile struct {
	remote ports.TargetExecutor
}

type readInput struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

func (readFile) Spec() domain.Spec {
	return domain.Spec{
		Name:        "read_file",
		Description: "Read a text file. Lines are numbered from 1; offset and limit read a window of them.",
		Risk:        secdomain.RiskReadOnly,
		InputSchema: object([]string{fPath}, map[string]any{
			fPath:    str("File path, absolute or relative to the working directory."),
			"offset": integer("First line to read, from 1.", 1),
			"limit":  integer("How many lines to read.", 1),
		}),
	}
}

func (readFile) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in readInput
	if err := decode(input, &in); err != nil {
		return secdomain.Action{}, err
	}
	return secdomain.Action{ThreadID: env.ThreadID, Tool: "read_file", Risk: secdomain.RiskReadOnly, Target: target(env, in.Path)}, nil
}

func (readFile) Summary(input json.RawMessage) string {
	var in readInput
	_ = json.Unmarshal(input, &in)
	return "read " + in.Path
}

func (r readFile) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	var in readInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	path := decided(env, in.Path)
	var (
		data    []byte
		err     error
		tainted bool
	)
	if env.IsRemote() {
		if r.remote == nil {
			return domain.Result{}, errors.New("read_file: remote SSH target executor is not configured")
		}
		data, _, err = r.remote.ReadFile(ctx, env.ExecutionTarget, path, maxFileBytes)
		tainted = true
	} else {
		data, err = readBounded(anchorRoot(env, path), path)
	}
	if err != nil {
		if tainted {
			return domain.Result{}, domain.Taint(err)
		}
		return domain.Result{}, err
	}
	if binary(data) {
		return domain.Result{}, fmt.Errorf("%s is not a text file", in.Path)
	}
	lines := strings.SplitAfter(string(data), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	first := max(in.Offset, 1)
	last := len(lines)
	if in.Limit > 0 {
		last = min(last, first-1+in.Limit)
	}
	var b strings.Builder
	truncated := false
	for i := first; i <= last; i++ {
		line := fmt.Sprintf("%6d\t%s", i, lines[i-1])
		if b.Len()+len(line) > maxReadBytes {
			truncated = true
			last = i - 1
			break
		}
		b.WriteString(line)
	}
	text := b.String()
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if truncated {
		text += fmt.Sprintf("[truncated at line %d of %d: read the rest with offset]\n", last, len(lines))
	}
	return domain.Result{Summary: fmt.Sprintf("read %s (%d lines)", in.Path, max(last-first+1, 0)), Text: text, Tainted: tainted}, nil
}

// binary reports whether data looks like something other than text: a NUL byte early on.
func binary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0
}

// writeFile is write_file: create or replace a file.
type writeFile struct {
	remote ports.TargetExecutor
}

type writeInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func (writeFile) Spec() domain.Spec {
	return domain.Spec{
		Name:        "write_file",
		Description: "Create a file, or replace its whole content. Parent directories are created.",
		Risk:        secdomain.RiskWriteFS,
		InputSchema: object([]string{fPath, "content"}, map[string]any{
			fPath:     str("File path, absolute or relative to the working directory."),
			"content": str("The complete new content."),
		}),
	}
}

func (writeFile) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in writeInput
	if err := decode(input, &in); err != nil {
		return secdomain.Action{}, err
	}
	return writeAction(env, "write_file", in.Path), nil
}

func anchorRoot(env domain.Env, target string) string {
	match := func(raw string) string {
		if raw == "" {
			return ""
		}
		real := realPath(raw)
		if rel, err := filepath.Rel(real, target); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return real
		}
		return ""
	}
	if r := match(env.WriteRoot); r != "" {
		return r
	}
	for _, extra := range env.WriteRoots {
		if r := match(extra); r != "" {
			return r
		}
	}
	return env.WriteRoot
}

func realPaths(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p != "" {
			out = append(out, realPath(p))
		}
	}
	return out
}

func writeAction(env domain.Env, tool, path string) secdomain.Action {
	if env.IsRemote() {
		return secdomain.Action{
			ThreadID: env.ThreadID, Tool: tool, Risk: secdomain.RiskWriteFS,
			Target: target(env, path), Cwd: env.Cwd, WriteRoot: env.WriteRoot,
		}
	}
	return secdomain.Action{
		ThreadID: env.ThreadID, Tool: tool, Risk: secdomain.RiskWriteFS,
		Target: target(env, path), Cwd: realPath(env.Cwd), WriteRoot: realPath(env.WriteRoot),
		WriteRoots: realPaths(env.WriteRoots),
	}
}

func (writeFile) Summary(input json.RawMessage) string {
	var in writeInput
	_ = json.Unmarshal(input, &in)
	return "write " + in.Path
}

func (w writeFile) Preview(ctx context.Context, env domain.Env, input json.RawMessage) (string, error) {
	var in writeInput
	if err := decode(input, &in); err != nil {
		return "", err
	}
	path := decided(env, in.Path)
	if env.IsRemote() {
		if w.remote == nil {
			return "", errors.New("write_file: remote SSH target executor is not configured")
		}
		var old string
		if data, _, err := w.remote.ReadFile(ctx, env.ExecutionTarget, path, maxFileBytes); err == nil {
			old = string(data)
		}
		return diff(in.Path, old, in.Content), nil
	}
	old, err := current(anchorRoot(env, path), path)
	if err != nil {
		return "", err
	}
	return diff(in.Path, old, in.Content), nil
}

func (w writeFile) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	d, err := w.Preview(ctx, env, input)
	if err != nil {
		return domain.Result{}, err
	}
	var in writeInput
	_ = json.Unmarshal(input, &in)
	path := decided(env, in.Path)
	if env.IsRemote() {
		if err := w.remote.WriteFile(ctx, env.ExecutionTarget, path, []byte(in.Content)); err != nil {
			return domain.Result{}, domain.Taint(err)
		}
		return domain.Result{Summary: fmt.Sprintf("[%s] wrote %s (%d bytes)", env.ExecutionTarget, in.Path, len(in.Content)), Text: d, Tainted: true}, nil
	}
	if err := replace(anchorRoot(env, path), path, []byte(in.Content)); err != nil {
		return domain.Result{}, err
	}
	return domain.Result{Summary: fmt.Sprintf("wrote %s (%d bytes)", in.Path, len(in.Content)), Text: d}, nil
}

// RunHunks writes the file with only the accepted hunks of its change (REQ-DSK-002).
func (w writeFile) RunHunks(ctx context.Context, env domain.Env, input json.RawMessage, keep map[string]bool) (domain.Result, error) {
	var in writeInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	path := decided(env, in.Path)
	if env.IsRemote() {
		if w.remote == nil {
			return domain.Result{}, errors.New("write_file: remote SSH target executor is not configured")
		}
		var old string
		if data, _, err := w.remote.ReadFile(ctx, env.ExecutionTarget, path, maxFileBytes); err == nil {
			old = string(data)
		}
		return writeHunksRemote(ctx, w.remote, env, in.Path, old, in.Content, keep)
	}
	old, err := current(anchorRoot(env, path), path)
	if err != nil {
		return domain.Result{}, err
	}
	return writeHunks(env, in.Path, old, in.Content, keep)
}

func writeHunksRemote(ctx context.Context, remote ports.TargetExecutor, env domain.Env, path, old, updated string, keep map[string]bool) (domain.Result, error) {
	files := hunks.Parse(diff(path, old, updated))
	var all []hunks.Hunk
	if len(files) == 1 {
		all = files[0].Hunks
	}
	present := map[string]bool{}
	for _, h := range all {
		present[h.ID] = true
	}
	for id := range keep {
		if !present[id] {
			return domain.Result{}, fmt.Errorf("%s changed since the change was approved: hunk %s is not in it, and nothing was written", path, id)
		}
	}
	content, err := hunks.Apply(old, files[0], keep)
	if err != nil {
		return domain.Result{}, err
	}
	if err := remote.WriteFile(ctx, env.ExecutionTarget, decided(env, path), []byte(content)); err != nil {
		return domain.Result{}, domain.Taint(err)
	}
	return domain.Result{Summary: fmt.Sprintf("[%s] wrote %s: %d of %d hunks", env.ExecutionTarget, path, len(keep), len(all)), Text: diff(path, old, content), Tainted: true}, nil
}

// writeHunks writes path as old with only the hunks keep holds of the diff from old to updated,
// computed again now: a hunk the user accepted that is not in it was made against a file that
// has changed since, and nothing is written. The result names the hunks the user rejected, so
// the model knows the file does not hold its whole change.
func writeHunks(env domain.Env, path, old, updated string, keep map[string]bool) (domain.Result, error) {
	files := hunks.Parse(diff(path, old, updated))
	var all []hunks.Hunk
	if len(files) == 1 {
		all = files[0].Hunks
	}
	present := map[string]bool{}
	for _, h := range all {
		present[h.ID] = true
	}
	for id := range keep {
		if !present[id] {
			return domain.Result{}, fmt.Errorf("%s changed since the change was approved: hunk %s is not in it, and nothing was written", path, id)
		}
	}
	content, err := hunks.Apply(old, files[0], keep)
	if err != nil {
		return domain.Result{}, err
	}
	targetPath := decided(env, path)
	if err := replace(anchorRoot(env, targetPath), targetPath, []byte(content)); err != nil {
		return domain.Result{}, err
	}
	var rejected strings.Builder
	for _, h := range all {
		if !keep[h.ID] {
			rejected.WriteString(h.Header + "\n" + strings.Join(h.Lines, "\n") + "\n")
		}
	}
	text := diff(path, old, content)
	if rejected.Len() > 0 {
		text += "\nThe user rejected these hunks of the change; the file does not hold them:\n" + rejected.String()
	}
	return domain.Result{Summary: fmt.Sprintf("wrote %s: %d of %d hunks", path, len(keep), len(all)), Text: text}, nil
}

// editFile is edit_file: replace an exact piece of a file.
type editFile struct {
	remote ports.TargetExecutor
}

type editInput struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all"`
}

func (editFile) Spec() domain.Spec {
	return domain.Spec{
		Name: "edit_file",
		Description: "Replace old_string with new_string in a file. old_string must appear exactly once " +
			"unless replace_all is set; include enough surrounding lines to make it unique.",
		Risk: secdomain.RiskWriteFS,
		InputSchema: object([]string{fPath, "old_string", "new_string"}, map[string]any{
			fPath:         str("File path, absolute or relative to the working directory."),
			"old_string":  nonEmpty("The exact text to replace."),
			"new_string":  str("The text to put in its place."),
			"replace_all": map[string]any{kType: tBoolean, kDescription: "Replace every occurrence."},
		}),
	}
}

func (editFile) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in editInput
	if err := decode(input, &in); err != nil {
		return secdomain.Action{}, err
	}
	return writeAction(env, "edit_file", in.Path), nil
}

func (editFile) Summary(input json.RawMessage) string {
	var in editInput
	_ = json.Unmarshal(input, &in)
	return "edit " + in.Path
}

// edited is the file's content after the edit, or why the edit cannot be made.
func (e editFile) edited(ctx context.Context, env domain.Env, in editInput) (old, updated string, err error) {
	path := decided(env, in.Path)
	var data []byte
	if env.IsRemote() {
		if e.remote == nil {
			return "", "", errors.New("edit_file: remote SSH target executor is not configured")
		}
		data, _, err = e.remote.ReadFile(ctx, env.ExecutionTarget, path, maxFileBytes)
		if err != nil {
			return "", "", domain.Taint(err)
		}
	} else {
		data, err = readBounded(anchorRoot(env, path), path)
		if err != nil {
			return "", "", err
		}
	}
	old = string(data)
	switch n := strings.Count(old, in.OldString); {
	case n == 0:
		return "", "", fmt.Errorf("old_string was not found in %s", in.Path)
	case n > 1 && !in.ReplaceAll:
		return "", "", fmt.Errorf("old_string appears %d times in %s: add context to make it unique, or set replace_all", n, in.Path)
	}
	if in.ReplaceAll {
		return old, strings.ReplaceAll(old, in.OldString, in.NewString), nil
	}
	return old, strings.Replace(old, in.OldString, in.NewString, 1), nil
}

func (e editFile) Preview(ctx context.Context, env domain.Env, input json.RawMessage) (string, error) {
	var in editInput
	if err := decode(input, &in); err != nil {
		return "", err
	}
	old, updated, err := e.edited(ctx, env, in)
	if err != nil {
		return "", err
	}
	return diff(in.Path, old, updated), nil
}

// RunHunks makes the edit with only the accepted hunks of its change (REQ-DSK-002).
func (e editFile) RunHunks(ctx context.Context, env domain.Env, input json.RawMessage, keep map[string]bool) (domain.Result, error) {
	var in editInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	old, updated, err := e.edited(ctx, env, in)
	if err != nil {
		return domain.Result{}, err
	}
	if env.IsRemote() {
		return writeHunksRemote(ctx, e.remote, env, in.Path, old, updated, keep)
	}
	return writeHunks(env, in.Path, old, updated, keep)
}

func (e editFile) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	var in editInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	old, updated, err := e.edited(ctx, env, in)
	if err != nil {
		return domain.Result{}, err
	}
	targetPath := decided(env, in.Path)
	if env.IsRemote() {
		if err := e.remote.WriteFile(ctx, env.ExecutionTarget, targetPath, []byte(updated)); err != nil {
			return domain.Result{}, domain.Taint(err)
		}
		return domain.Result{Summary: fmt.Sprintf("[%s] edited %s", env.ExecutionTarget, in.Path), Text: diff(in.Path, old, updated), Tainted: true}, nil
	}
	if err := replace(anchorRoot(env, targetPath), targetPath, []byte(updated)); err != nil {
		return domain.Result{}, err
	}
	return domain.Result{Summary: "edited " + in.Path, Text: diff(in.Path, old, updated)}, nil
}

// decided is the file a call reads or writes: the target the registry checked the grant
// against, or, for a direct call with none, the path resolved now.
func decided(env domain.Env, path string) string {
	if env.Target != "" {
		return env.Target
	}
	return target(env, path)
}

// current is a file's content, or "" when it does not exist yet.
func current(root, path string) (string, error) {
	data, err := readBounded(root, path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

// diff is the unified diff of a change, labelled like git's.
func diff(path, old, updated string) string {
	return udiff.Unified("a/"+filepath.ToSlash(path), "b/"+filepath.ToSlash(path), old, updated)
}

// replace writes data to target, a path whose symlinks were resolved when the policy decided
// on it. Everything happens inside the os.Root that under opens for writeRoot — the write root
// itself for a target inside it — so a component swapped for a link since the decision cannot
// lead the write out of it: missing directories are created, the data goes to a temporary
// file that is renamed over the target, and an existing file keeps its mode. A target that
// has become a link, or is not a regular file, is refused.
func replace(writeRoot, target string, data []byte) error {
	root, rel, err := under(writeRoot, target)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if dir := filepath.Dir(rel); dir != "." {
		if err := root.MkdirAll(dir, 0o750); err != nil {
			return err
		}
	}
	mode := fs.FileMode(0o644)
	if info, err := root.Lstat(rel); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is no longer a regular file; it was not written", target)
		}
		mode = info.Mode().Perm()
	}
	tmp := filepath.Join(filepath.Dir(rel), "."+filepath.Base(rel)+".umbral-"+rand.Text()[:12])
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return root.Rename(tmp, rel)
}

// maxACPRead bounds what ReadText returns: an ACP agent's whole answer is one JSON-RPC line,
// which the host reads up to 16 MiB (delta `2026-10-acp-mediation`, decision 6).
const maxACPRead = 4 << 20

// ReadText is `fs/read_text_file` for a hosted ACP agent: the raw content of target — a path
// the policy decided on, links already resolved, reached from root, the thread's write root,
// when it is inside it — or, from line (1-based), limit of its lines
// (0 is the rest). It has read_file's guards: a regular file of at most 16 MiB, opened without
// blocking, and text.
func ReadText(root, target string, line, limit int) (string, error) {
	data, err := readBounded(root, target)
	if err != nil {
		return "", err
	}
	if binary(data) {
		return "", fmt.Errorf("%s is not a text file", target)
	}
	text := string(data)
	if line > 1 || limit > 0 {
		lines := strings.SplitAfter(text, "\n")
		first := min(max(line, 1), len(lines)+1)
		last := len(lines)
		if limit > 0 {
			last = min(last, first-1+limit)
		}
		text = strings.Join(lines[first-1:max(last, first-1)], "")
	}
	if len(text) > maxACPRead {
		return "", fmt.Errorf("%s is larger than %d MiB; read it with line and limit", target, maxACPRead>>20)
	}
	return text, nil
}

// WriteText is `fs/write_text_file` for a hosted ACP agent: target's content replaced as
// write_file replaces it, through the target the policy decided on and from root, the thread's
// write root.
func WriteText(root, target, content string) error { return replace(root, target, []byte(content)) }
