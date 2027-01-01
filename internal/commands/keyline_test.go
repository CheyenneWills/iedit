package commands_test

import (
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// A key's commands leave the current line where it is, unless moving it
// is what they are for (keyline.go).
func TestKeyMovesLine(t *testing.T) {
    testkit.Ut(t)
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
        testkit.Check(t, c.cmd, commands.KeyMovesLine(c.cmd), c.want)
    }
    commands.PutSynonym(&editor.Synonym{Name: "GOD", Min: 3, Def: "DOWN"})
    defer commands.RemoveSynonym("GOD")
    testkit.Check(t, "a synonym for DOWN", commands.KeyMovesLine("god 2"), true)
}

func TestKeyKeepLine(t *testing.T) {
    testkit.Ut(t)
    lines := []string{"one", "two three", "four", "five"}
    run := func(cmd string, cur int, stay bool) (int, string) {
        v := testkit.Aview(t, lines)
        v.Cur, v.Stay = cur, stay
        commands.KeyKeepLine(v, []string{cmd}, func() (string, bool) { return editor.RunLines(v, cmd) })
        return v.Cur, testkit.Joined(v)
    }
    for _, stay := range []bool{false, true} {
        c, _ := run("duplicat 2", 2, stay)
        testkit.Check(t, "DUPLICAT by a key: the line stays", c, 2)
        c, _ = run("add 2", 2, stay)
        testkit.Check(t, "ADD by a key", c, 2)
        c, _ = run("next 2", 2, stay)
        testkit.Check(t, "NEXT by a key moves it", c, 4)
    }
    c, j := run("delete", 2, false)
    testkit.Check(t, "its own deletion moves it", j+" "+utils.Itoa(c), "one|four|five 2")
    c, _ = run("copy 1 :1", 3, false)
    testkit.Check(t, "lines put before it: the same line", c, 4)
    c, _ = run("delete", 0, false)
    testkit.Check(t, "Top of File stays", c, 0)
}
