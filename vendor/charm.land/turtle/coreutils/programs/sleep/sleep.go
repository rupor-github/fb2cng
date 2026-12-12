// Package sleep implements the sleep utility.
package sleep

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"charm.land/turtle/coreutils"
	"charm.land/turtle/coreutils/internal/durationparse"
	"charm.land/turtle/coreutils/internal/getopt"
	"charm.land/turtle/coreutils/internal/stdopts"
)

// Prog is the sleep core utility.
type Prog struct {
	*coreutils.Runtime
}

// New returns a new Prog.
func New(rt *coreutils.Runtime) coreutils.Program {
	return &Prog{Runtime: rt}
}

// Run suspends execution for the sum of the durations given in the operands,
// returning the context error as-is when the context is done first.
func (p *Prog) Run(ctx context.Context, args ...string) error {
	if done, err := stdopts.Check(p.Runtime, "sleep", usage, getopt.Set{}, args); done {
		return err
	}
	d, err := parseArgs(args)
	if err != nil {
		return stdopts.UsageError(p.Runtime, "sleep", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return p.Wait(ctx, d)
}

// parseArgs parses the options and the time operands. sleep takes no
// options, so any argument starting with a single dash is an invalid option.
func parseArgs(args []string) (time.Duration, error) {
	operands, err := getopt.Set{}.Parse(args, func(opt rune, _ string) error {
		return getopt.InvalidOption(opt)
	})
	if err != nil {
		return 0, err
	}
	if len(operands) == 0 {
		return 0, errors.New("missing operand")
	}
	return parseOperands(operands)
}

// parseOperands sums the duration operands into a single duration, which
// saturates at the longest one a duration can hold.
func parseOperands(operands []string) (time.Duration, error) {
	var total time.Duration
	for _, operand := range operands {
		d, err := parseOperand(operand)
		if err != nil {
			return 0, err
		}
		if total > math.MaxInt64-d {
			total = math.MaxInt64
			continue
		}
		total += d
	}
	return total, nil
}

// parseOperand converts a duration operand, a non-negative fractional number
// with an optional s, m, h or d unit suffix, into a duration. "inf" and
// values too large to hold are the longest duration, which in practice
// never elapses.
func parseOperand(operand string) (time.Duration, error) {
	d, infinite, err := durationparse.Parse(operand, true)
	if err != nil {
		return 0, fmt.Errorf("invalid number: '%s'", operand)
	}
	if infinite {
		return math.MaxInt64, nil
	}
	return d, nil
}

// usage describes the options of sleep.
const usage = `Usage: sleep NUMBER[smhd]...
Pause for NUMBER seconds.  SUFFIX may be 's' for seconds (the default),
'm' for minutes, 'h' for hours or 'd' for days.  NUMBER need not be an
integer.  Given two or more arguments, pause for the amount of time
specified by the sum of their values.

` + stdopts.Tail

var (
	_ coreutils.Program = (*Prog)(nil)
	_ coreutils.NewFunc = New
)
