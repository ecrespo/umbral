# Umbral shell integration for zsh (REQ-BLK-005).
#
# Injected by pointing ZDOTDIR at a directory holding this file. zsh then reads this
# instead of the user's own .zshrc, so the first thing it does is restore ZDOTDIR and load
# the real configuration. Everything after that is added on top, which is what keeps a
# custom prompt working.
#
# It emits, per API Spec §7 and REQ-BLK-001/002:
#   OSC 133;A            prompt start
#   OSC 133;B            prompt end, user input begins
#   OSC 633;E;<cmdline>  the command line about to run
#   OSC 133;C            command started, the daemon opens a block here
#   OSC 133;D;<exit>     command finished, the daemon closes the block
#   OSC 7;file://host/cwd working directory

# Restore the user's ZDOTDIR before sourcing anything, so their configuration sees the
# value it expects rather than Umbral's temporary directory.
__umbral_bootstrap_zdotdir="${ZDOTDIR-}"
if [[ -n "${UMBRAL_ZDOTDIR-}" ]]; then
	ZDOTDIR="${UMBRAL_ZDOTDIR}"
else
	unset ZDOTDIR
fi
unset UMBRAL_ZDOTDIR

# macOS /etc/zshrc runs before this file and initializes HISTFILE=${ZDOTDIR:-$HOME}/.zsh_history
# while ZDOTDIR still points at Umbral's temporary bootstrap directory. Restore HISTFILE to the
# user's real ZDOTDIR/HOME before sourcing their .zshrc so command history loads and persists.
if [[ -n "${__umbral_bootstrap_zdotdir}" && "${HISTFILE-}" == "${__umbral_bootstrap_zdotdir}/"* ]]; then
	HISTFILE="${ZDOTDIR:-$HOME}/${HISTFILE#"${__umbral_bootstrap_zdotdir}/"}"
fi
unset __umbral_bootstrap_zdotdir

# zsh already read .zshenv from the original ZDOTDIR before this file, so only .zshrc has
# to be loaded here.
if [[ -f "${ZDOTDIR:-$HOME}/.zshrc" ]]; then
	source "${ZDOTDIR:-$HOME}/.zshrc"
fi

[[ -o interactive ]] || return 0

# Guard against a second injection.
if [[ -n "${__umbral_active-}" ]]; then
	return 0
fi
typeset -g __umbral_active=1

typeset -g __umbral_hostname="${HOST:-${HOSTNAME:-localhost}}"

# A session the daemon owns for a thread's agent turns PROMPT_SP off. Its mark, spaces and
# carriage return before each prompt erase a last line printed without a newline from what
# run_command returns. Nobody types into these sessions, so nothing is lost; a user's own
# pane keeps the option. It is set after the user's rc, and again in precmd and preexec in
# case a framework turns it back on from a hook: zsh writes the mark before it runs precmd, so
# a hook appended after ours (a lazy loader) is undone by preexec, which runs after every
# precmd hook and just before the command whose output matters.
#
# It also turns interactive_comments on, so a line reads as the destructive floor's bash parser
# reads it: without the option an interactive zsh takes `#` for a word, and `true # ; rm -rf x`
# runs the rm bash reads as a comment (T-HRD-25). Set again in precmd, before the next line is
# read; preexec runs after the line is parsed, too late for it. A precmd hook appended after
# ours could still turn it off; the floor reads every comment as zsh without the option would,
# so this is defence in depth, not the guard.
if [[ -n "${UMBRAL_AGENT_SESSION-}" ]]; then
	typeset -g __umbral_agent_session=1
	unsetopt PROMPT_SP
	setopt INTERACTIVE_COMMENTS
	export PAGER=cat GIT_PAGER=cat GH_PAGER=cat GH_PROMPT_DISABLED=1 MANPAGER=cat SYSTEMD_PAGER=cat AWS_PAGER="" GIT_TERMINAL_PROMPT=0 PIP_NO_INPUT=1 LESS="-FRX"
fi

# __umbral_esc writes an OSC sequence terminated by BEL.
__umbral_esc() { printf '\033]%s\007' "$1" }

# __umbral_cwd reports the working directory as a file URL (OSC 7). zsh's :gs modifiers do
# the small amount of escaping that actually matters for a URL.
__umbral_cwd() {
	local path="${PWD}"
	path="${path:gs/ /%20}"
	path="${path:gs/?/%3F}"
	path="${path:gs/#/%23}"
	__umbral_esc "7;file://${__umbral_hostname}${path}"
}

# preexec receives the command line zsh is about to run, so unlike bash there is no trap to
# guard and no history to consult.
__umbral_preexec() {
	[[ -n "${__umbral_agent_session-}" ]] && unsetopt PROMPT_SP
	__umbral_esc "633;E;$1"
	__umbral_esc "133;C"
	__umbral_in_command=1
}

# __umbral_save_status captures $? before any other precmd hook can overwrite it.
#
# zsh runs precmd_functions in order and each leaves $? set to its own result, so a hook
# registered after Starship's sees Starship's status instead of the command's. The markers,
# on the other hand, have to be applied after the framework has rewritten PROMPT. The two
# halves therefore sit at opposite ends of precmd_functions.
__umbral_save_status() {
	__umbral_status=$?
	return "${__umbral_status}"
}

# precmd runs before each prompt, using the exit code captured above.
__umbral_precmd() {
	local exit_code="${__umbral_status-$?}"
	if [[ -n "${__umbral_in_command-}" ]]; then
		__umbral_esc "133;D;${exit_code}"
		unset __umbral_in_command
	fi
	__umbral_cwd
	__umbral_mark_prompt
	if [[ -n "${__umbral_agent_session-}" ]]; then
		unsetopt PROMPT_SP
		setopt INTERACTIVE_COMMENTS
	fi
	return 0
}

# __umbral_mark_prompt wraps PROMPT every prompt rather than once: powerlevel10k and
# starship rewrite it on each prompt, so a one-time wrap is lost after the first command.
# %{...%} marks the sequence as zero-width so it does not corrupt line wrapping.
__umbral_mark_prompt() {
	[[ "${PROMPT}" == *$'\033]133;A'* ]] && return 0
	PROMPT="%{$(__umbral_esc '133;A')%}${PROMPT}%{$(__umbral_esc '133;B')%}"
}

autoload -Uz add-zsh-hook
add-zsh-hook precmd __umbral_precmd
add-zsh-hook preexec __umbral_preexec

# add-zsh-hook only appends, so the capture half is placed by hand. The filter keeps a
# second injection from registering it twice.
precmd_functions=(__umbral_save_status ${precmd_functions:#__umbral_save_status})

# Announce immediately, before the first prompt, so REQ-BLK-003's five-second window is not
# spent waiting on a slow prompt framework.
__umbral_esc "133;A"
__umbral_cwd
