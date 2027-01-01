//go:build !linux

// The pseudo-terminal SHELL -TERMINAL runs a command in: on systems
// other than Linux none yet, so the command writes to a pipe instead
// (output.go) -- it runs as before, though some programs then write
// their output in blocks, or without colors.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package utils

import (
    "errors"
    "os"
)

func PtyOpen(cols, rows int) (*os.File, *os.File, error) {
    return nil, nil, errors.New("no pseudo-terminal here")
}
