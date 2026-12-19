// Package cli parses latte's arguments and runs its commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/Junnyyy/latte/internal/caffeinate"
	"github.com/Junnyyy/latte/internal/flags"
)

// Env is everything a command reads from or writes to the outside.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	// StdinTTY turns on the y/n prompt; without it the prompt says yes.
	// StderrTTY makes a bare `latte` open the dashboard instead of printing status.
	// StdoutTTY lets the dashboard use color.
	StdinTTY, StdoutTTY, StderrTTY bool
	LatteFlags                     string // $LATTE_FLAGS
	Version                        string
	PID                            int // latte's own, which --while never picks
	Sessions                       caffeinate.Sessions
}

var (
	durationArg = regexp.MustCompile(`(?i)^\d+(s|m|h)$`)
	subcommands = []string{"on", "off", "status"}
	shells      = []string{"sh", "bash", "fish", "zsh"}
)

// Run runs latte with args, which exclude the program name, and returns the exit code.
func Run(ctx context.Context, args []string, env Env) int {
	c := command{env}

	// A leading duration such as 30m starts a timed session with its own option loop.
	if len(args) > 0 && durationArg.MatchString(args[0]) {
		sel, watch, err := parseStartArgs(args[1:])
		if err != nil {
			return c.fail(err.Error())
		}
		return c.start(ctx, sel, &args[0], watch)
	}

	sub := ""
	if len(args) > 0 && slices.Contains(subcommands, strings.ToLower(args[0])) {
		sub = strings.ToLower(args[0])
	}
	if slices.Contains(args, "-h") || slices.Contains(args, "--help") {
		c.print(help(sub, env.Version))
		return 0
	}
	if i := slices.Index(args, "--completions"); i >= 0 && i+1 < len(args) && slices.Contains(shells, args[i+1]) {
		c.print(completions(args[i+1]))
		return 0
	}
	if slices.Contains(args, "--version") {
		c.println(env.Version)
		return 0
	}

	switch {
	case len(args) == 0 && env.StderrTTY:
		return c.dashboard(ctx)
	case len(args) == 0:
		return c.status(ctx)
	case sub == "":
		return c.fail("Invalid subcommand for latte - use one of 'on', 'off', 'status'")
	case sub == "on":
		screen, flagsArg, watch, err := parseOnArgs(args[1:])
		if err != nil {
			return c.fail(err.Error())
		}
		sel, err := toSelection(screen, flagsArg)
		if err != nil {
			return c.fail(err.Error())
		}
		return c.start(ctx, sel, nil, watch)
	case len(args) > 1:
		return c.fail(unknownArgument(args[1]).Error())
	case sub == "off":
		return c.off(ctx)
	default:
		return c.status(ctx)
	}
}

func unknownArgument(arg string) error {
	return fmt.Errorf("Received unknown argument: '%s'", arg)
}

// boolWords are the values a boolean option takes after `=` or as the next argument.
var boolWords = map[string]bool{
	"true": true, "1": true, "y": true, "yes": true, "on": true,
	"false": false, "0": false, "n": false, "no": false, "off": false,
}

// parseOnArgs reads `latte on` options as 0.4.1's parser did: names in any
// case, each option at most once, `--name=value` only for a long name and a
// non-empty value, a text option takes the next argument whatever it is,
// --screen takes a following boolean word, and the first argument it can't
// place is the error. 0.4.1 dropped the value of a mixed-case name; latte
// now honors it.
func parseOnArgs(args []string) (screen bool, flagsArg, watch *string, err error) {
	screenSet := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, hasValue := strings.Cut(arg, "=")
		if !strings.HasPrefix(name, "--") || value == "" {
			name, value, hasValue = arg, "", false
		}
		switch strings.ToLower(name) {
		case "-d", "--screen":
			if screenSet {
				return false, nil, nil, unknownArgument(arg)
			}
			screenSet, screen = true, true
			if hasValue {
				v, ok := boolWords[value]
				if !ok {
					return false, nil, nil, unknownArgument(value)
				}
				screen = v
			} else if i+1 < len(args) {
				if v, ok := boolWords[args[i+1]]; ok {
					screen = v
					i++
				}
			}
		case "--flags", "--while":
			dst := &flagsArg
			if strings.EqualFold(name, "--while") {
				dst = &watch
			}
			if *dst != nil {
				return false, nil, nil, unknownArgument(arg)
			}
			if !hasValue {
				if i+1 >= len(args) {
					return false, nil, nil, unknownArgument(arg)
				}
				i++
				value = args[i]
			}
			*dst = &value
		default:
			return false, nil, nil, unknownArgument(arg)
		}
	}
	return screen, flagsArg, watch, nil
}

// parseStartArgs reads the arguments after a duration, as in
// `latte 30m --screen --while cursor`.
func parseStartArgs(args []string) (selection, *string, error) {
	var (
		screen          bool
		flagsArg, watch *string
	)
	next := func(i *int) *string {
		v := ""
		if *i+1 < len(args) {
			*i++
			v = args[*i]
		}
		return &v
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--screen" || arg == "-d":
			screen = true
		case arg == "--flags":
			flagsArg = next(&i)
		case strings.HasPrefix(arg, "--flags="):
			v := strings.TrimPrefix(arg, "--flags=")
			flagsArg = &v
		case arg == "--while":
			watch = next(&i)
		case strings.HasPrefix(arg, "--while="):
			v := strings.TrimPrefix(arg, "--while=")
			watch = &v
		default:
			return selection{}, nil, fmt.Errorf("Unknown option %s. Use --flags for exact caffeinate flags.", arg)
		}
	}
	sel, err := toSelection(screen, flagsArg)
	return sel, watch, err
}

// selection is the flag set a start asked for: a preset, or exact letters.
type selection struct {
	preset flags.Preset
	custom bool
	exact  flags.Set
}

// toSelection turns --screen and --flags into a selection. --flags takes
// caffeinate letters, with or without a leading dash.
func toSelection(screen bool, flagsArg *string) (selection, error) {
	if flagsArg == nil {
		if screen {
			return selection{preset: flags.Screen}, nil
		}
		return selection{preset: flags.Awake}, nil
	}
	if screen {
		return selection{}, errors.New("--screen and --flags can't be combined. Add d to --flags to keep the screen on.")
	}
	letters := strings.TrimPrefix(*flagsArg, "-")
	if letters == "" {
		return selection{}, errors.New("--flags needs at least one letter. Use any of " + flags.Letters + ".")
	}
	var set flags.Set
	for _, r := range letters {
		f, ok := flags.FromLetter(r)
		if !ok {
			return selection{}, fmt.Errorf("Unknown flag letter \"%c\" in --flags. Use any of %s.", r, flags.Letters)
		}
		set = set.With(f)
	}
	return selection{custom: true, exact: set}, nil
}
