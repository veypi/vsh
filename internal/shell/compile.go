package shell

import (
	"errors"

	"github.com/veypi/vsh/limits"
	"github.com/veypi/vsh/shell/syntax"
	"github.com/veypi/vsh/shellvariant"
)

func compileChunk(program *syntax.File, limits limits.Limits, budget *executionBudget, loopNamespace string, variant shellvariant.ShellVariant) (map[*syntax.Stmt]*syntax.Stmt, error) {
	if invalid := validateInterpreterSafety(program, variant); invalid != nil {
		return nil, invalid
	}
	if violation := validateExecutionBudgets(program, limits); violation != nil {
		return nil, violation
	}
	if err := budget.beforeGlob(estimateProgramGlobOps(program)); err != nil {
		return nil, err
	}
	synthetic := normalizeExecutionProgram(program)
	if err := instrumentLoopBudgets(program, limits, loopNamespace); err != nil {
		return nil, err
	}
	return synthetic, nil
}

func compilationExitStatus(err error) (int, bool) {
	var violation *budgetViolation
	if errors.As(err, &violation) {
		return 126, true
	}
	var parseErr syntax.ParseError
	if errors.As(err, &parseErr) {
		return 2, true
	}
	var langErr syntax.LangError
	if errors.As(err, &langErr) {
		return 2, true
	}
	var invalid *shellValidationError
	if errors.As(err, &invalid) {
		return 2, true
	}
	return 0, false
}
