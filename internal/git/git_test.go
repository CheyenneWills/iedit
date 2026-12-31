package git_test

import (
    "os"
    "testing"
    "time"

    "iedit/internal/git"
    "iedit/internal/testkit"
)

// A git that does not finish is stopped after gitWait, with what it
// started: the editor waits for it no longer.
func TestGitWait(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    os.WriteFile(d+"/git", []byte("#!/bin/sh\nsleep 30 &\nsleep 30\n"), 0o755)
    t.Setenv("PATH", d+":"+os.Getenv("PATH"))
    old := git.Wait
    git.Wait = 200 * time.Millisecond
    t.Cleanup(func() { git.Wait = old })
    start := time.Now()
    _, _, ok := git.Lines(d, "", false, "status")
    testkit.Check(t, "a git that hangs: failed", ok, false)
    testkit.Check(t, "... soon", time.Since(start) < 3*time.Second, true)
}
