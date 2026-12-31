package fuzzy_test

import (
    "strings"
    "syscall"
    "testing"
    "time"

    "iedit/internal/fuzzy"
    "iedit/internal/testkit"
)

// Wildcards: * and ? within a name, ** across directories, [set] and
// [!set] (a ] first in the set is one of it; no set matches /); a
// pattern with many *s is quick even when it cannot match.
func TestGlobMatch(t *testing.T) {
    for _, c := range []struct {
        p, s string
        want bool
    }{
        {"*.go", "a.go", true}, {"*.go", "d/a.go", false}, {"**/*.go", "d/e/a.go", true},
        {"a?c", "abc", true}, {"a?c", "a/c", false}, {"[ab]x", "bx", true}, {"[ab]x", "cx", false},
        {"[!a]x", "bx", true}, {"[!a]x", "ax", false}, {"a[!b]c", "a/c", false},
        {"[]]", "]", true}, {"[!]]x", "ax", true}, {"[!]]x", "]x", false},
        {"[!]", "[!]", true}, {"[!]", "a", false}, {"src/**", "src/a/b", true},
    } {
        testkit.Check(t, c.p+" ~ "+c.s, fuzzy.GlobMatch(c.p, c.s), c.want)
    }
    start := time.Now()
    p := strings.Repeat("*a", 30) + "b"
    testkit.Check(t, "many *s, no match", fuzzy.GlobMatch(p, strings.Repeat("a", 200)), false)
    testkit.Check(t, "... quickly", time.Since(start) < time.Second, true)
}

// A FIFO is not a text file, and looking at one does not wait.
func TestFuzzyBinaryFifo(t *testing.T) {
    p := t.TempDir() + "/fifo"
    if err := syscall.Mkfifo(p, 0o600); err != nil {
        t.Skip(err)
    }
    testkit.Check(t, "FIFO", fuzzy.Binary(p), true)
}
