package find

import (
	"bufio"
	"fmt"
	"strings"

	"charm.land/turtle/coreutils"
	"charm.land/turtle/coreutils/internal/stdopts"
)

// runExec runs one utility invocation, reporting its exit status. A failure
// to run it at all sets the failure flag of the traversal.
func (s *state) runExec(dir string, args []string) int {
	if s.p.Exec == nil {
		stdopts.Errorf(s.p.Runtime, "find", "no command execution available")
		s.failed = true
		return 1
	}
	status, err := s.p.Exec(s.ctx, coreutils.ExecOpts{Name: args[0], Args: args[1:], Dir: dir, Env: s.p.EnvList()})
	return execResult(s, args[0], status, err)
}

// execResult reports the status of an invocation, reporting the errors of
// running it at all.
func execResult(s *state, name string, status int, err error) int {
	if err != nil {
		if s.ctx.Err() != nil {
			return 1
		}
		stdopts.Errorf(s.p.Runtime, "find", "%s: %v", name, err)
		s.failed = true
		return 1
	}
	return status
}

// flushExec runs the utility of the aggregating form of -exec on the set of
// pathnames it holds. A nonzero exit status makes find exit nonzero.
func (s *state) flushExec(e *execExpr) {
	if len(e.set) == 0 {
		return
	}
	if !e.dir {
		args := append(append([]string{}, e.args[:len(e.args)-1]...), itemArgs(e.set)...)
		e.set = e.set[:0]
		if s.runExec("", args) != 0 {
			s.execFailed = true
		}
		return
	}
	// The files of one invocation share the directory the utility runs in,
	// so the set is split by directory.
	dirs := map[string][]string{}
	var order []string
	for _, item := range e.set {
		if _, ok := dirs[item.dir]; !ok {
			order = append(order, item.dir)
		}
		dirs[item.dir] = append(dirs[item.dir], item.arg)
	}
	e.set = e.set[:0]
	for _, dir := range order {
		args := append(append([]string{}, e.args[:len(e.args)-1]...), dirs[dir]...)
		if s.runExec(dir, args) != 0 {
			s.execFailed = true
		}
	}
}

// itemArgs returns what {} stands for in each file of a set.
func itemArgs(set []execItem) []string {
	args := make([]string, len(set))
	for i, item := range set {
		args[i] = item.arg
	}
	return args
}

// flush runs the utility of every aggregating -exec primary on the set of
// pathnames it still holds.
func (s *state) flush() {
	for _, e := range s.execs {
		s.flushExec(e)
	}
}

// confirm asks for the confirmation of a -ok invocation, reading one line
// from the standard input. An affirmative response in the C locale starts
// with y or Y.
func (s *state) confirm(args []string) bool {
	if s.p.Stdin == nil {
		return false
	}
	if s.stdin == nil {
		s.stdin = bufio.NewReader(s.p.Stdin)
	}
	fmt.Fprint(s.p.Stderr, strings.Join(args, " "), " ? ")
	line, err := s.stdin.ReadString('\n')
	if err != nil && line == "" {
		return false
	}
	return len(line) > 0 && (line[0] == 'y' || line[0] == 'Y')
}

// execItem is one file of the set of an aggregating -exec primary: what {}
// stands for, and with -execdir the directory the utility runs in.
type execItem struct {
	arg string
	dir string
}
