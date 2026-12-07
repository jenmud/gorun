package main

import (
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/jenmud/gorun"
)

// completionNames returns the names a shell can complete for kind: "commands", "kinds" (what
// gorun list takes), "library" (the task library's entries), or from the Gorunfile "tasks"
// (tasks and bundles, which gorun run takes alike), "bundles", "servers", "tags" or "groups".
func completionNames(kind, filename string) ([]string, error) {
	switch kind {
	case "commands":
		return visibleCommandNames(), nil
	case "kinds":
		return []string{"servers", "tasks", "bundles", "groups", "tags"}, nil
	case "library":
		var names []string
		for _, e := range gorun.Catalog() {
			names = append(names, e.ID)
		}
		sort.Strings(names)
		return names, nil
	}
	if filename == "" {
		return nil, nil
	}

	cfg := gorun.Config{}
	if err := cfg.LoadFile(filename); err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}

	var names []string
	switch kind {
	case "tasks":
		names = append(slices.Collect(maps.Keys(cfg.Tasks)), slices.Collect(maps.Keys(cfg.Bundles))...)
	case "bundles":
		names = slices.Collect(maps.Keys(cfg.Bundles))
	case "servers":
		for _, server := range cfg.Servers {
			if server.Name != "" {
				names = append(names, server.Name)
			}
		}
	case "tags":
		seen := map[string]bool{}
		for _, server := range cfg.Servers {
			for _, tag := range server.Tags {
				seen[tag] = true
			}
		}
		for _, group := range cfg.Groups {
			for _, tag := range group.Tags {
				seen[tag] = true
			}
		}
		names = slices.Collect(maps.Keys(seen))
	case "groups":
		names = slices.Collect(maps.Keys(cfg.Groups))
	default:
		return nil, fmt.Errorf("unknown completion kind %q (want commands, kinds, library, tasks, bundles, servers, tags or groups)", kind)
	}

	sort.Strings(names)
	return slices.Compact(names), nil
}

// completionScript is what gorun completion prints for shell.
func completionScript(shell string) (string, error) {
	switch shell {
	case "bash":
		return bashCompletion, nil
	case "zsh":
		return "autoload -U +X bashcompinit && bashcompinit\n" + bashCompletion, nil
	case "fish":
		return fishCompletion, nil
	}
	return "", usageErrorf("gorun completion takes bash, zsh or fish, not %q", shell)
}

const bashCompletion = `# gorun completion for bash: source <(gorun completion bash)
_gorun() {
    local cur prev cmd i word
    local -a file
    cur=${COMP_WORDS[COMP_CWORD]}
    prev=${COMP_WORDS[COMP_CWORD-1]}

    # find the command and -f, skipping options and their values
    for ((i = 1; i < COMP_CWORD; i++)); do
        word=${COMP_WORDS[i]}
        case $word in
            -f|--f|-file|--file) file=(-f "${COMP_WORDS[i+1]}"); ((i++)) ;;
            -s|--s|-server|--server|-g|--g|-group|--group|-t|--t|-tag|--tag|-x|--x|-exclude|--exclude|-parallel|--parallel|-title|--title|-hosts|--hosts|-user|--user|-key|--key|-distro|--distro|-add|--add) ((i++)) ;;
            -*) ;;
            *) [[ -z $cmd ]] && cmd=$word ;;
        esac
    done

    case $prev in
        -f|--f|-file|--file|-key|--key) COMPREPLY=($(compgen -f -- "$cur")); return ;;
        -s|--s|-server|--server|-x|--x|-exclude|--exclude) COMPREPLY=($(compgen -W "$(gorun __complete servers "${file[@]}" 2>/dev/null)" -- "$cur")); return ;;
        -g|--g|-group|--group) COMPREPLY=($(compgen -W "$(gorun __complete groups "${file[@]}" 2>/dev/null)" -- "$cur")); return ;;
        -t|--t|-tag|--tag) COMPREPLY=($(compgen -W "$(gorun __complete tags "${file[@]}" 2>/dev/null)" -- "$cur")); return ;;
        -add|--add) COMPREPLY=($(compgen -W "$(gorun __complete library 2>/dev/null)" -- "$cur")); return ;;
        -distro|--distro) COMPREPLY=($(compgen -W "ubuntu debian rhel rocky alma fedora alpine arch" -- "$cur")); return ;;
    esac
    [[ $cur == -* ]] && return

    case $cmd in
        "") COMPREPLY=($(compgen -W "$(gorun __complete commands 2>/dev/null)" -- "$cur")) ;;
        run|check) COMPREPLY=($(compgen -W "$(gorun __complete tasks "${file[@]}" 2>/dev/null)" -- "$cur")) ;;
        list) COMPREPLY=($(compgen -W "$(gorun __complete kinds 2>/dev/null)" -- "$cur")) ;;
        add) COMPREPLY=($(compgen -W "$(gorun __complete library 2>/dev/null)" -- "$cur")) ;;
        help) COMPREPLY=($(compgen -W "$(gorun __complete commands 2>/dev/null)" -- "$cur")) ;;
        completion) COMPREPLY=($(compgen -W "bash zsh fish" -- "$cur")) ;;
        init) COMPREPLY=($(compgen -f -- "$cur")) ;;
    esac
}
complete -F _gorun gorun
`

const fishCompletion = `# gorun completion for fish: gorun completion fish | source
function __gorun_file
    set -l tokens (commandline -opc)
    for i in (seq (count $tokens))
        if contains -- $tokens[$i] -f --f -file --file
            set -l next (math $i + 1)
            test $next -le (count $tokens); and echo -- -f $tokens[$next]
            return
        end
    end
end
complete -c gorun -f
complete -c gorun -n __fish_use_subcommand -a '(gorun __complete commands 2>/dev/null)'
complete -c gorun -n '__fish_seen_subcommand_from run check' -a '(gorun __complete tasks (__gorun_file) 2>/dev/null)'
complete -c gorun -n '__fish_seen_subcommand_from list' -a '(gorun __complete kinds 2>/dev/null)'
complete -c gorun -n '__fish_seen_subcommand_from add' -a '(gorun __complete library 2>/dev/null)'
complete -c gorun -n '__fish_seen_subcommand_from help' -a '(gorun __complete commands 2>/dev/null)'
complete -c gorun -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish'
complete -c gorun -s f -l file -r -F -d 'the Gorunfile'
complete -c gorun -s s -l server -x -a '(gorun __complete servers (__gorun_file) 2>/dev/null)' -d 'only this server'
complete -c gorun -s x -l exclude -x -a '(gorun __complete servers (__gorun_file) 2>/dev/null)' -d 'skip this server'
complete -c gorun -s g -l group -x -a '(gorun __complete groups (__gorun_file) 2>/dev/null)' -d 'only servers in this group'
complete -c gorun -s t -l tag -x -a '(gorun __complete tags (__gorun_file) 2>/dev/null)' -d 'only servers with this tag'
complete -c gorun -s v -d 'show every task and its output'
`
