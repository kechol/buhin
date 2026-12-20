// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"errors"
	"fmt"
	"io"
)

// Exit codes of spec §2.1.
const (
	exitOK      = 0
	exitPartial = 1
	exitUsage   = 2
)

// exitError carries an exit code. A nil err means the code alone is reported,
// for example when some targets were blocked.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("exit code %d", e.code)
	}
	return e.err.Error()
}

func usageError(format string, args ...any) error {
	return &exitError{code: exitUsage, err: fmt.Errorf(format, args...)}
}

func notImplemented(feature string) error {
	return &exitError{code: exitUsage, err: fmt.Errorf("%s is not implemented yet", feature)}
}

func exitCode(err error, stderr io.Writer) int {
	if err == nil {
		return exitOK
	}
	var ee *exitError
	if errors.As(err, &ee) {
		if ee.err != nil {
			fmt.Fprintf(stderr, "buhin: %v\n", ee.err)
		}
		return ee.code
	}
	fmt.Fprintf(stderr, "buhin: %v\n", err)
	return exitPartial
}
