package workspaces

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The line a restored pane shows is the one place REQ-TERM-011 can be broken by a single
// character. `shellLine` renders a stored argv as text to be *typed* at a prompt, and a
// trailing newline turns that text into an instruction: the shell reads the line, runs it,
// and a restart has re-executed a command on its own — `terraform apply`, `make deploy` or
// whatever the pane happened to hold, unattended, possibly after a crash that command caused.
//
// The integration tests cannot see this. They assert that the rendered line *contains* the
// command, which a newline satisfies, and their terminals are fakes that never execute
// anything. So the property lives here, against the function that decides it.

// TestShellLineNeverEndsALine_REQ_TERM_011 is the requirement reduced to its one character.
//
// Two properties, because a line ending is dangerous in two different ways. A *trailing* one
// submits the command: the PTY's line discipline reads it as Enter and the shell runs what
// was typed, which is the failure the delta exists to prevent. One *inside* an argument is
// contained by the quoting — the submitted line has an open quote, so the shell continues at
// PS2 instead of executing — but the containment is a property of `quoteForShell`, so this
// asserts that an ordinary command carries no line ending at all and leaves the quoted case
// to `TestShellLineQuotesALineEndingIntoOneWord`.
func TestShellLineNeverEndsALine_REQ_TERM_011(t *testing.T) {
	t.Parallel()

	// Commands a person would actually store. Nothing here has a line ending in it, so
	// the rendering must have none either — an assertion that fails on any code that adds
	// one, wherever it adds it.
	ordinary := [][]string{
		{"ls"},
		{"terraform", "apply"},
		{"make", "deploy"},
		{"sh", "-c", "echo hello"},
		{"sh", "-c", "echo 'quo'te"}, // the quote that has to be re-quoted
		{"cmd", ""},                  // an empty argument still renders as a word
	}
	for _, argv := range ordinary {
		line := shellLine(argv)
		if strings.ContainsAny(line, "\n\r") {
			t.Errorf("shellLine(%q) = %q: it contains a line ending the command did not "+
				"have, so the shell would run it. REQ-TERM-011 says a stored command is "+
				"shown, never executed.", argv, line)
		}
	}

	// And nothing ever ends one, whatever the argv held. This is the property the whole
	// requirement reduces to: the text sits on the command line waiting for the user's
	// own Enter.
	withEndings := append([][]string{
		{"printf", "a\nb"},
		{"printf", "a\rb"},
		{"sh", "-c", "echo x\nrm -rf /tmp/x"},
	}, ordinary...)
	for _, argv := range withEndings {
		line := shellLine(argv)
		if line == "" {
			t.Errorf("shellLine(%q) rendered nothing", argv)
			continue
		}
		if last := line[len(line)-1]; last == '\n' || last == '\r' {
			t.Errorf("shellLine(%q) = %q: it ends a line, so the shell submits it. "+
				"REQ-TERM-011 forbids a restart running a stored command on its own.",
				argv, line)
		}
	}
}

// TestShellLineQuotesALineEndingIntoOneWord is the other half of the same property.
//
// A newline may legitimately appear *inside* an argument — `printf 'a<newline>b'` is an
// ordinary command — and the rendering has to keep it from reaching the shell as a line
// ending. Single quotes once did that, by leaving the shell an unterminated word, until the
// 2026-11-30 audit (L10) showed that a Ctrl-U before it erases the quote: the line editor acts
// on every control byte, quoted or not. So the argument is written in ANSI-C quoting,
// `$'a\nb'`, which bash and zsh read as the same word and which types no control byte at all.
// Asserting the exact text, and not merely the absence of a newline, is what stops a future
// "fix" that strips the character and silently changes the user's command.
func TestShellLineQuotesALineEndingIntoOneWord(t *testing.T) {
	t.Parallel()

	if line, want := shellLine([]string{"printf", "a\nb"}), `printf $'a\nb'`; line != want {
		t.Errorf("shellLine(printf a<newline>b) = %q, want %q: the argument whole, its newline escaped", line, want)
	}
}

// TestAPendingLineTypesNoControlCharacter_REQ_TERM_011 is L10's property at the function that
// decides it: whatever an argv holds, the line typed at the prompt holds no control character
// (C0, DEL or C1), and each argument is still one word with its bytes intact — ANSI-C quoted,
// with a quote and a backslash escaped. A bash test drives the same line through a real line
// editor (internal/workspaces/integration).
func TestAPendingLineTypesNoControlCharacter_REQ_TERM_011(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		argv []string
		want string
	}{
		{[]string{"true", "\x15touch m\r"}, `true $'\x15touch m\r'`},
		{[]string{"echo", "a\tb"}, `echo $'a\tb'`},
		{[]string{"echo", "\x1b[2J", "\x7f"}, `echo $'\x1b[2J' $'\x7f'`},
		{[]string{"echo", "it's \\ \x01"}, `echo $'it\'s \\ \x01'`},
		{[]string{"echo", "c1\u0085é"}, `echo $'c1\xc2\x85é'`},
		{[]string{"echo", "rtl\u202eexe.txt"}, `echo $'rtl\xe2\x80\xaeexe.txt'`},
		{[]string{"echo", "a\u2028b"}, `echo $'a\xe2\x80\xa8b'`},
		{[]string{"echo", "plain words"}, `echo 'plain words'`},
	} {
		line := shellLine(c.argv)
		if line != c.want {
			t.Errorf("shellLine(%q) = %q, want %q", c.argv, line, c.want)
		}
		if i := strings.IndexFunc(line, typedUnsafe); i >= 0 {
			t.Errorf("shellLine(%q) = %q types the control character %U", c.argv, line, []rune(line[i:])[0])
		}
	}
}

// TestShellLineRendersWhatTheUserWouldType keeps the text readable, which is the other thing
// REQ-TERM-011 asks for: the command is "left visible in the pane" for a person to read,
// decide on and press Enter. Quoting every word would satisfy the safety property and defeat
// the purpose.
func TestShellLineRendersWhatTheUserWouldType(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		argv []string
		want string
	}{
		{[]string{"ls", "-la", "/tmp"}, "ls -la /tmp"},
		{[]string{"git", "commit", "-m", "fix"}, "git commit -m fix"},
		{[]string{"sh", "-c", "echo hi"}, "sh -c 'echo hi'"},
		{[]string{"echo", "it's"}, `echo 'it'\''s'`},
		{[]string{"cmd", ""}, "cmd ''"},
	} {
		if got := shellLine(tc.argv); got != tc.want {
			t.Errorf("shellLine(%q) = %q, want %q", tc.argv, got, tc.want)
		}
	}
}

// TestAPendingLineIsTheSameArgvInTheShell checks the ANSI-C rendering against the shells that
// read it: bash and zsh, where installed, given the rendered words, see the argv that was
// stored, byte for byte.
func TestAPendingLineIsTheSameArgvInTheShell(t *testing.T) {
	t.Parallel()

	argv := []string{"\x15touch m\r", "it's \\ \x01", "c1\u0085é", "a\nb", "\x1b[2J\x7f", "r\u202e\u2028", "plain words"}
	words := strings.TrimPrefix(shellLine(append([]string{"x"}, argv...)), "x ")
	ran := 0
	for _, sh := range []string{"bash", "zsh"} {
		path, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		// A pane may have no locale at all; the rendering must not depend on one.
		for _, locale := range []string{"C", "C.UTF-8"} {
			cmd := exec.CommandContext(t.Context(), path, "-f", "-c", `for a in `+words+`; do printf '%s\0' "$a"; done`)
			cmd.Env = append(os.Environ(), "LC_ALL="+locale)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("%s under %s: %v", sh, locale, err)
			}
			if got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"); !slices.Equal(got, argv) {
				t.Errorf("%s under LC_ALL=%s read %q, want %q", sh, locale, got, argv)
			}
		}
		ran++
	}
	if ran == 0 {
		t.Skip("neither bash nor zsh is installed")
	}
}
