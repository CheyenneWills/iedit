package commands_test

import (
    "testing"

    "iedit/internal/testkit"
)

// Blanks at the end of a command are the command's, as XEDIT has them:
// CINSERT, CREPLACE, CAPPEND, REPLACE, INPUT and C/abc/xxx... (no
// closing delimiter) keep them, and so does a PF key's command; LOCATE's
// string with no closing delimiter has them; FIND does not check them
// (a blank in its text is not checked).
func TestTrailingBlanks(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"abc def"})
    v.Cur = 1
    testkit.Bc(v, "clocate :4")
    testkit.Check(t, "CINSERT with blanks after", testkit.Bc(v, "cinsert foo   "), "abcfoo    def")
    testkit.Check(t, "CHANGE with no closing delimiter", testkit.Bc(v, "c/abc/xxx   "), "xxx   foo    def")
    testkit.Check(t, "a command with blanks after it still works", testkit.Bc(v, "top  "), "xxx   foo    def")
    v = testkit.Aview(t, []string{"abcdef", "abc", "abc   x"})
    v.Cur = 1
    testkit.Bc(v, "clocate :3")
    testkit.Check(t, "CREPLACE", testkit.Bc(v, "creplace X  "), "abX  f|abc|abc   x")
    testkit.Check(t, "CAPPEND", testkit.Bc(v, "cappend Y  "), "abX  fY  |abc|abc   x")
    testkit.Check(t, "REPLACE", testkit.Bc(v, "replace Z  "), "Z  |abc|abc   x")
    testkit.Check(t, "INPUT", testkit.Bc(v, "input W  "), "Z  |W  |abc|abc   x")
    v.Cur = 1
    testkit.Bc(v, "locate /abc   ")
    testkit.Check(t, "LOCATE: the blanks are the string's", v.Cur, 4)
    v.Cur = 1
    testkit.Bc(v, "find abc   ")
    testkit.Check(t, "FIND: blanks not checked", v.Cur, 3)
    testkit.Bc(v, "set pf5 cinsert X  ")
    testkit.Check(t, "SET PF5", testkit.Pfshow(v, "PF5"), "BEFORE cinsert X  ")
}
