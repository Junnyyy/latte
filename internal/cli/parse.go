package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

var subcommands = []string{"on", "off", "status"}

type builtinKind uint8

const (
	noBuiltin builtinKind = iota
	showCompletions
	showHelp
	showVersion
)

type builtin struct {
	kind  builtinKind
	shell string
}

type parsedCommand struct {
	subcommand string
	builtin    builtin
	options    optionValues
}

func parseCommand(args []string) (parsedCommand, error) {
	// Only exact child names split the parent pass. The child itself matches
	// its name case-insensitively once it receives the parent's leftovers.
	split := len(args)
	for i, arg := range args {
		if slices.Contains(subcommands, arg) {
			split = i
			break
		}
	}
	parent, child := args[:split], args[split:]
	if action := parseBuiltins(parent); action.kind != noBuiltin {
		parsed := parsedCommand{builtin: action}
		if action.kind == showHelp && len(child) > 0 && parseBuiltins(child[1:]).kind == showHelp {
			parsed.subcommand = child[0]
		}
		return parsed, nil
	}

	child = slices.Concat(withoutSeparator(parent), child)
	if len(child) == 0 {
		return parsedCommand{}, nil
	}
	sub := strings.ToLower(child[0])
	if !slices.Contains(subcommands, sub) {
		return parsedCommand{}, errors.New("Invalid subcommand for latte - use one of 'on', 'off', 'status'")
	}
	tail := child[1:]
	if action := parseBuiltins(tail); action.kind != noBuiltin {
		return parsedCommand{subcommand: sub, builtin: action}, nil
	}

	options, forced := splitSeparator(tail)
	var values optionValues
	if sub == "on" {
		values, options = matchOptions(options, onOptions, true)
	}
	leftover := slices.Concat(options, forced)
	if len(leftover) > 0 {
		// The parent gets another pass at the child's unclaimed arguments.
		// A built-in found during that pass leaves the child directive intact.
		retry := slices.Concat(parent, leftover)
		if parseBuiltins(retry).kind == noBuiltin {
			leftover = withoutSeparator(retry)
		}
	}
	if len(leftover) > 0 {
		return parsedCommand{}, fmt.Errorf("Received unknown argument: '%s'", leftover[0])
	}
	return parsedCommand{subcommand: sub, options: values}, nil
}

func splitSeparator(args []string) (options, forced []string) {
	if i := slices.Index(args, "--"); i >= 0 {
		return args[:i], args[i+1:]
	}
	return args, nil
}

func withoutSeparator(args []string) []string {
	options, forced := splitSeparator(args)
	return slices.Concat(options, forced)
}

type optionID uint8

const (
	completionsOption optionID = iota
	helpOption
	versionOption
	screenOption
	flagsOption
	whileOption
	optionCount
)

type optionValues [optionCount]*string

func (v optionValues) enabled(id optionID) bool {
	return v[id] != nil && *v[id] == "true"
}

type optionSpec struct {
	id      optionID
	name    string
	alias   string
	boolean bool
}

var builtinOptions = []optionSpec{
	{id: completionsOption, name: "--completions"},
	{id: helpOption, name: "--help", alias: "-h", boolean: true},
	{id: versionOption, name: "--version", boolean: true},
}

var onOptions = []optionSpec{
	{id: screenOption, name: "--screen", alias: "-d", boolean: true},
	{id: flagsOption, name: "--flags"},
	{id: whileOption, name: "--while"},
}

func parseBuiltins(args []string) builtin {
	values, _ := matchOptions(args, builtinOptions, false)
	if shell := values[completionsOption]; shell != nil {
		switch *shell {
		case "bash", "sh", "fish", "zsh":
			return builtin{kind: showCompletions, shell: *shell}
		default:
			return builtin{}
		}
	}
	if values.enabled(helpOption) {
		return builtin{kind: showHelp}
	}
	if values.enabled(versionOption) {
		return builtin{kind: showVersion}
	}
	return builtin{}
}

var boolWords = map[string]bool{
	"true": true, "1": true, "y": true, "yes": true, "on": true,
	"false": false, "0": false, "n": false, "no": false, "off": false,
}

func optionWhitespace(r rune) bool {
	return r == '\ufeff' || r != '\u0085' && unicode.IsSpace(r)
}

func splitInline(arg string) (name, value string, inline bool) {
	name, value, inline = strings.Cut(arg, "=")
	if inline && len(name) > 2 && strings.HasPrefix(name, "--") && value != "" &&
		!strings.ContainsAny(value, "\n\r\u2028\u2029") {
		return name, value, true
	}
	return arg, "", false
}

func (spec optionSpec) matches(name string) bool {
	// Compare ASCII names without admitting Unicode case-fold equivalents.
	return len(name) == len(spec.name) && strings.EqualFold(name, spec.name) ||
		spec.alias != "" && len(name) == len(spec.alias) && strings.EqualFold(name, spec.alias)
}

func matchOptions(args []string, specs []optionSpec, keepMixedCase bool) (optionValues, []string) {
	var values optionValues
	var used [optionCount]bool
	for len(args) > 0 {
		leading := strings.TrimFunc(args[0], optionWhitespace)
		if len(leading) > 2 && leading[0] == '-' && !strings.Contains(leading[1:], "-") {
			// There is only one short alias per option set, so a cluster
			// cannot match distinct options.
			break
		}
		input := args
		if name, value, ok := splitInline(leading); ok {
			input = slices.Concat([]string{name, value}, args[1:])
		}
		matched := false
		for _, spec := range specs {
			if used[spec.id] {
				continue
			}
			index, name, value, inline := findOption(input, spec)
			if index < 0 {
				continue
			}
			next := index + 1
			if spec.boolean {
				enabled, valid := boolWords[value]
				if !inline || !valid {
					enabled = true
					if next < len(input) {
						if word, ok := boolWords[input[next]]; ok {
							enabled = word
							next++
						}
					}
				}
				value = "false"
				if enabled {
					value = "true"
				}
			} else if !inline {
				if next == len(input) {
					return values, args
				}
				value = input[next]
				next++
			}

			if keepMixedCase || name == spec.name || name == spec.alias {
				values[spec.id] = &value
			}
			used[spec.id] = true
			args = slices.Concat(input[:index], input[next:])
			matched = true
			break
		}
		if !matched {
			break
		}
	}
	return values, args
}

func findOption(args []string, spec optionSpec) (index int, name, value string, inline bool) {
	if spec.matches(args[0]) {
		return 0, args[0], "", false
	}
	if !strings.HasPrefix(args[0], "-") {
		for i, arg := range args[1:] {
			name, value, inline := splitInline(arg)
			if spec.matches(name) {
				return i + 1, name, value, inline
			}
		}
	}
	return -1, "", "", false
}
