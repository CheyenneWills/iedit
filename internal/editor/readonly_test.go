package editor_test

import (
    "fmt"
    "testing"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
)

// SET READONLY ON: the text cannot be changed -- commands, UNDO, input
// mode, prefix commands -- and a command that tried fails, nothing
// changed and ALT as it was; the file's text is protected on the screen;
// RELOAD and SAVE still work; the ID line says R/O; OFF again changes.
func TestReadonly(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/f.txt", "one\ntwo\nthree\n")
    v := editor.LoadFile(d+"/f.txt", false)
    editor.Ring = []*editor.View{v}
    t.Cleanup(func() { editor.Ring = nil })
    testkit.Bc(v, "set readonly on")
    testkit.Check(t, "QUERY READONLY", testkit.Q(v, "readonly"), "READONLY ON")
    v.Cur = 1
    for _, c := range []string{"c/one/ONE/ * *", "delete 1", "input new line", "add", "split", "undo", "input", "powerinp", "sos lineadd"} {
        v.Cur, v.Inputmode = 1, ""
        r := testkit.Bc(v, c, 1, 1)
        testkit.Check(t, c+": refused", fmt.Sprint(r, " | ", testkit.Joined(v), " ", v.Fd.Alt),
            "ERROR "+editor.RoMessage+" | one|two|three 0")
    }
    id, _ := screen.Idline(v, 60)
    testkit.Check(t, "the ID line says R/O", fmt.Sprint(len(id) > 0 && id[len(id)-3:] == "R/O"), "true")
    testkit.WriteFile(t, d+"/f.txt", "uno\n")
    testkit.Bc(v, "reload")
    testkit.Check(t, "RELOAD reads it again all the same", fmt.Sprint(testkit.Joined(v), " ", v.Fd.Readonly), "uno true")
    testkit.Bc(v, "set readonly off")
    testkit.Bc(v, "c/uno/one/ * *", 1, 1)
    testkit.Check(t, "OFF: changed again", testkit.Joined(v), "one")
}
