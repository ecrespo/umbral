// Package gogit implements configver/ports.Repo using pure-Go github.com/go-git/go-git/v5.
// It performs strictly local repository operations with zero remotes and zero network I/O
// (Art. 4, REQ-CFG-001, DD-027).
package gogit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/ecrespo/umbral/internal/configver/domain"
)

const (
	defaultAuthorName  = "umbral"
	defaultAuthorEmail = "local@umbral.invalid"
	shortHashLen       = 8
	maxDiffFileBytes   = 1 << 20
)

// Repo is a strictly local go-git/v5 repository rooted at a single Umbral config directory.
type Repo struct {
	dir string
}

// New creates a local go-git/v5 Repo targeting dir.
func New(dir string) *Repo {
	return &Repo{dir: filepath.Clean(dir)}
}

// EnsureInit opens an existing local repository or initializes a new one, guarantees zero
// remotes exist, and ensures `.gitignore` restricts tracking to allowlisted config files.
func (r *Repo) EnsureInit(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return fmt.Errorf("configver: mkdir %s: %w", r.dir, err)
	}
	repo, err := r.openOrInit()
	if err != nil {
		return err
	}
	if err := checkNoRemotes(repo); err != nil {
		return err
	}
	ignorePath := filepath.Join(r.dir, ".gitignore")
	if _, serr := os.Stat(ignorePath); errors.Is(serr, os.ErrNotExist) {
		if werr := os.WriteFile(ignorePath, []byte(domain.DefaultGitIgnore), 0o600); werr != nil {
			return fmt.Errorf("configver: write .gitignore: %w", werr)
		}
	}
	return nil
}

// HasRemotes reports whether any remote is configured in the local `.git/config`.
func (r *Repo) HasRemotes(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	repo, err := git.PlainOpen(r.dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("configver: open repo: %w", err)
	}
	remotes, err := repo.Remotes()
	if err != nil {
		return false, fmt.Errorf("configver: inspect remotes: %w", err)
	}
	return len(remotes) > 0, nil
}

// Commit stages only the provided allowlisted relative paths (plus removals of previously
// tracked allowlisted files deleted from disk) and creates a local commit if anything changed.
func (r *Repo) Commit(ctx context.Context, files []string, message, author string) (domain.SnapshotResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.SnapshotResult{}, err
	}
	if err := r.EnsureInit(ctx); err != nil {
		return domain.SnapshotResult{}, err
	}
	repo, err := git.PlainOpen(r.dir)
	if err != nil {
		return domain.SnapshotResult{}, fmt.Errorf("configver: open repo: %w", err)
	}
	if err := checkNoRemotes(repo); err != nil {
		return domain.SnapshotResult{}, err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return domain.SnapshotResult{}, fmt.Errorf("configver: worktree: %w", err)
	}

	present := make(map[string]bool, len(files))
	sorted := make([]string, 0, len(files))
	for _, f := range files {
		if !domain.IsAllowlisted(f) {
			return domain.SnapshotResult{}, fmt.Errorf("%w: %s", domain.ErrNotAllowlisted, f)
		}
		if !present[f] {
			present[f] = true
			sorted = append(sorted, f)
		}
	}
	sort.Strings(sorted)

	// Stage existing allowlisted files.
	for _, rel := range sorted {
		if _, err := wt.Add(rel); err != nil {
			return domain.SnapshotResult{}, fmt.Errorf("configver: stage %s: %w", rel, err)
		}
	}

	// Unstage/remove previously tracked allowlisted files ONLY when they truly no longer exist
	// on disk — never remove symlinks (e.g. dotfiles-managed config.toml), which scanAllowlisted
	// intentionally skips so user symlinks survive untouched (REQ-CLI-007, REQ-CFG-001).
	headCommit, headErr := headCommitOf(repo)
	if headErr == nil && headCommit != nil {
		if tree, terr := headCommit.Tree(); terr == nil {
			_ = tree.Files().ForEach(func(f *object.File) error {
				if domain.IsAllowlisted(f.Name) && !present[f.Name] {
					full := filepath.Join(r.dir, filepath.FromSlash(f.Name))
					if _, lerr := os.Lstat(full); errors.Is(lerr, os.ErrNotExist) {
						_, _ = wt.Remove(f.Name)
					}
				}
				return nil
			})
		}
	}

	// Check if index actually differs from HEAD so identical snapshots are clean no-ops.
	changed, err := hasStagedChanges(repo, headCommit, sorted)
	if err != nil {
		return domain.SnapshotResult{}, err
	}
	if !changed && headCommit != nil {
		return domain.SnapshotResult{
			Revision: commitToRevision(headCommit),
			Created:  false,
		}, nil
	}
	if len(sorted) == 0 && headCommit == nil {
		return domain.SnapshotResult{Created: false}, nil
	}

	if strings.TrimSpace(message) == "" {
		message = "config: snapshot"
	}
	if strings.TrimSpace(author) == "" {
		author = defaultAuthorName
	}
	now := time.Now().UTC()
	sig := &object.Signature{
		Name:  author,
		Email: defaultAuthorEmail,
		When:  now,
	}
	hash, err := wt.Commit(message, &git.CommitOptions{
		Author:    sig,
		Committer: sig,
	})
	if err != nil {
		return domain.SnapshotResult{}, fmt.Errorf("configver: commit: %w", err)
	}
	c, err := repo.CommitObject(hash)
	if err != nil {
		return domain.SnapshotResult{}, fmt.Errorf("configver: read commit: %w", err)
	}
	return domain.SnapshotResult{
		Revision: commitToRevision(c),
		Created:  true,
	}, nil
}

// History returns up to limit commits from HEAD in reverse chronological order.
func (r *Repo) History(ctx context.Context, limit int) ([]domain.Revision, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	repo, err := git.PlainOpen(r.dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		return []domain.Revision{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("configver: open repo: %w", err)
	}
	ref, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return []domain.Revision{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("configver: head: %w", err)
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	iter, err := repo.Log(&git.LogOptions{From: ref.Hash()})
	if err != nil {
		return nil, fmt.Errorf("configver: log: %w", err)
	}
	defer iter.Close()

	revs := make([]domain.Revision, 0, limit)
	err = iter.ForEach(func(c *object.Commit) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		revs = append(revs, commitToRevision(c))
		if len(revs) >= limit {
			return errStopWalk
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopWalk) {
		return nil, fmt.Errorf("configver: walk log: %w", err)
	}
	return revs, nil
}

var errStopWalk = errors.New("stop")

// Diff computes a unified diff between two commits, or between a commit and the current
// allowlisted files on disk when `to` is empty.
func (r *Repo) Diff(ctx context.Context, from, to string) (domain.DiffResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.DiffResult{}, err
	}
	repo, err := git.PlainOpen(r.dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		return domain.DiffResult{From: from, To: to, Diff: ""}, nil
	}
	if err != nil {
		return domain.DiffResult{}, fmt.Errorf("configver: open repo: %w", err)
	}

	var fromCommit *object.Commit
	if strings.TrimSpace(from) == "" {
		head, herr := headCommitOf(repo)
		if errors.Is(herr, plumbing.ErrReferenceNotFound) {
			return domain.DiffResult{From: "", To: "", Diff: ""}, nil
		}
		if herr != nil {
			return domain.DiffResult{}, fmt.Errorf("configver: read head: %w", herr)
		}
		if strings.TrimSpace(to) == "" {
			// Default: if parent exists, diff parent..HEAD; otherwise diff HEAD vs working tree.
			if head.NumParents() > 0 {
				parent, perr := head.Parent(0)
				if perr == nil {
					fromCommit = parent
					to = head.Hash.String()
				}
			}
			if fromCommit == nil {
				fromCommit = head
			}
		} else {
			fromCommit = head
		}
	} else {
		fromCommit, err = resolveCommit(repo, from)
		if err != nil {
			return domain.DiffResult{}, err
		}
	}

	if strings.TrimSpace(to) != "" {
		toCommit, err := resolveCommit(repo, to)
		if err != nil {
			return domain.DiffResult{}, err
		}
		patch, err := fromCommit.Patch(toCommit)
		if err != nil {
			return domain.DiffResult{}, fmt.Errorf("configver: diff patch: %w", err)
		}
		return domain.DiffResult{
			From: fromCommit.Hash.String(),
			To:   toCommit.Hash.String(),
			Diff: patch.String(),
		}, nil
	}

	// Compare fromCommit against current working tree allowlisted files.
	fromFiles, err := readTreeFiles(fromCommit)
	if err != nil {
		return domain.DiffResult{}, err
	}
	workFiles, err := r.readWorkingAllowlisted()
	if err != nil {
		return domain.DiffResult{}, err
	}
	return domain.DiffResult{
		From: fromCommit.Hash.String(),
		To:   "WORKTREE",
		Diff: formatFileMapDiff(fromFiles, workFiles),
	}, nil
}

// ReadFilesAt reads all allowlisted config files from the given commit revision without
// modifying the working tree on disk.
func (r *Repo) ReadFilesAt(ctx context.Context, revision string) (map[string][]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	repo, err := git.PlainOpen(r.dir)
	if err != nil {
		return nil, fmt.Errorf("configver: open repo: %w", err)
	}
	c, err := resolveCommit(repo, revision)
	if err != nil {
		return nil, err
	}
	return readTreeFiles(c)
}

func (r *Repo) openOrInit() (*git.Repository, error) {
	repo, err := git.PlainOpen(r.dir)
	if err == nil {
		return repo, nil
	}
	if !errors.Is(err, git.ErrRepositoryNotExists) {
		return nil, fmt.Errorf("configver: open repo: %w", err)
	}
	repo, err = git.PlainInit(r.dir, false)
	if err != nil {
		return nil, fmt.Errorf("configver: init repo: %w", err)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(filepath.Join(r.dir, ".git"), 0o700) // #nosec G302 -- directory requires owner execute bit
	}
	return repo, nil
}

func checkNoRemotes(repo *git.Repository) error {
	remotes, err := repo.Remotes()
	if err != nil {
		return fmt.Errorf("configver: inspect remotes: %w", err)
	}
	if len(remotes) > 0 {
		return domain.ErrRemoteForbidden
	}
	return nil
}

func headCommitOf(repo *git.Repository) (*object.Commit, error) {
	ref, err := repo.Head()
	if err != nil {
		return nil, err
	}
	return repo.CommitObject(ref.Hash())
}

func resolveCommit(repo *git.Repository, rev string) (*object.Commit, error) {
	if err := domain.ValidateRevisionHash(rev); err != nil {
		return nil, err
	}
	prefix := strings.ToLower(strings.TrimSpace(rev))
	if len(prefix) == 40 {
		h := plumbing.NewHash(prefix)
		c, err := repo.CommitObject(h)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", domain.ErrRevisionNotFound, rev)
		}
		return c, nil
	}
	ref, err := repo.Head()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", domain.ErrRevisionNotFound, rev)
	}
	iter, err := repo.Log(&git.LogOptions{From: ref.Hash()})
	if err != nil {
		return nil, fmt.Errorf("configver: log: %w", err)
	}
	defer iter.Close()
	var match *object.Commit
	_ = iter.ForEach(func(c *object.Commit) error {
		if strings.HasPrefix(c.Hash.String(), prefix) {
			match = c
			return errStopWalk
		}
		return nil
	})
	if match == nil {
		return nil, fmt.Errorf("%w: %s", domain.ErrRevisionNotFound, rev)
	}
	return match, nil
}

func readTreeFiles(c *object.Commit) (map[string][]byte, error) {
	tree, err := c.Tree()
	if err != nil {
		return nil, fmt.Errorf("configver: tree: %w", err)
	}
	files := map[string][]byte{}
	err = tree.Files().ForEach(func(f *object.File) error {
		if !domain.IsAllowlisted(f.Name) {
			return nil
		}
		rc, rerr := f.Reader()
		if rerr != nil {
			return rerr
		}
		defer func() { _ = rc.Close() }()
		data, rerr := io.ReadAll(io.LimitReader(rc, maxDiffFileBytes+1))
		if rerr != nil {
			return rerr
		}
		if len(data) > maxDiffFileBytes {
			return fmt.Errorf("configver: file %s exceeds %d bytes", f.Name, maxDiffFileBytes)
		}
		files[f.Name] = data
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("configver: read tree: %w", err)
	}
	return files, nil
}

func (r *Repo) readWorkingAllowlisted() (map[string][]byte, error) {
	files := map[string][]byte{}
	candidates := []string{"config.toml", "models.toml", ".gitignore"}
	for _, sub := range []string{"rules", "agents"} {
		entries, err := os.ReadDir(filepath.Join(r.dir, sub))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			rel := sub + "/" + e.Name()
			if domain.IsAllowlisted(rel) {
				candidates = append(candidates, rel)
			}
		}
	}
	for _, rel := range candidates {
		full := filepath.Join(r.dir, filepath.FromSlash(rel))
		data, err := os.ReadFile(full) // #nosec G304 -- allowlisted config file under config root
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("configver: read %s: %w", rel, err)
		}
		files[rel] = data
	}
	return files, nil
}

func hasStagedChanges(repo *git.Repository, head *object.Commit, allowlisted []string) (bool, error) {
	if head == nil {
		return len(allowlisted) > 0, nil
	}
	headFiles, err := readTreeFiles(head)
	if err != nil {
		return false, err
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return false, fmt.Errorf("configver: read index: %w", err)
	}
	idxFiles := map[string][]byte{}
	for _, entry := range idx.Entries {
		if !domain.IsAllowlisted(entry.Name) {
			continue
		}
		blob, berr := repo.BlobObject(entry.Hash)
		if berr != nil {
			return false, fmt.Errorf("configver: read staged blob %s: %w", entry.Name, berr)
		}
		rc, rerr := blob.Reader()
		if rerr != nil {
			return false, fmt.Errorf("configver: open staged blob %s: %w", entry.Name, rerr)
		}
		data, rerr := io.ReadAll(io.LimitReader(rc, maxDiffFileBytes+1))
		_ = rc.Close()
		if rerr != nil {
			return false, fmt.Errorf("configver: read staged blob body %s: %w", entry.Name, rerr)
		}
		idxFiles[entry.Name] = data
	}
	if len(headFiles) != len(idxFiles) {
		return true, nil
	}
	for k, v := range headFiles {
		iv, ok := idxFiles[k]
		if !ok || string(iv) != string(v) {
			return true, nil
		}
	}
	return false, nil
}

func commitToRevision(c *object.Commit) domain.Revision {
	h := c.Hash.String()
	short := h
	if len(short) > shortHashLen {
		short = short[:shortHashLen]
	}
	files := []string{}
	if stats, err := c.Stats(); err == nil {
		for _, s := range stats {
			files = append(files, s.Name)
		}
	}
	sort.Strings(files)
	return domain.Revision{
		Hash:        h,
		ShortHash:   short,
		Message:     strings.TrimSpace(c.Message),
		Author:      c.Author.Name,
		TimestampMs: c.Author.When.UnixMilli(),
		Files:       files,
	}
}

func formatFileMapDiff(a, b map[string][]byte) string {
	seen := map[string]bool{}
	keys := make([]string, 0, len(a)+len(b))
	for k := range a {
		seen[k] = true
		keys = append(keys, k)
	}
	for k := range b {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	var out strings.Builder
	for _, k := range keys {
		av := string(a[k])
		bv := string(b[k])
		if av == bv {
			continue
		}
		fmt.Fprintf(&out, "--- a/%s\n+++ b/%s\n", k, k)
		if av != "" {
			for _, line := range strings.Split(strings.TrimSuffix(av, "\n"), "\n") {
				fmt.Fprintf(&out, "-%s\n", line)
			}
		}
		if bv != "" {
			for _, line := range strings.Split(strings.TrimSuffix(bv, "\n"), "\n") {
				fmt.Fprintf(&out, "+%s\n", line)
			}
		}
	}
	return out.String()
}
