package screen_test

import (
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "testing"

    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
)

func TestIeditCommandAndDropFiles(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Chdir(d)
    t.Setenv("HOME", d)
    testkit.WriteFile(t, d+"/one.txt", "alpha\nbeta line two\n"+strings.Repeat("x", 100)+"\n")
    testkit.WriteFile(t, d+"/two.txt", "first\nsecond col target\nthird\n")
    testkit.WriteFile(t, d+"/space name.txt", "space line\n")
    testkit.WriteFile(t, d+"/it's here.txt", "quote line\n")
    testkit.WriteFile(t, d+"/café.txt", "coffee\n")
    os.MkdirAll(d+"/sub", 0755)

    v := editor.LoadFile(d+"/one.txt", false)
    editor.Ring = []*editor.View{v}
    t.Cleanup(func() {
        editor.Ring, screen.RingSwitch, screen.RingSwitchPos, editor.Scr.Drop, editor.Screens = nil, nil, nil, nil, nil
    })

    // gotoFilePos clamps lines and scrolls wide columns.
    v.DataLen = 40
    screen.GotoFilePos(v, 99, 80)
    testkit.Check(t, "gotoFilePos clamp+scroll", fmt.Sprint(v.Cur, " ", v.Colptr, " ", v.Hshift > 0, " ", v.Cursor != nil),
        "3 80 true true")

    // IEDIT command opens file:line:col and moves cursor when switching.
    screen.RingSwitch, screen.RingSwitchPos = nil, nil
    _, ok := editor.Command(v, "iedit two.txt:2:8", false, "")
    testkit.Check(t, "IEDIT two.txt:2:8 ok", ok && screen.RingSwitch != nil, true)
    testkit.Check(t, "two.txt position", fmt.Sprint(screen.RingSwitch.Cur, " ", screen.RingSwitch.Colptr, " ", screen.RingSwitch.Cursor != nil),
        "2 8 true")
    // Re-running on already open file updates target line/col.
    _, ok = editor.Command(v, "iedit two.txt:3:2", false, "")
    testkit.Check(t, "re-IEDIT two.txt:3:2", fmt.Sprint(ok, " ", screen.RingSwitch.Cur, " ", screen.RingSwitch.Colptr), "true 3 2")

    // Sibling view shown in another screen does not mutate the other screen's cursor before showInScreen.
    two := screen.RingSwitch
    two.Cur, two.Colptr, two.Cursor = 1, 1, nil
    editor.Screens = []*editor.LScreen{{View: v, Top: 1, Left: 1, Rows: 12, Cols: 80}, {View: screen.MakeSibling(two), Top: 13, Left: 1, Rows: 12, Cols: 80}}
    screen.CurScr = 1
    screen.RingSwitch, screen.RingSwitchPos = nil, nil
    _, ok = editor.Command(v, "iedit two.txt:2:6", false, "")
    testkit.Check(t, "multi-screen defers via ringSwitchPos", fmt.Sprint(ok, " ", two.Cur, " ", screen.RingSwitchPos), "true 1 [2 6]")
    screen.ShowInScreen(screen.CurScr, screen.RingSwitch)
    screen.GotoFilePos(editor.Screens[screen.CurScr-1].View, screen.RingSwitchPos[0], screen.RingSwitchPos[1])
    testkit.Check(t, "sibling updated in target screen", fmt.Sprint(editor.Screens[0].View.Cur, " ", editor.Screens[0].View.Colptr, " ", editor.Screens[1].View.Cur),
        "2 6 1")
    editor.Screens = nil

    // MEMORY names are not split on :line.
    _, ok = editor.Command(v, "iedit m:12 (memory", false, "")
    testkit.Check(t, "MEMORY name kept literal", fmt.Sprint(ok, " ", filepath.Base(screen.RingSwitch.Fname)), "true m:12")

    // dropFiles URI, single-quoted, backslash-escaped, newline-separated, ~/, and :line:col.
    specs, ok := screen.DropFiles("file://" + d + "/space%20name.txt\r\n")
    testkit.Check(t, "file:// URI", fmt.Sprint(ok, " ", len(specs), " ", specs[0].Name), "true 1 "+d+"/space name.txt")

    specs, ok = screen.DropFiles("'" + d + "/space name.txt' '" + d + "/it'\\''s here.txt' ")
    testkit.Check(t, "VTE single-quoted pair", fmt.Sprint(ok, " ", len(specs), " ", specs[1].Name), "true 2 "+d+"/it's here.txt")

    esc := strings.ReplaceAll(d+"/space name.txt", " ", "\\ ")
    specs, ok = screen.DropFiles(esc + " " + d + "/café.txt")
    testkit.Check(t, "backslash-escaped + UTF-8", fmt.Sprint(ok, " ", len(specs), " ", specs[0].Name, " ", specs[1].Name),
        "true 2 "+d+"/space name.txt "+d+"/café.txt")

    specs, ok = screen.DropFiles(d + "/space name.txt\n" + d + "/two.txt\n")
    testkit.Check(t, "newline unquoted with spaces", fmt.Sprint(ok, " ", len(specs)), "true 2")

    specs, ok = screen.DropFiles("~/one.txt\n")
    testkit.Check(t, "tilde path", fmt.Sprint(ok, " ", specs[0].Name), "true "+d+"/one.txt")

    specs, ok = screen.DropFiles(d + "/two.txt:2:4")
    testkit.Check(t, "dropped path:line:col", fmt.Sprint(ok, " ", specs[0].Name, " ", specs[0].Line, " ", specs[0].Col),
        "true "+d+"/two.txt 2 4")

    for _, bad := range []string{"", "   ", "/", "//", "///", "one.txt", d + "/missing.txt", "one " + d + "/one.txt"} {
        _, ok = screen.DropFiles(bad)
        testkit.Check(t, "reject non-drop "+bad, ok, false)
    }

    // openDroppedFiles opens multiple files and switches to the first.
    editor.Ring = []*editor.View{v}
    screen.RingSwitch, screen.RingSwitchPos = nil, nil
    _, ok = screen.OpenDroppedFiles(v, []editor.FileSpec{{Name: d + "/café.txt"}, {Name: d + "/space name.txt"}})
    testkit.Check(t, "openDroppedFiles multi", fmt.Sprint(ok, " ", len(editor.Ring), " ", filepath.Base(screen.RingSwitch.Fname)),
        "true 3 café.txt")

    // Narrow scrDropDraw does not panic at tiny screen sizes.
    oldRows, oldCols, oldPrev := editor.Scr.Rows, editor.Scr.Cols, editor.Scr.Prev
    defer func() { editor.Scr.Rows, editor.Scr.Cols, editor.Scr.Prev = oldRows, oldCols, oldPrev }()
    for _, sz := range [][2]int{{1, 1}, {4, 10}, {24, 80}} {
        editor.Scr.Rows, editor.Scr.Cols = sz[0], sz[1]
        screen.DropDraw([]editor.FileSpec{{Name: d + "/café.txt", Line: 2, Col: 3, HasPos: true}, {Name: d + "/two.txt"}})
    }
}
