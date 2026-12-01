package main

import "testing"

// A key's commands leave the current line where it is, unless moving it
// is what they are for (keyline.go).
func TestKeyMovesLine(t *testing.T) {
    ut(t)
    for _, c := range []struct {
        cmd  string
        want bool
    }{
        {"SPLTJOIN", false}, {"sos lineadd", false}, {"cinsert x", false},
        {"dup", false}, {"set stay on", false}, {"stay on", false},
        {"FORWARD", true}, {"backward 2", true}, {"next", true}, {"up 3", true},
        {"top", true}, {"bot", true}, {"/foo/", true}, {":5", true}, {"-3", true},
        {"locate /x/", true}, {"find abc", true}, {"=", true}, {"?", true},
        {"sos makecurr", true}, {"command next", true}, {"cmatch", true},
        {"lsp diag next", true}, {"mymacro", true}, {"macro pchange", true}, {"undo", true},
    } {
        check(t, c.cmd, keyMovesLine(c.cmd), c.want)
    }
    putSynonym(&Synonym{name: "GOD", min: 3, def: "DOWN"})
    defer removeSynonym("GOD")
    check(t, "a synonym for DOWN", keyMovesLine("god 2"), true)
}

func TestKeyKeepLine(t *testing.T) {
    ut(t)
    lines := []string{"one", "two three", "four", "five"}
    run := func(cmd string, cur int, stay bool) (int, string) {
        v := aview(t, lines)
        v.cur, v.stay = cur, stay
        keyKeepLine(v, []string{cmd}, func() (string, bool) { return runLines(v, cmd) })
        return v.cur, joined(v)
    }
    for _, stay := range []bool{false, true} {
        c, _ := run("duplicat 2", 2, stay)
        check(t, "DUPLICAT by a key: the line stays", c, 2)
        c, _ = run("add 2", 2, stay)
        check(t, "ADD by a key", c, 2)
        c, _ = run("next 2", 2, stay)
        check(t, "NEXT by a key moves it", c, 4)
    }
    c, j := run("delete", 2, false)
    check(t, "its own deletion moves it", j+" "+itoa(c), "one|four|five 2")
    c, _ = run("copy 1 :1", 3, false)
    check(t, "lines put before it: the same line", c, 4)
    c, _ = run("delete", 0, false)
    check(t, "Top of File stays", c, 0)
}
