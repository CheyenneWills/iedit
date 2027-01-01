package commands_test

import (
    "testing"

    "iedit/internal/testkit"
)

// SET STAY ON: the current line moves only for a locate, the / prefix
// command, or its own deletion -- not for COPY, DUPLICAT, REPEAT or SORT
// (MOVE and MERGE take it from where it was).
func TestStayOn(t *testing.T) {
    testkit.Ut(t)
    lines := []string{"a", "b", "c", "d", "e", "f"}
    run := func(c string, stay bool) int {
        v := testkit.Aview(t, lines)
        v.Stay = stay
        v.Cur = 3
        v.Fd.History = []string{"cappend !"}
        testkit.Bc(v, c)
        return v.Cur
    }
    for _, c := range []struct {
        cmd     string
        off, on int
    }{
        {"duplicat 2", 5, 3},
        {"duplicat 1 -2", 5, 3},
        {"copy 1 :5", 6, 3},
        {"copy 1 :1", 2, 4}, // (STAY ON: the same line, the copy before it)
        {"repeat 3", 5, 3},
        {"sort 3 1 1", 5, 3},
        {"move 1 :5", 5, 5},
        {":5", 5, 5},
    } {
        testkit.Check(t, c.cmd+" STAY OFF", run(c.cmd, false), c.off)
        testkit.Check(t, c.cmd+" STAY ON", run(c.cmd, true), c.on)
    }
}
