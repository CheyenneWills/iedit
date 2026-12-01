package main

import "testing"

// SET and QUERY CTLCHAR: the escape character, control characters with
// PROTECT|NOPROTECT, a color, HIGH|NOHIGH|INVISIBLE and PSx (taken, not
// used); c OFF and OFF; the operands refused.
func TestCtlchar(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a"})
    check(t, "QUERY CTLCHAR, none", q(v, "ctlchar"), "CTLCHAR OFF")
    check(t, "SET CTLCHAR alone", bc(v, "set ctlchar"), "ERROR Missing operand(s)")
    check(t, "c alone", bc(v, "set ctlchar !"), "ERROR Missing operand(s)")
    check(t, "two characters", bc(v, "set ctlchar ab escape"), "ERROR Invalid operand: ab")
    check(t, "not a color", bc(v, "set ctlchar ? sparkly"), "ERROR Invalid operand: sparkly")
    bc(v, "set ctlchar ! escape")
    bc(v, "set ctlchar ? noprotect red ps0")
    bc(v, "set ctlchar % protect high")
    check(t, "QUERY CTLCHAR", q(v, "ctlchar"), "CTLCHAR ON ! %?")
    check(t, "QUERY CTLCHAR ?", q(v, "ctlchar ?"), "CTLCHAR NOPROTECT RED NONE NOHIGH PS0")
    check(t, "QUERY CTLCHAR %", q(v, "ctlchar %"), "CTLCHAR PROTECT DEFAULT NONE HIGH PS0")
    bc(v, "set ctlchar % invisible")
    check(t, "INVISIBLE", q(v, "ctlchar %"), "CTLCHAR PROTECT DEFAULT NONE INVISIBLE PS0")
    bc(v, "set ctlchar ? off")
    check(t, "c OFF", q(v, "ctlchar"), "CTLCHAR ON ! %")
    bc(v, "set ctlchar off")
    check(t, "OFF", q(v, "ctlchar"), "CTLCHAR OFF")
}

// SET SCREEN DEFINE: screens as given, QUERY SCREEN giving them; too
// small, outside the terminal, or one over another, refused.
func TestScreenDefine(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a"})
    ring = []*View{v}
    t.Cleanup(func() { ring = nil; screens = nil })
    screensInit(v)
    check(t, "DEFINE two side by side", bc(v, "set screen define 16 40 1 1 16 40 1 41"), "a")
    check(t, "QUERY SCREEN", q(v, "screen"), "SCREEN DEFINE 16 40 1 1 16 40 1 41")
    check(t, "not groups of four", bc(v, "set screen define 16 40 1"), "ERROR Invalid operand: 16 40 1")
    check(t, "overlapping", bc(v, "set screen define 16 40 1 1 8 40 5 30") != "a", true)
    check(t, "outside the terminal", bc(v, "set screen define 16 40 1 1 16 50 1 41") != "a", true)
    check(t, "too small", bc(v, "set screen define 4 40 1 1") != "a", true)
}
