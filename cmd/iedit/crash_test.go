package main

import (
    "os"
    "strings"
    "testing"
)

// A run-time error in a command is recovered, and its report written to
// the state directory.
func TestProtectWritesReport(t *testing.T) {
    t.Setenv("XDG_STATE_HOME", t.TempDir())
    _, errText := protect(func() string { panic("test failure") })
    if !strings.HasPrefix(errText, "test failure (report in ") {
        t.Fatalf("errText = %q", errText)
    }
    p := strings.TrimSuffix(strings.TrimPrefix(errText, "test failure (report in "), ")")
    data, err := os.ReadFile(p)
    if err != nil {
        t.Fatalf("no report: %v", err)
    }
    if !strings.Contains(string(data), "test failure") || !strings.Contains(string(data), "goroutine") {
        t.Errorf("report lacks the error or the stack:\n%s", data)
    }
}
