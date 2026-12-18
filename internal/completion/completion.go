// Package completion generates shell completion scripts for ashore.
package completion

import (
	"errors"
	"fmt"
	"strings"
)

// Shell identifies a supported shell for completion generation.
type Shell string

const (
	Zsh  Shell = "zsh"
	Bash Shell = "bash"
	Fish Shell = "fish"
)

// SupportedShells lists the shells supported by Generate.
var SupportedShells = []Shell{Zsh, Bash, Fish}

// ErrUnsupportedShell is returned when Generate is asked for an unknown shell.
var ErrUnsupportedShell = errors.New("unsupported shell")

// ConfigKey describes a valid key for `ashore config set`.
type ConfigKey struct {
	Name    string
	Summary string
}

// ConfigKeys lists the valid keys accepted by `ashore config set`.
var ConfigKeys = []ConfigKey{
	{Name: "memory", Summary: "memory limit (e.g. auto, 2048, 4g)"},
	{Name: "image", Summary: "guest OCI image (default docker:dind)"},
	{Name: "volume", Summary: "ext4 volume name for /var/lib/docker"},
	{Name: "auto-publish", Summary: "automatically publish container ports on 127.0.0.1"},
	{Name: "menu", Summary: "show the menu bar status item"},
	{Name: "socket", Summary: "host Unix socket path"},
	{Name: "volume-dir", Summary: "directory storing ext4 volumes"},
	{Name: "cache-dir", Summary: "directory storing cached OCI layers"},
	{Name: "k8s", Summary: "start Kubernetes automatically with ashore start"},
	{Name: "k8s.image", Summary: "k3s guest OCI image"},
	{Name: "k8s.volume", Summary: "ext4 volume name for /var/lib/rancher"},
	{Name: "k8s.port", Summary: "Kubernetes API server loopback port (default 6443)"},
	{Name: "k8s.memory", Summary: "Kubernetes memory limit (e.g. auto, 2048, 4g)"},
	{Name: "k8s.auto-publish", Summary: "automatically publish k3s TCP ports on 127.0.0.1"},
}

// CommandSpec describes a public top-level ashore command.
type CommandSpec struct {
	Name    string
	Summary string
}

// Generate returns a shell completion script for shell using the given public
// top-level commands. Any hidden internal commands (prefixed with "__") are
// automatically excluded.
func Generate(shell string, cmds []CommandSpec) (string, error) {
	pub := filterPublicCommands(cmds)
	switch Shell(shell) {
	case Zsh:
		return generateZsh(pub), nil
	case Bash:
		return generateBash(pub), nil
	case Fish:
		return generateFish(pub), nil
	default:
		return "", fmt.Errorf("%w %q (expected zsh, bash, or fish)", ErrUnsupportedShell, shell)
	}
}

func filterPublicCommands(cmds []CommandSpec) []CommandSpec {
	out := make([]CommandSpec, 0, len(cmds))
	seen := make(map[string]struct{}, len(cmds))
	for _, c := range cmds {
		name := strings.TrimSpace(c.Name)
		if name == "" || strings.HasPrefix(name, "__") {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, CommandSpec{
			Name:    name,
			Summary: collapseWhitespace(c.Summary),
		})
	}
	return out
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func escapeSingleQuote(s string) string {
	return strings.ReplaceAll(s, "'", `'\''`)
}

func escapeFishSingleQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, "'", `\'`)
}

func generateZsh(cmds []CommandSpec) string {
	var b strings.Builder

	b.WriteString("#compdef ashore\n\n")
	b.WriteString("_ashore() {\n")
	b.WriteString("    local -a commands\n")
	b.WriteString("    commands=(\n")
	for _, c := range cmds {
		if c.Summary != "" {
			fmt.Fprintf(&b, "        '%s:%s'\n", escapeSingleQuote(c.Name), escapeSingleQuote(c.Summary))
		} else {
			fmt.Fprintf(&b, "        '%s'\n", escapeSingleQuote(c.Name))
		}
	}
	b.WriteString("    )\n\n")
	b.WriteString(`    local curcontext="$curcontext" state line
    typeset -A opt_args

    _arguments -C \
        '(-h --help)'{-h,--help}'[show help]' \
        '(-v --version)'{-v,--version}'[print version information]' \
        '1:command:->command' \
        '*::arg:->args'

    case "$state" in
        command)
            _describe -t commands 'ashore command' commands
            ;;
        args)
            case "${line[1]}" in
                start|restart)
                    _arguments \
                        '--no-menu[do not launch the menu bar status item]' \
                        '--no-context[do not create or switch the Docker CLI context]' \
                        '--k8s[also start Kubernetes (k3s)]' \
                        '(-v --verbose)'{-v,--verbose}'[stream engine startup logs]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                stop)
                    _arguments \
                        '--force[force-kill the engine immediately]' \
                        '--keep-menu[leave the menu bar icon running]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                status)
                    _arguments \
                        '--json[print status as JSON]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                k8s)
                    _ashore_k8s
                    ;;
                mount)
                    _ashore_mount
                    ;;
                config)
                    _ashore_config
                    ;;
                completion)
                    _ashore_completion
                    ;;
                use|doctor|version)
                    _arguments \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                logs)
                    _arguments \
                        '(-f --follow)'{-f,--follow}'[follow log output]' \
                        '(-n --tail)'{-n,--tail}'[number of recent lines to show]:lines:' \
                        '--all[show the entire log file]' \
                        '--menu[show the menu bar log instead of the engine log]' \
                        '--k8s[show the Kubernetes log instead of the engine log]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                reset)
                    _arguments \
                        '--cache[also remove cached engine OCI image layers]' \
                        '--all[remove the entire state directory and the "ashore" Docker context]' \
                        '(-y --yes)'{-y,--yes}'[skip confirmation prompt]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
            esac
            ;;
    esac
}

_ashore_k8s() {
    local -a subcommands
    subcommands=(
        'start:start k3s and configure the "ashore" kubectl context'
        'stop:stop k3s'
        'restart:restart k3s'
        'status:show Kubernetes status'
        'logs:show Kubernetes logs'
        'load:load Docker image(s) from Ashore into k3s'
        'use:switch the active kubectl context to "ashore"'
        'kubeconfig:print the k3s kubeconfig path'
        'net:manage *.ashore.local L4 service networking'
        'reset:stop k3s and wipe only Kubernetes cluster state'
    )

    local curcontext="$curcontext" state line
    typeset -A opt_args

    _arguments -C \
        '(-h --help)'{-h,--help}'[show help]' \
        '1:subcommand:->subcommand' \
        '*::arg:->args'

    case "$state" in
        subcommand)
            _describe -t subcommands 'k8s subcommand' subcommands
            ;;
        args)
            case "${line[1]}" in
                start|restart)
                    _arguments \
                        '--no-kubeconfig[do not merge or switch the kubectl context]' \
                        '(-v --verbose)'{-v,--verbose}'[stream Kubernetes startup logs]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                stop)
                    _arguments \
                        '--force[force-kill Kubernetes immediately]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                status)
                    _arguments \
                        '--json[print status as JSON]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                logs)
                    _arguments \
                        '(-f --follow)'{-f,--follow}'[follow log output]' \
                        '(-n --tail)'{-n,--tail}'[number of recent lines to show]:lines:' \
                        '--all[show the entire log file]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                load)
                    _arguments \
                        '(-h --help)'{-h,--help}'[show help]' \
                        '*:image:'
                    ;;
                use|kubeconfig)
                    _arguments \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                net)
                    local -a net_cmds=(
                        'enable:enable *.ashore.local L4 service routing and ports 80/443'
                        'disable:remove *.ashore.local system network configuration'
                        'status:show whether *.ashore.local L4 networking is enabled'
                    )
                    _describe -t subcommands 'net subcommand' net_cmds
                    ;;
                reset)
                    _arguments \
                        '(-y --yes)'{-y,--yes}'[skip confirmation prompt]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
            esac
            ;;
    esac
}

_ashore_mount() {
    local -a subcommands
    subcommands=(
        'ls:list configured host mounts'
        'add:expose a host directory inside the sandbox'
        'rm:remove a configured mount'
    )

    local curcontext="$curcontext" state line
    typeset -A opt_args

    _arguments -C \
        '(-h --help)'{-h,--help}'[show help]' \
        '1:subcommand:->subcommand' \
        '*::arg:->args'

    case "$state" in
        subcommand)
            _describe -t subcommands 'mount subcommand' subcommands
            ;;
        args)
            case "${line[1]}" in
                ls|list)
                    _arguments \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                add)
                    _arguments \
                        '--restart[restart Ashore if running to apply immediately]' \
                        '(-h --help)'{-h,--help}'[show help]' \
                        '1:host directory:_directories'
                    ;;
                rm|remove)
                    _arguments \
                        '--restart[restart Ashore if running to apply immediately]' \
                        '(-h --help)'{-h,--help}'[show help]' \
                        '1:path:_directories'
                    ;;
            esac
            ;;
    esac
}

_ashore_config() {
    local -a subcommands
    subcommands=(
        'show:print effective configuration'
        'set:update a setting'
        'edit:open config.json in $EDITOR and validate on exit'
        'path:print the config.json path'
    )

    local curcontext="$curcontext" state line
    typeset -A opt_args

    _arguments -C \
        '--json[print configuration as JSON]' \
        '(-h --help)'{-h,--help}'[show help]' \
        '1:subcommand:->subcommand' \
        '*::arg:->args'

    case "$state" in
        subcommand)
            _describe -t subcommands 'config subcommand' subcommands
            ;;
        args)
            case "${line[1]}" in
                show)
                    _arguments \
                        '--json[print configuration as JSON]' \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
                set)
                    _ashore_config_set
                    ;;
                edit|path)
                    _arguments \
                        '(-h --help)'{-h,--help}'[show help]'
                    ;;
            esac
            ;;
    esac
}

_ashore_config_set() {
    local -a keys
    keys=(
`)
	for _, k := range ConfigKeys {
		fmt.Fprintf(&b, "        '%s:%s'\n", escapeSingleQuote(k.Name), escapeSingleQuote(k.Summary))
	}
	b.WriteString(`    )

    local curcontext="$curcontext" state line
    typeset -A opt_args

    _arguments -C \
        '--restart[restart Ashore if running to apply immediately]' \
        '(-h --help)'{-h,--help}'[show help]' \
        '1:key:->key' \
        '2:value:->value'

    case "$state" in
        key)
            _describe -t keys 'config key' keys
            ;;
        value)
            case "${line[1]}" in
                auto-publish|autopublish|menu|k8s|k8s.enabled|kubernetes|k8s.auto-publish|k8s.autopublish)
                    _values 'boolean' 'true' 'false'
                    ;;
                volume-dir|volumedir|cache-dir|cachedir)
                    _directories
                    ;;
                socket)
                    _files
                    ;;
            esac
            ;;
    esac
}

_ashore_completion() {
    local -a shells
    shells=(
        'zsh:generate zsh completion script'
        'bash:generate bash completion script'
        'fish:generate fish completion script'
    )

    local curcontext="$curcontext" state line
    typeset -A opt_args

    _arguments -C \
        '(-h --help)'{-h,--help}'[show help]' \
        '1:shell:->shell'

    case "$state" in
        shell)
            _describe -t shells 'shell' shells
            ;;
    esac
}

if [ "$funcstack[1]" = "_ashore" ]; then
    _ashore "$@"
else
    compdef _ashore ashore
fi
`)

	return b.String()
}

func generateBash(cmds []CommandSpec) string {
	cmdNames := make([]string, 0, len(cmds))
	for _, c := range cmds {
		cmdNames = append(cmdNames, c.Name)
	}
	keyNames := make([]string, 0, len(ConfigKeys))
	for _, k := range ConfigKeys {
		keyNames = append(keyNames, k.Name)
	}

	var b strings.Builder
	b.WriteString("# bash completion for ashore\n\n")
	b.WriteString("_ashore_completions() {\n")
	b.WriteString("    local cur prev cword\n")
	b.WriteString("    cur=\"${COMP_WORDS[COMP_CWORD]}\"\n")
	b.WriteString("    prev=\"${COMP_WORDS[COMP_CWORD-1]}\"\n")
	b.WriteString("    cword=$COMP_CWORD\n\n")
	fmt.Fprintf(&b, "    local commands='%s'\n", escapeSingleQuote(strings.Join(cmdNames, " ")))
	fmt.Fprintf(&b, "    local config_keys='%s'\n", escapeSingleQuote(strings.Join(keyNames, " ")))
	b.WriteString(`
    if [[ $cword -eq 1 ]]; then
        if [[ "$cur" == -* ]]; then
            COMPREPLY=( $(compgen -W "-h --help -v --version" -- "$cur") )
        else
            COMPREPLY=( $(compgen -W "$commands" -- "$cur") )
        fi
        return 0
    fi

    local cmd="${COMP_WORDS[1]}"

    local -a pos=()
    local i=2
    while [[ $i -lt $cword ]]; do
        local word="${COMP_WORDS[$i]}"
        case "$word" in
            --)
                i=$((i + 1))
                while [[ $i -lt $cword ]]; do
                    pos+=("${COMP_WORDS[$i]}")
                    i=$((i + 1))
                done
                break
                ;;
            -n|--tail)
                i=$((i + 2))
                continue
                ;;
            -*)
                i=$((i + 1))
                continue
                ;;
            *)
                pos+=("$word")
                ;;
        esac
        i=$((i + 1))
    done

    case "$cmd" in
        start|restart)
            COMPREPLY=( $(compgen -W "--no-menu --no-context --k8s -v --verbose -h --help" -- "$cur") )
            ;;
        stop)
            COMPREPLY=( $(compgen -W "--force --keep-menu -h --help" -- "$cur") )
            ;;
        status)
            COMPREPLY=( $(compgen -W "--json -h --help" -- "$cur") )
            ;;
        k8s)
            if [[ ${#pos[@]} -eq 0 ]]; then
                if [[ "$cur" == -* ]]; then
                    COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
                else
                    COMPREPLY=( $(compgen -W "start stop restart status logs load use kubeconfig net reset" -- "$cur") )
                fi
                return 0
            fi
            local sub="${pos[0]}"
            case "$sub" in
                start|restart)
                    COMPREPLY=( $(compgen -W "--no-kubeconfig -v --verbose -h --help" -- "$cur") )
                    ;;
                stop)
                    COMPREPLY=( $(compgen -W "--force -h --help" -- "$cur") )
                    ;;
                status)
                    COMPREPLY=( $(compgen -W "--json -h --help" -- "$cur") )
                    ;;
                logs)
                    if [[ "$prev" == "-n" || "$prev" == "--tail" ]]; then
                        return 0
                    fi
                    COMPREPLY=( $(compgen -W "-f --follow -n --tail --all -h --help" -- "$cur") )
                    ;;
                load|use|kubeconfig)
                    COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
                    ;;
                net)
                    COMPREPLY=( $(compgen -W "enable disable status -h --help" -- "$cur") )
                    ;;
                reset)
                    COMPREPLY=( $(compgen -W "-y --yes -h --help" -- "$cur") )
                    ;;
            esac
            ;;
        mount)
            if [[ ${#pos[@]} -eq 0 ]]; then
                if [[ "$cur" == -* ]]; then
                    COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
                else
                    COMPREPLY=( $(compgen -W "ls add rm" -- "$cur") )
                fi
                return 0
            fi
            local sub="${pos[0]}"
            case "$sub" in
                ls|list)
                    COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
                    ;;
                add|rm|remove)
                    if [[ "$cur" == -* ]]; then
                        COMPREPLY=( $(compgen -W "--restart -h --help" -- "$cur") )
                    else
                        local IFS=$'\n'
                        compopt -o filenames 2>/dev/null
                        COMPREPLY=( $(compgen -d -- "$cur") )
                    fi
                    ;;
            esac
            ;;
        config)
            if [[ ${#pos[@]} -eq 0 ]]; then
                if [[ "$cur" == -* ]]; then
                    COMPREPLY=( $(compgen -W "--json -h --help" -- "$cur") )
                else
                    COMPREPLY=( $(compgen -W "show set edit path" -- "$cur") )
                fi
                return 0
            fi
            local sub="${pos[0]}"
            case "$sub" in
                show)
                    COMPREPLY=( $(compgen -W "--json -h --help" -- "$cur") )
                    ;;
                set)
                    if [[ "$cur" == -* ]]; then
                        COMPREPLY=( $(compgen -W "--restart -h --help" -- "$cur") )
                    elif [[ ${#pos[@]} -eq 1 ]]; then
                        COMPREPLY=( $(compgen -W "$config_keys" -- "$cur") )
                    elif [[ ${#pos[@]} -eq 2 ]]; then
                        case "${pos[1]}" in
                            auto-publish|autopublish|menu|k8s|k8s.enabled|kubernetes|k8s.auto-publish|k8s.autopublish)
                                COMPREPLY=( $(compgen -W "true false" -- "$cur") )
                                ;;
                            volume-dir|volumedir|cache-dir|cachedir)
                                local IFS=$'\n'
                                compopt -o filenames 2>/dev/null
                                COMPREPLY=( $(compgen -d -- "$cur") )
                                ;;
                            socket)
                                local IFS=$'\n'
                                compopt -o filenames 2>/dev/null
                                COMPREPLY=( $(compgen -f -- "$cur") )
                                ;;
                        esac
                    fi
                    ;;
                edit|path)
                    COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
                    ;;
            esac
            ;;
        completion)
            if [[ "$cur" == -* ]]; then
                COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
            elif [[ ${#pos[@]} -eq 0 ]]; then
                COMPREPLY=( $(compgen -W "zsh bash fish" -- "$cur") )
            fi
            ;;
        use|doctor|version)
            COMPREPLY=( $(compgen -W "-h --help" -- "$cur") )
            ;;
        logs)
            if [[ "$prev" == "-n" || "$prev" == "--tail" ]]; then
                return 0
            fi
            COMPREPLY=( $(compgen -W "-f --follow -n --tail --all --menu --k8s -h --help" -- "$cur") )
            ;;
        reset)
            COMPREPLY=( $(compgen -W "--cache --all -y --yes -h --help" -- "$cur") )
            ;;
    esac
}

complete -F _ashore_completions ashore
`)

	return b.String()
}

func generateFish(cmds []CommandSpec) string {
	var b strings.Builder

	b.WriteString(`# fish completion for ashore

function __ashore_positional_args
    set -l tokens (commandline -opc)
    set -l args
    set -l i 2
    while test $i -le (count $tokens)
        set -l tok $tokens[$i]
        switch $tok
            case --
                set i (math $i + 1)
                while test $i -le (count $tokens)
                    set args $args $tokens[$i]
                    set i (math $i + 1)
                end
                break
            case -n --tail
                set i (math $i + 2)
                continue
            case '-*'
                set i (math $i + 1)
                continue
            case '*'
                set args $args $tok
        end
        set i (math $i + 1)
    end
    for a in $args
        echo $a
    end
end

function __ashore_needs_command
    test (count (__ashore_positional_args)) -eq 0
end

function __ashore_using_command
    set -l args (__ashore_positional_args)
    test (count $args) -ge 1; and test "$args[1]" = "$argv[1]"
end

function __ashore_needs_subcommand
    set -l args (__ashore_positional_args)
    test (count $args) -eq 1; and test "$args[1]" = "$argv[1]"
end

function __ashore_using_subcommand
    set -l args (__ashore_positional_args)
    test (count $args) -ge 2; and test "$args[1]" = "$argv[1]"; and test "$args[2]" = "$argv[2]"
end

function __ashore_config_set_needs_key
    set -l args (__ashore_positional_args)
    test (count $args) -eq 2; and test "$args[1]" = "config"; and test "$args[2]" = "set"
end

function __ashore_config_set_key
    set -l args (__ashore_positional_args)
    test (count $args) -eq 3; and test "$args[1]" = "config"; and test "$args[2]" = "set"; and contains -- "$args[3]" $argv
end

complete -c ashore -f

# Global flags
complete -c ashore -n '__ashore_needs_command' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_needs_command' -s v -l version -d 'print version information'

# Top-level commands
`)
	for _, c := range cmds {
		if c.Summary != "" {
			fmt.Fprintf(&b, "complete -c ashore -n '__ashore_needs_command' -a '%s' -d '%s'\n",
				escapeFishSingleQuote(c.Name), escapeFishSingleQuote(c.Summary))
		} else {
			fmt.Fprintf(&b, "complete -c ashore -n '__ashore_needs_command' -a '%s'\n",
				escapeFishSingleQuote(c.Name))
		}
	}

	b.WriteString(`
# start / restart
for __ashore_cmd in start restart
    complete -c ashore -n "__ashore_using_command $__ashore_cmd" -l no-menu -d 'do not launch the menu bar status item'
    complete -c ashore -n "__ashore_using_command $__ashore_cmd" -l no-context -d 'do not create or switch the Docker CLI context'
    complete -c ashore -n "__ashore_using_command $__ashore_cmd" -l k8s -d 'also start Kubernetes (k3s)'
    complete -c ashore -n "__ashore_using_command $__ashore_cmd" -s v -l verbose -d 'stream engine startup logs'
    complete -c ashore -n "__ashore_using_command $__ashore_cmd" -s h -l help -d 'show help'
end

# stop
complete -c ashore -n '__ashore_using_command stop' -l force -d 'force-kill the engine immediately'
complete -c ashore -n '__ashore_using_command stop' -l keep-menu -d 'leave the menu bar icon running'
complete -c ashore -n '__ashore_using_command stop' -s h -l help -d 'show help'

# status
complete -c ashore -n '__ashore_using_command status' -l json -d 'print status as JSON'
complete -c ashore -n '__ashore_using_command status' -s h -l help -d 'show help'

# k8s
complete -c ashore -n '__ashore_needs_subcommand k8s' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'start' -d 'start k3s and configure the "ashore" kubectl context'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'stop' -d 'stop k3s'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'restart' -d 'restart k3s'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'status' -d 'show Kubernetes status'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'logs' -d 'show Kubernetes logs'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'load' -d 'load Docker image(s) from Ashore into k3s'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'use' -d 'switch the active kubectl context to "ashore"'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'kubeconfig' -d 'print the k3s kubeconfig path'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'net' -d 'manage *.ashore.local L4 service networking'
complete -c ashore -n '__ashore_needs_subcommand k8s' -a 'reset' -d 'stop k3s and wipe only Kubernetes cluster state'
for __ashore_sub in start restart
    complete -c ashore -n "__ashore_using_subcommand k8s $__ashore_sub" -l no-kubeconfig -d 'do not merge or switch the kubectl context'
    complete -c ashore -n "__ashore_using_subcommand k8s $__ashore_sub" -s v -l verbose -d 'stream Kubernetes startup logs'
    complete -c ashore -n "__ashore_using_subcommand k8s $__ashore_sub" -s h -l help -d 'show help'
end
complete -c ashore -n '__ashore_using_subcommand k8s stop' -l force -d 'force-kill Kubernetes immediately'
complete -c ashore -n '__ashore_using_subcommand k8s stop' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_using_subcommand k8s status' -l json -d 'print status as JSON'
complete -c ashore -n '__ashore_using_subcommand k8s status' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_using_subcommand k8s logs' -s f -l follow -d 'follow log output'
complete -c ashore -n '__ashore_using_subcommand k8s logs' -s n -l tail -r -d 'number of recent lines to show'
complete -c ashore -n '__ashore_using_subcommand k8s logs' -l all -d 'show the entire log file'
complete -c ashore -n '__ashore_using_subcommand k8s logs' -s h -l help -d 'show help'
for __ashore_sub in load use kubeconfig
    complete -c ashore -n "__ashore_using_subcommand k8s $__ashore_sub" -s h -l help -d 'show help'
end
complete -c ashore -n '__ashore_using_subcommand k8s reset' -s y -l yes -d 'skip confirmation prompt'
complete -c ashore -n '__ashore_using_subcommand k8s reset' -s h -l help -d 'show help'

# mount
complete -c ashore -n '__ashore_needs_subcommand mount' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_needs_subcommand mount' -a 'ls' -d 'list configured host mounts'
complete -c ashore -n '__ashore_needs_subcommand mount' -a 'add' -d 'expose a host directory inside the sandbox'
complete -c ashore -n '__ashore_needs_subcommand mount' -a 'rm' -d 'remove a configured mount'
complete -c ashore -n '__ashore_using_subcommand mount ls' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_using_subcommand mount add' -l restart -d 'restart Ashore if running to apply immediately'
complete -c ashore -n '__ashore_using_subcommand mount add' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_using_subcommand mount add' -a '(__fish_complete_directories)'
complete -c ashore -n '__ashore_using_subcommand mount rm' -l restart -d 'restart Ashore if running to apply immediately'
complete -c ashore -n '__ashore_using_subcommand mount rm' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_using_subcommand mount rm' -a '(__fish_complete_directories)'

# config
complete -c ashore -n '__ashore_needs_subcommand config' -l json -d 'print configuration as JSON'
complete -c ashore -n '__ashore_needs_subcommand config' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_needs_subcommand config' -a 'show' -d 'print effective configuration'
complete -c ashore -n '__ashore_needs_subcommand config' -a 'set' -d 'update a setting'
complete -c ashore -n '__ashore_needs_subcommand config' -a 'edit' -d 'open config.json in $EDITOR and validate on exit'
complete -c ashore -n '__ashore_needs_subcommand config' -a 'path' -d 'print the config.json path'
complete -c ashore -n '__ashore_using_subcommand config show' -l json -d 'print configuration as JSON'
complete -c ashore -n '__ashore_using_subcommand config show' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_using_subcommand config set' -l restart -d 'restart Ashore if running to apply immediately'
complete -c ashore -n '__ashore_using_subcommand config set' -s h -l help -d 'show help'
`)
	for _, k := range ConfigKeys {
		fmt.Fprintf(&b, "complete -c ashore -n '__ashore_config_set_needs_key' -a '%s' -d '%s'\n",
			escapeFishSingleQuote(k.Name), escapeFishSingleQuote(k.Summary))
	}
	b.WriteString(`complete -c ashore -n '__ashore_config_set_key auto-publish autopublish menu k8s k8s.enabled kubernetes k8s.auto-publish k8s.autopublish' -a 'true false'
complete -c ashore -n '__ashore_config_set_key volume-dir volumedir cache-dir cachedir' -a '(__fish_complete_directories)'
complete -c ashore -n '__ashore_config_set_key socket' -F
complete -c ashore -n '__ashore_using_subcommand config edit' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_using_subcommand config path' -s h -l help -d 'show help'

# completion
complete -c ashore -n '__ashore_using_command completion' -s h -l help -d 'show help'
complete -c ashore -n '__ashore_needs_subcommand completion' -a 'zsh' -d 'generate zsh completion script'
complete -c ashore -n '__ashore_needs_subcommand completion' -a 'bash' -d 'generate bash completion script'
complete -c ashore -n '__ashore_needs_subcommand completion' -a 'fish' -d 'generate fish completion script'

# use / doctor / version
for __ashore_cmd in use doctor version
    complete -c ashore -n "__ashore_using_command $__ashore_cmd" -s h -l help -d 'show help'
end

# logs
complete -c ashore -n '__ashore_using_command logs' -s f -l follow -d 'follow log output'
complete -c ashore -n '__ashore_using_command logs' -s n -l tail -r -d 'number of recent lines to show'
complete -c ashore -n '__ashore_using_command logs' -l all -d 'show the entire log file'
complete -c ashore -n '__ashore_using_command logs' -l menu -d 'show the menu bar log instead of the engine log'
complete -c ashore -n '__ashore_using_command logs' -l k8s -d 'show the Kubernetes log instead of the engine log'
complete -c ashore -n '__ashore_using_command logs' -s h -l help -d 'show help'

# reset
complete -c ashore -n '__ashore_using_command reset' -l cache -d 'also remove cached engine OCI image layers'
complete -c ashore -n '__ashore_using_command reset' -l all -d 'remove the entire state directory and the "ashore" Docker context'
complete -c ashore -n '__ashore_using_command reset' -s y -l yes -d 'skip confirmation prompt'
complete -c ashore -n '__ashore_using_command reset' -s h -l help -d 'show help'
`)

	return b.String()
}
