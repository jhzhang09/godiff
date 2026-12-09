package main

import (
	"fmt"
	"strings"
)

// completionFlags are godiff's long flags, for shell completions. Keep in
// step with parseArgs and the usage text: completions promise the same
// interface the parser accepts.
var completionFlags = []string{
	"--commit", "--branch", "--range", "--pr", "--mr", "--plan",
	"--agent", "--walkthrough", "-w", "--share", "--cwd",
	"--walkthrough-file", "--walkthrough-session", "--completions",
	"--help", "-h",
}

var completionAgents = []string{"claude", "codex", "opencode", "pi", "agy"}
var completionShells = []string{"bash", "fish", "zsh"}

// completionsScript returns the completion script for shell (bash, fish
// or zsh): flags and their values, file arguments, and git refs for the
// ref argument, completed from the repository in the current directory.
func completionsScript(shell string) (string, error) {
	switch shell {
	case "bash":
		return bashCompletions(), nil
	case "fish":
		return fishCompletions(), nil
	case "zsh":
		return zshCompletions(), nil
	}
	return "", fmt.Errorf("unknown shell %q (want bash, fish or zsh)", shell)
}

func bashCompletions() string {
	return `# bash completion for godiff
_godiff_refs() {
    git rev-parse --show-toplevel >/dev/null 2>&1 || return 0
    { git branch --format='%(refname:short)'; git tag --list; git log --format=%H -n 50 2>/dev/null | cut -c1-12; } 2>/dev/null | sort -u
}
_godiff() {
    local cur prev
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    case "$prev" in
        --agent) COMPREPLY=( $(compgen -W "` + strings.Join(completionAgents, " ") + `" -- "$cur") ); return ;;
        --completions) COMPREPLY=( $(compgen -W "` + strings.Join(completionShells, " ") + `" -- "$cur") ); return ;;
        --branch|--commit) COMPREPLY=( $(compgen -W "$( _godiff_refs )" -- "$cur") ); return ;;
        --plan|--share|--walkthrough-file) _filedir; return ;;
        --cwd) _filedir -d; return ;;
    esac
    if [[ "$cur" == -* ]]; then
        COMPREPLY=( $(compgen -W "` + strings.Join(completionFlags, " ") + `" -- "$cur") )
        return
    fi
    COMPREPLY=( $(compgen -W "$( _godiff_refs )" -- "$cur") )
}
complete -F _godiff godiff
`
}

func fishCompletions() string {
	return `# fish completion for godiff
function __godiff_refs
    git branch --format='%(refname:short)' 2>/dev/null
    git tag --list 2>/dev/null
    git log --format=%H -n 50 2>/dev/null | string sub -s 1-12
end
complete -c godiff --no-files
complete -c godiff -s w -l walkthrough -d 'Open in AI Walkthrough mode'
complete -c godiff -s h -l help -d 'Show help'
complete -c godiff -l commit -r -d 'Review a commit' -a '(__godiff_refs)'
complete -c godiff -l branch -r -d 'Compare with branch' -a '(__godiff_refs)'
complete -c godiff -l range -r -d 'Compare a range (a..b)'
complete -c godiff -l pr -r -d 'Review a GitHub PR'
complete -c godiff -l mr -r -d 'Review a GitLab MR'
complete -c godiff -l plan -r -d 'Review a plan file'
complete -c godiff -l agent -r -d 'AI agent' -a '` + strings.Join(completionAgents, " ") + `'
complete -c godiff -l share -r -d 'Export shareable HTML'
complete -c godiff -l cwd -r -d 'Working directory'
complete -c godiff -l walkthrough-file -r -d 'Authored walkthrough JSON file'
complete -c godiff -l walkthrough-session -r -d 'Agent session id'
complete -c godiff -l completions -r -d 'Print shell completions' -a '` + strings.Join(completionShells, " ") + `'
complete -c godiff -a '(__godiff_refs)'
`
}

func zshCompletions() string {
	return `#compdef godiff
_godiff_refs() {
    local -a refs
    refs=(${(f)"$(git branch --format='%(refname:short)' 2>/dev/null)"})
    refs+=(${(f)"$(git tag --list 2>/dev/null)"})
    refs+=(${(f)"$(git log --format=%H -n 50 2>/dev/null | cut -c1-12)"})
    compadd -- $refs
}
_godiff() {
    _arguments \
        '(-h --help)'{-h,--help}'[show help]' \
        '(-w --walkthrough)'{-w,--walkthrough}'[open in AI Walkthrough mode]' \
        '--commit[review a commit]:ref:_godiff_refs' \
        '--branch[compare with branch]:branch:_godiff_refs' \
        '--range[compare a range]:range:' \
        '--pr[review a GitHub PR]:number:' \
        '--mr[review a GitLab MR]:number:' \
        '--plan[review a plan file]:file:_files' \
        '--agent[AI agent]:agent:(` + strings.Join(completionAgents, " ") + `)' \
        '--share[export shareable HTML]:file:_files' \
        '--cwd[working directory]:dir:_files -/' \
        '--walkthrough-file[authored walkthrough JSON]:file:_files' \
        '--walkthrough-session[agent session id]:id:' \
        '--completions[print shell completions]:shell:(` + strings.Join(completionShells, " ") + `)' \
        '*:ref:_godiff_refs'
}
_godiff "$@"
`
}
