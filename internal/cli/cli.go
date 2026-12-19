// Package cli parses latte's arguments and runs its commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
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

var durationArg = regexp.MustCompile(`^\d+[sSmMhH]$`)

// Run runs latte with args, which exclude the program name, and returns the exit code.
func Run(ctx context.Context, args []string, env Env) int {
	c := command{env}

	if len(args) > 0 && durationArg.MatchString(args[0]) {
		sel, watch, err := parseStartArgs(args[1:])
		if err != nil {
			return c.fail(err.Error())
		}
		return c.start(ctx, sel, &args[0], watch)
	}

	parsed, err := parseCommand(args)
	if err != nil {
		return c.fail(err.Error())
	}
	switch parsed.builtin.kind {
	case showHelp:
		c.print(help(parsed.subcommand, env.Version))
		return 0
	case showCompletions:
		c.print(completions(parsed.builtin.shell))
		return 0
	case showVersion:
		c.println(env.Version)
		return 0
	}

	switch parsed.subcommand {
	case "on":
		sel, err := toSelection(parsed.options.enabled(screenOption), parsed.options[flagsOption])
		if err != nil {
			return c.fail(err.Error())
		}
		return c.start(ctx, sel, nil, parsed.options[whileOption])
	case "off":
		return c.off(ctx)
	case "status":
		return c.status(ctx)
	default:
		if env.StderrTTY {
			return c.dashboard(ctx)
		}
		return c.status(ctx)
	}
}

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

type selection struct {
	preset flags.Preset
	custom bool
	exact  flags.Set
}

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
