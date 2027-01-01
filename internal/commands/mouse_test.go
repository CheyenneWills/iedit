package commands_test

import (
    "fmt"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func TestMouseKeyNamesAndCommands(t *testing.T) {
    testkit.Ut(t)
    screen.ScrKeysInit()
    t.Cleanup(func() {
        editor.Scr.Aidkeys, editor.Scr.Keyfunc, editor.Scr.Keycmd, editor.Scr.Mouse, screen.BaseKeys = nil, nil, nil, false, nil
    })

    // Canonical mouse key names and alias handling.
    for _, c := range []struct {
        in      string
        aliases bool
        want    string
        ok      bool
    }{
        {"mouse1", false, "MOUSE1", true},
        {"s-c-mouse2", false, "C-S-MOUSE2", true},
        {"a-wheeldown", false, "A-WHEELDOWN", true},
        {"left", false, "", false},
        {"middle", false, "", false},
        {"c-c-mouse1", true, "", false},
        {"left", true, "MOUSE1", true},
        {"middle", true, "MOUSE2", true},
        {"right", true, "MOUSE3", true},
        {"back", true, "MOUSE4", true},
        {"forward", true, "MOUSE5", true},
        {"s-c-right", true, "C-S-MOUSE3", true},
        {"scrollleft", true, "WHEELLEFT", true},
    } {
        got, ok := screen.MouseKeyCanon(c.in, c.aliases)
        testkit.Check(t, "mouseKeyCanon "+c.in, fmt.Sprint(ok, " ", got), fmt.Sprint(c.ok, " ", c.want))
    }

    // SGR button decoding.
    for _, c := range []struct {
        b    int
        want string
        kind string
    }{
        {0, "MOUSE1", "left"},
        {1, "MOUSE2", "button"},
        {2, "MOUSE3", "button"},
        {16, "C-MOUSE1", "left"},
        {28, "C-A-S-MOUSE1", "left"},
        {64, "WHEELUP", "wheel"},
        {69, "S-WHEELDOWN", "wheel"},
        {66, "WHEELLEFT", "wheel"},
        {67, "WHEELRIGHT", "wheel"},
        {128, "MOUSE4", "button"},
        {129, "MOUSE5", "button"},
        {3, "", ""},
    } {
        got, kind := screen.MouseKeyName(c.b)
        testkit.Check(t, "mouseKeyName "+utils.Itoa(c.b), got+" "+kind, c.want+" "+c.kind)
    }

    v := testkit.Aview(t, []string{"one", "two"})
    screen.SetMouse(true)

    // SET MOUSE ON/OFF validation, binding, KEYDEF, reset, and QUERY.
    _, ok := commands.SetMouse(v, "")
    testkit.Check(t, "SET MOUSE empty fails", ok, false)
    _, ok = commands.SetMouse(v, "on extra")
    testkit.Check(t, "SET MOUSE ON extra fails", ok, false)
    _, ok = commands.SetMouse(v, "bogus")
    testkit.Check(t, "SET MOUSE bogus fails", ok, false)

    _, ok = commands.SetMouse(v, "middle command clipboard paste")
    testkit.Check(t, "SET MOUSE MIDDLE COMMAND", ok, true)
    _, ok = commands.SetMouse(v, "s-c-left keydef ; top; down")
    testkit.Check(t, "SET MOUSE S-C-LEFT KEYDEF", ok, true)
    _, ok = commands.SetKey(v, "wheeldown command forward 1")
    testkit.Check(t, "SET KEY WHEELDOWN", ok, true)
    _, ok = commands.SetKey(v, "right command right 1")
    testkit.Check(t, "SET KEY RIGHT stays arrow", fmt.Sprint(ok, " ", screen.KeymapOf(v).Cmd["RIGHT"], " ", screen.KeymapOf(v).Cmd["MOUSE3"]), "true right 1 ")

    testkit.Check(t, "QUERY MOUSE", testkit.Q(v, "mouse"), "MOUSE ON")
    testkit.Check(t, "QUERY MOUSE MIDDLE", testkit.Q(v, "mouse middle"), "MOUSE MOUSE2 COMMAND clipboard paste")
    testkit.Check(t, "QUERY MOUSE C-S-LEFT", testkit.Q(v, "mouse c-s-left"), "MOUSE C-S-MOUSE1 KEYDEF ; top; down")
    testkit.Check(t, "QUERY KEY S-C-MOUSE1", testkit.Q(v, "key s-c-mouse1"), "KEY C-S-MOUSE1 KEYDEF ; top; down")
    testkit.Check(t, "QUERY KEY WHEELDOWN not truncated", testkit.Q(v, "key *") != "" && testkit.Q(v, "key wheeldown") == "KEY WHEELDOWN COMMAND forward 1", true)

    qm, ok := commands.QueryGet(v, "mouse *")
    testkit.Check(t, "QUERY MOUSE *", fmt.Sprint(ok, " ", commands.QueryLinesAll(qm)),
        "true [MOUSE ON MOUSE C-S-MOUSE1 KEYDEF ; top; down MOUSE MOUSE2   COMMAND clipboard paste MOUSE WHEELDOWN COMMAND forward 1]")

    // EXTRACT /MOUSE/ keeps single-line ON|OFF; EXTRACT /MOUSE MIDDLE/ resolves alias.
    ex, ok := commands.ExtractValues(v, "/mouse/mouse middle/")
    testkit.Check(t, "EXTRACT mouse", fmt.Sprint(ok, " ", ex[0].Vals, " ", ex[1].Vals), "true [ON] [MOUSE2 COMMAND clipboard paste]")

    // Resetting removes binding; invalid QUERY MOUSE fails.
    _, ok = commands.SetMouse(v, "middle")
    testkit.Check(t, "SET MOUSE MIDDLE reset", fmt.Sprint(ok, " ", testkit.Q(v, "mouse middle")), "true MOUSE MOUSE2 (none)")
    _, ok = commands.QueryGet(v, "mouse bogus")
    testkit.Check(t, "QUERY MOUSE bogus fails", ok, false)

    // Key meanings for SHOWKEY.
    testkit.Check(t, "keyMeaning MOUSE1", commands.KeyMeaning(v, "MOUSE1"), "place cursor; drag marks a block")
    testkit.Check(t, "keyMeaning C-MOUSE1", commands.KeyMeaning(v, "C-MOUSE1"), "place cursor; drag marks a box block")
    testkit.Check(t, "keyMeaning WHEELUP", commands.KeyMeaning(v, "WHEELUP"), "scroll up")

    // Per-file KeyMap isolation for mouse actions.
    v1, sib, w := twoFiles(t)
    commands.SetMouse(v1, "right command top")
    testkit.Check(t, "per-file mouse keymap", screen.KeymapOf(sib).Cmd["MOUSE3"]+"|"+screen.KeymapOf(w).Cmd["MOUSE3"], "top|")
}

func TestScrMouseEventsAndDrag(t *testing.T) {
    testkit.Ut(t)
    screen.ScrKeysInit()
    editor.Scr.Rows, editor.Scr.Cols = 14, 60
    t.Cleanup(func() {
        editor.Scr.Aidkeys, editor.Scr.Keyfunc, editor.Scr.Keycmd, editor.Scr.Mouse, editor.Screens, screen.BaseKeys = nil, nil, nil, false, nil, nil
        editor.Scr.Fields, editor.Scr.FieldAt, editor.Scr.Drag, editor.Scr.Dragto, editor.Scr.MouseDown = nil, nil, nil, nil, ""
    })

    v1 := testkit.Aview(t, []string{"alpha", "beta", "gamma"})
    v2 := testkit.Aview(t, []string{"one", "two", "three"})
    commands.SetMouse(v1, "c-left command split")
    commands.SetMouse(v1, "middle command input mid")
    commands.SetKey(v1, "s-wheelup command top")
    commands.SetMouse(v2, "right command bottom")

    editor.Screens = []*editor.LScreen{
        {View: v1, Top: 1, Left: 1, Rows: 7, Cols: 60},
        {View: v2, Top: 8, Left: 1, Rows: 7, Cols: 60, Status: "draw"},
    }
    screen.CurScr = 1
    var fl []*editor.Field
    for i, s := range editor.Screens {
        lay, _, _ := screen.Layout(s.View, s.Top, s.Left, s.Rows, s.Cols, s.Status)
        for _, f := range lay {
            f.Scr = i + 1
            fl = append(fl, f)
        }
    }
    screen.Set(fl, 1, 1)
    screen.UseKeys(screen.KeymapOf(v1))

    // Find a DATA cell in screen 1 and screen 2.
    var s1r, s1c, s2r, s2c int
    for _, f := range editor.Scr.Fields {
        if f.Id.Kind == "DATA" && f.Id.L == 1 {
            if f.Scr == 1 && s1r == 0 {
                s1r, s1c = f.Row, f.Col+2
            } else if f.Scr == 2 && s2r == 0 {
                s2r, s2c = f.Row, f.Col+1
            }
        }
    }
    editor.Scr.Crow, editor.Scr.Ccol = 1, 1

    // Unbound MOUSE3 on screen 1 is ignored and does not move cursor.
    screen.Kbd.Mouse = [4]int{2, s1c, s1r, 1}
    m, aid := screen.MouseEvent()
    testkit.Check(t, "unbound MOUSE3 ignored", fmt.Sprint(m, "|", aid, "|", editor.Scr.Crow, ",", editor.Scr.Ccol), "||1,1")

    // Bound MOUSE2 on screen 1 moves cursor to clicked cell and returns MOUSE2.
    screen.Kbd.Mouse = [4]int{1, s1c, s1r, 1}
    m, aid = screen.MouseEvent()
    testkit.Check(t, "bound MOUSE2 press", fmt.Sprint(m, "|", aid, "|", editor.Scr.Crow, ",", editor.Scr.Ccol), fmt.Sprintf("MOUSE2||%d,%d", s1r, s1c))
    screen.Kbd.Mouse = [4]int{1, s1c, s1r, 0}
    m, aid = screen.MouseEvent()
    testkit.Check(t, "MOUSE2 release ignored", m+"|"+aid, "|")

    // Bound C-MOUSE1 click without drag fires C-MOUSE1 on release.
    screen.Kbd.Mouse = [4]int{16, s1c + 1, s1r, 1}
    m, aid = screen.MouseEvent()
    testkit.Check(t, "C-MOUSE1 press defers", m+"|"+aid, "|")
    screen.Kbd.Mouse = [4]int{16, s1c + 1, s1r, 0}
    m, aid = screen.MouseEvent()
    testkit.Check(t, "C-MOUSE1 click fires on release", fmt.Sprint(m, "|", editor.Scr.Ccol), fmt.Sprintf("C-MOUSE1|%d", s1c+1))

    // Bound C-MOUSE1 drag STILL emits MARKDRAG box block instead of running C-MOUSE1.
    screen.Kbd.Mouse = [4]int{16, s1c, s1r, 1}
    screen.MouseEvent()
    screen.Kbd.Mouse = [4]int{16 | 32, s1c + 2, s1r, 1}
    screen.MouseEvent()
    screen.Kbd.Mouse = [4]int{16, s1c + 2, s1r, 0}
    m, aid = screen.MouseEvent()
    testkit.Check(t, "C-MOUSE1 drag marks box", fmt.Sprint(m, "|", aid, "|", editor.Scr.Marked), fmt.Sprintf("|MARKDRAG|[%d %d %d %d 1]", s1r, s1c, s1r, s1c+2))

    // Unbound WHEELUP returns built-in AID; bound S-WHEELUP returns mapped key without moving cursor.
    editor.Scr.Crow, editor.Scr.Ccol = s1r, s1c
    screen.Kbd.Mouse = [4]int{64, s1c, s1r, 1}
    m, aid = screen.MouseEvent()
    testkit.Check(t, "unbound WHEELUP", m+"|"+aid, "|WHEELUP")
    screen.Kbd.Mouse = [4]int{64 | 4, s1c, s1r, 1}
    m, aid = screen.MouseEvent()
    testkit.Check(t, "bound S-WHEELUP keeps cursor", fmt.Sprint(m, "|", aid, "|", editor.Scr.Crow, ",", editor.Scr.Ccol), fmt.Sprintf("S-WHEELUP||%d,%d", s1r, s1c))

    // Clicking MOUSE3 on screen 2 resolves screen 2's keymap and moves cursor into screen 2.
    screen.Kbd.Mouse = [4]int{2, s2c, s2r, 1}
    m, aid = screen.MouseEvent()
    testkit.Check(t, "MOUSE3 on screen 2", fmt.Sprint(m, "|", aid, "|", editor.Scr.Crow, ",", editor.Scr.Ccol), fmt.Sprintf("MOUSE3||%d,%d", s2r, s2c))
}
