package cli

import "strings"

const startOptions = `  -d, --screen    Keep the screen on too
  --flags text    Advanced: exact caffeinate flags, e.g. dims. Replaces the preset.
  --while text    Stay awake until this app or PID exits, e.g. claude, cursor, 4242
`

const globalOptions = `  --completions sh|bash|fish|zsh  Generate a completion script for a specific shell.
  -h, --help                      Show the help documentation for a command.
  --version                       Show the version of the application.
`

// help is the help text for sub, or for latte itself when sub is "".
func help(sub, version string) string {
	var b strings.Builder
	b.WriteString("latte " + version + "\n\n")
	switch sub {
	case "on":
		b.WriteString("Keep your Mac awake until you turn it off.\n\nUSAGE\n  latte on [options]\n\nOPTIONS\n" + startOptions)
	case "off":
		b.WriteString("Stop caffeinate, including a session another app started.\n\nUSAGE\n  latte off\n")
	case "status":
		b.WriteString("Show the running caffeinate session.\n\nUSAGE\n  latte status\n")
	default:
		b.WriteString(`Keep your Mac awake with caffeinate.

USAGE
  latte                     Open the dashboard, or show status outside a terminal
  latte <n>s|m|h [options]  Keep your Mac awake for a while, e.g. latte 30m
  latte on [options]        Keep your Mac awake until you turn it off
  latte off                 Stop caffeinate
  latte status              Show the running session

OPTIONS for on and <n>s|m|h
` + startOptions + `
ENVIRONMENT
  LATTE_FLAGS     Flags added to every preset, e.g. -u
`)
	}
	b.WriteString("\nGLOBAL OPTIONS\n" + globalOptions)
	return b.String()
}

// completions is a completion script for shell, one of shells.
func completions(shell string) string {
	switch shell {
	case "zsh":
		return zshCompletions
	case "fish":
		return fishCompletions
	default:
		return bashCompletions
	}
}

const bashCompletions = `_latte() {
    local cur prev cmd word opts
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    case "${prev}" in
        --completions) COMPREPLY=( $(compgen -W "sh bash fish zsh" -- "${cur}") ); return 0 ;;
        --flags|--while) COMPREPLY=(); return 0 ;;
    esac
    cmd=""
    for word in "${COMP_WORDS[@]:1:COMP_CWORD-1}"; do
        case "${word}" in
            on|off|status) cmd="${word}"; break ;;
            [0-9]*[smhSMH]) cmd="on"; break ;;
        esac
    done
    case "${cmd}" in
        on) opts="-d --screen --flags --while -h --help --version" ;;
        off|status) opts="-h --help --version" ;;
        *) opts="on off status --completions -h --help --version" ;;
    esac
    COMPREPLY=( $(compgen -W "${opts}" -- "${cur}") )
    return 0
}
complete -F _latte -o default latte
`

const zshCompletions = `#compdef latte

_latte() {
    local -a commands start_options
    commands=(
        'on:Keep your Mac awake until you turn it off'
        'off:Stop caffeinate'
        'status:Show the running session'
    )
    start_options=(
        '(-d --screen)'{-d,--screen}'[Keep the screen on too]'
        '--flags[Exact caffeinate flags, e.g. dims]:flags:'
        '--while[Stay awake until this app or PID exits]:app or PID:'
    )
    _arguments -C \
        '--completions[Generate a completion script]:shell:(sh bash fish zsh)' \
        '(-h --help)'{-h,--help}'[Show help]' \
        '--version[Show the version]' \
        '1: :->command' \
        '*:: :->args'
    case $state in
        command) _describe 'command' commands ;;
        args)
            case $words[1] in
                on|<->[smhSMH]) _arguments $start_options ;;
            esac
            ;;
    esac
}

if [ "$funcstack[1]" = "_latte" ]; then
    _latte "$@"
else
    compdef _latte latte
fi
`

const fishCompletions = `complete -c latte -f
complete -c latte -n __fish_use_subcommand -a on -d 'Keep your Mac awake until you turn it off'
complete -c latte -n __fish_use_subcommand -a off -d 'Stop caffeinate'
complete -c latte -n __fish_use_subcommand -a status -d 'Show the running session'
complete -c latte -n __fish_use_subcommand -l completions -x -a 'sh bash fish zsh' -d 'Generate a completion script'
complete -c latte -s h -l help -d 'Show help'
complete -c latte -l version -d 'Show the version'
complete -c latte -n '__fish_seen_subcommand_from on' -s d -l screen -d 'Keep the screen on too'
complete -c latte -n '__fish_seen_subcommand_from on' -l flags -x -d 'Exact caffeinate flags, e.g. dims'
complete -c latte -n '__fish_seen_subcommand_from on' -l while -x -d 'Stay awake until this app or PID exits'
`
