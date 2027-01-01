package main

import (
    "os"
    "testing"

    "iedit/internal/testkit"
)

// TestMain runs the tests from the top of the source tree, where the
// grammars, the help and the tests' files are.
func TestMain(m *testing.M) { os.Exit(testkit.TestMain(m)) }
