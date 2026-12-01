package main

import "testing"

// Blanks at the end of a command are the command's, as XEDIT has them:
// CINSERT, CREPLACE, CAPPEND, REPLACE, INPUT and C/abc/xxx... (no
// closing delimiter) keep them, and so does a PF key's command; LOCATE's
// string with no closing delimiter has them; FIND does not check them
// (a blank in its text is not checked).
func TestTrailingBlanks(t *testing.T) {
    ut(t)
    v := aview(t, []string{"abc def"})
    v.cur = 1
    bc(v, "clocate :4")
    check(t, "CINSERT with blanks after", bc(v, "cinsert foo   "), "abcfoo    def")
    check(t, "CHANGE with no closing delimiter", bc(v, "c/abc/xxx   "), "xxx   foo    def")
    check(t, "a command with blanks after it still works", bc(v, "top  "), "xxx   foo    def")
    v = aview(t, []string{"abcdef", "abc", "abc   x"})
    v.cur = 1
    bc(v, "clocate :3")
    check(t, "CREPLACE", bc(v, "creplace X  "), "abX  f|abc|abc   x")
    check(t, "CAPPEND", bc(v, "cappend Y  "), "abX  fY  |abc|abc   x")
    check(t, "REPLACE", bc(v, "replace Z  "), "Z  |abc|abc   x")
    check(t, "INPUT", bc(v, "input W  "), "Z  |W  |abc|abc   x")
    v.cur = 1
    bc(v, "locate /abc   ")
    check(t, "LOCATE: the blanks are the string's", v.cur, 4)
    v.cur = 1
    bc(v, "find abc   ")
    check(t, "FIND: blanks not checked", v.cur, 3)
    bc(v, "set pf5 cinsert X  ")
    check(t, "SET PF5", pfshow(v, "PF5"), "BEFORE cinsert X  ")
}
