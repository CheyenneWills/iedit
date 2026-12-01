package main

import (
    "fmt"
    "testing"
)

// SET READONLY ON: the text cannot be changed -- commands, UNDO, input
// mode, prefix commands -- and a command that tried fails, nothing
// changed and ALT as it was; the file's text is protected on the screen;
// RELOAD and SAVE still work; the ID line says R/O; OFF again changes.
func TestReadonly(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/f.txt", "one\ntwo\nthree\n")
    v := loadFile(d+"/f.txt", false)
    ring = []*View{v}
    t.Cleanup(func() { ring = nil })
    bc(v, "set readonly on")
    check(t, "QUERY READONLY", q(v, "readonly"), "READONLY ON")
    v.cur = 1
    for _, c := range []string{"c/one/ONE/ * *", "delete 1", "input new line", "add", "split", "undo", "input", "powerinp", "sos lineadd"} {
        v.cur, v.inputmode = 1, ""
        r := bc(v, c, 1, 1)
        check(t, c+": refused", fmt.Sprint(r, " | ", joined(v), " ", v.fd.alt),
            "ERROR "+roMessage+" | one|two|three 0")
    }
    id, _ := idline(v, 60)
    check(t, "the ID line says R/O", fmt.Sprint(len(id) > 0 && id[len(id)-3:] == "R/O"), "true")
    writeFile(t, d+"/f.txt", "uno\n")
    bc(v, "reload")
    check(t, "RELOAD reads it again all the same", fmt.Sprint(joined(v), " ", v.fd.readonly), "uno true")
    bc(v, "set readonly off")
    bc(v, "c/uno/one/ * *", 1, 1)
    check(t, "OFF: changed again", joined(v), "one")
}
