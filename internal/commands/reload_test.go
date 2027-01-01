package commands_test

import (
    "fmt"
    "os"
    "testing"
    "time"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
)

// RELOAD: the file read from disk again -- one change UNDO takes back;
// refused with changes unless FORCE; read anew (no UNDO past it) when
// the file's character set changed; SAVE afterward is not refused as
// "changed on disk".
func TestReload(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Chdir(d)
    f := d + "/f.txt"
    testkit.WriteFile(t, f, "one\ntwo\nthree\n")
    v := editor.LoadFile(f, false)
    editor.Ring = []*editor.View{v}
    t.Cleanup(func() { editor.Ring, screen.RingSwitch = nil, nil })
    run := func(c string) (bool, string) {
        v.Msgs = nil
        var ok bool
        testkit.Step(v, func() { _, ok = editor.Command(v, c, false, "") })
        return ok, testkit.MsgOf(v)
    }
    later := func(text string) {
        // (a different time, as another program's write would have)
        testkit.WriteFile(t, f, text)
        tm := time.Now().Add(time.Duration(len(text)) * time.Second)
        os.Chtimes(f, tm, tm)
    }
    v.Cur = 3
    later("one\nTWO\nthree\nfour\n")
    ok, m := run("reload")
    testkit.Check(t, "RELOAD", fmt.Sprint(ok, " ", testkit.Joined(v), " ", v.Fd.Alt, " ", v.Cur), "true one|TWO|three|four 0 3")
    testkit.Check(t, "its message", m, "'"+f+"' read again: 4 line(s)")
    run("undo")
    testkit.Check(t, "UNDO takes it back, a change", fmt.Sprint(testkit.Joined(v), " ", v.Fd.Alt > 0), "one|two|three true")
    run("redo")
    testkit.Check(t, "REDO: as on disk again, no changes", fmt.Sprint(testkit.Joined(v), " ", v.Fd.Alt), "one|TWO|three|four 0")

    run(":1")
    run("c/one/ONE/")
    later("1\n2\n")
    ok, m = run("reload")
    testkit.Check(t, "RELOAD with changes: refused", fmt.Sprint(ok, " ", m, " ", testkit.Joined(v)),
        "false File has been changed; type RELOAD FORCE to read it again anyway ONE|TWO|three|four")
    ok, _ = run("reload force")
    testkit.Check(t, "RELOAD FORCE", fmt.Sprint(ok, " ", testkit.Joined(v), " ", v.Fd.Alt, " ", v.Cur), "true 1|2 0 1")
    run(":1")
    run("c/1/x/")
    ok, m = run("save")
    testkit.Check(t, "SAVE after it: not refused as changed on disk", fmt.Sprint(ok, " ", readFileT(t, f)), "true x\n2\n")

    // (the file now Latin-1: read anew, UNDO not past it)
    later("caf\xe9\n")
    ok, _ = run("reload")
    testkit.Check(t, "RELOAD: now Latin-1", fmt.Sprint(ok, " ", v.Codec.Kind, " ", editor.ToUTF8(v, v.Lt(1)), " ", v.Fd.Alt), "true LATIN1 café 0")
    testkit.Check(t, "it says UNDO cannot take it back", fmt.Sprint(v.Msgs), "['"+f+"' read again: 1 line(s) Its characters are not as they were: UNDO cannot take this back Not UTF-8: shown as Latin-1]")
    ok, m = run("undo")
    testkit.Check(t, "UNDO: nothing", fmt.Sprint(ok, " ", m, " ", editor.ToUTF8(v, v.Lt(1))), "false Nothing to undo café")
    run(":1")
    run("c/a/A/")
    run("save")
    testkit.Check(t, "saved in Latin-1 again", readFileT(t, f), "cAf\xe9\n")

    ok, m = run("reload x")
    testkit.Check(t, "RELOAD x", fmt.Sprint(ok, " ", m), "false Invalid operand: x")
    os.Remove(f)
    ok, m = run("reload")
    testkit.Check(t, "RELOAD of a file that is gone: refused, the lines kept", fmt.Sprint(ok, " ", editor.ToUTF8(v, v.Lt(1))), "false cAfé")
    mv := editor.LoadFile("mem", true)
    _, ok = editor.Command(mv, "reload", false, "")
    testkit.Check(t, "RELOAD of a file only in memory", fmt.Sprint(ok, " ", testkit.MsgOf(mv)), "false This file is only in memory: there is nothing to read again")
}

func readFileT(t *testing.T, f string) string {
    t.Helper()
    b, err := os.ReadFile(f)
    if err != nil {
        t.Fatal(err)
    }
    return string(b)
}
