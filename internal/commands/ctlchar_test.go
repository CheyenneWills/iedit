package commands_test

import (
    "testing"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
)

// SET and QUERY CTLCHAR: the escape character, control characters with
// PROTECT|NOPROTECT, a color, HIGH|NOHIGH|INVISIBLE and PSx (taken, not
// used); c OFF and OFF; the operands refused.
func TestCtlchar(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    testkit.Check(t, "QUERY CTLCHAR, none", testkit.Q(v, "ctlchar"), "CTLCHAR OFF")
    testkit.Check(t, "SET CTLCHAR alone", testkit.Bc(v, "set ctlchar"), "ERROR Missing operand(s)")
    testkit.Check(t, "c alone", testkit.Bc(v, "set ctlchar !"), "ERROR Missing operand(s)")
    testkit.Check(t, "two characters", testkit.Bc(v, "set ctlchar ab escape"), "ERROR Invalid operand: ab")
    testkit.Check(t, "not a color", testkit.Bc(v, "set ctlchar ? sparkly"), "ERROR Invalid operand: sparkly")
    testkit.Bc(v, "set ctlchar ! escape")
    testkit.Bc(v, "set ctlchar ? noprotect red ps0")
    testkit.Bc(v, "set ctlchar % protect high")
    testkit.Check(t, "QUERY CTLCHAR", testkit.Q(v, "ctlchar"), "CTLCHAR ON ! %?")
    testkit.Check(t, "QUERY CTLCHAR ?", testkit.Q(v, "ctlchar ?"), "CTLCHAR NOPROTECT RED NONE NOHIGH PS0")
    testkit.Check(t, "QUERY CTLCHAR %", testkit.Q(v, "ctlchar %"), "CTLCHAR PROTECT DEFAULT NONE HIGH PS0")
    testkit.Bc(v, "set ctlchar % invisible")
    testkit.Check(t, "INVISIBLE", testkit.Q(v, "ctlchar %"), "CTLCHAR PROTECT DEFAULT NONE INVISIBLE PS0")
    testkit.Bc(v, "set ctlchar ? off")
    testkit.Check(t, "c OFF", testkit.Q(v, "ctlchar"), "CTLCHAR ON ! %")
    testkit.Bc(v, "set ctlchar off")
    testkit.Check(t, "OFF", testkit.Q(v, "ctlchar"), "CTLCHAR OFF")
}

// SET SCREEN DEFINE: screens as given, QUERY SCREEN giving them; too
// small, outside the terminal, or one over another, refused.
func TestScreenDefine(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a"})
    editor.Ring = []*editor.View{v}
    t.Cleanup(func() { editor.Ring = nil; editor.Screens = nil })
    screen.ScreensInit(v)
    testkit.Check(t, "DEFINE two side by side", testkit.Bc(v, "set screen define 16 40 1 1 16 40 1 41"), "a")
    testkit.Check(t, "QUERY SCREEN", testkit.Q(v, "screen"), "SCREEN DEFINE 16 40 1 1 16 40 1 41")
    testkit.Check(t, "not groups of four", testkit.Bc(v, "set screen define 16 40 1"), "ERROR Invalid operand: 16 40 1")
    testkit.Check(t, "overlapping", testkit.Bc(v, "set screen define 16 40 1 1 8 40 5 30") != "a", true)
    testkit.Check(t, "outside the terminal", testkit.Bc(v, "set screen define 16 40 1 1 16 50 1 41") != "a", true)
    testkit.Check(t, "too small", testkit.Bc(v, "set screen define 4 40 1 1") != "a", true)
}
