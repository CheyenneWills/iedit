package main

import (
    "fmt"
    "testing"
)

func TestMouseKeyNamesAndCommands(t *testing.T) {
    ut(t)
    scrKeysInit()
    t.Cleanup(func() { scr.aidkeys, scr.keyfunc, scr.keycmd, scr.mouse, baseKeys = nil, nil, nil, false, nil })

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
        got, ok := mouseKeyCanon(c.in, c.aliases)
        check(t, "mouseKeyCanon "+c.in, fmt.Sprint(ok, " ", got), fmt.Sprint(c.ok, " ", c.want))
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
        got, kind := mouseKeyName(c.b)
        check(t, "mouseKeyName "+itoa(c.b), got+" "+kind, c.want+" "+c.kind)
    }

    v := aview(t, []string{"one", "two"})
    scrSetMouse(true)

    // SET MOUSE ON/OFF validation, binding, KEYDEF, reset, and QUERY.
    _, ok := setMouse(v, "")
    check(t, "SET MOUSE empty fails", ok, false)
    _, ok = setMouse(v, "on extra")
    check(t, "SET MOUSE ON extra fails", ok, false)
    _, ok = setMouse(v, "bogus")
    check(t, "SET MOUSE bogus fails", ok, false)

    _, ok = setMouse(v, "middle command clipboard paste")
    check(t, "SET MOUSE MIDDLE COMMAND", ok, true)
    _, ok = setMouse(v, "s-c-left keydef ; top; down")
    check(t, "SET MOUSE S-C-LEFT KEYDEF", ok, true)
    _, ok = setKey(v, "wheeldown command forward 1")
    check(t, "SET KEY WHEELDOWN", ok, true)
    _, ok = setKey(v, "right command right 1")
    check(t, "SET KEY RIGHT stays arrow", fmt.Sprint(ok, " ", keymapOf(v).cmd["RIGHT"], " ", keymapOf(v).cmd["MOUSE3"]), "true right 1 ")

    check(t, "QUERY MOUSE", q(v, "mouse"), "MOUSE ON")
    check(t, "QUERY MOUSE MIDDLE", q(v, "mouse middle"), "MOUSE MOUSE2 COMMAND clipboard paste")
    check(t, "QUERY MOUSE C-S-LEFT", q(v, "mouse c-s-left"), "MOUSE C-S-MOUSE1 KEYDEF ; top; down")
    check(t, "QUERY KEY S-C-MOUSE1", q(v, "key s-c-mouse1"), "KEY C-S-MOUSE1 KEYDEF ; top; down")
    check(t, "QUERY KEY WHEELDOWN not truncated", q(v, "key *") != "" && q(v, "key wheeldown") == "KEY WHEELDOWN COMMAND forward 1", true)

    qm, ok := queryGet(v, "mouse *")
    check(t, "QUERY MOUSE *", fmt.Sprint(ok, " ", queryLinesAll(qm)),
        "true [MOUSE ON MOUSE C-S-MOUSE1 KEYDEF ; top; down MOUSE MOUSE2   COMMAND clipboard paste MOUSE WHEELDOWN COMMAND forward 1]")

    // EXTRACT /MOUSE/ keeps single-line ON|OFF; EXTRACT /MOUSE MIDDLE/ resolves alias.
    ex, ok := extractValues(v, "/mouse/mouse middle/")
    check(t, "EXTRACT mouse", fmt.Sprint(ok, " ", ex[0].vals, " ", ex[1].vals), "true [ON] [MOUSE2 COMMAND clipboard paste]")

    // Resetting removes binding; invalid QUERY MOUSE fails.
    _, ok = setMouse(v, "middle")
    check(t, "SET MOUSE MIDDLE reset", fmt.Sprint(ok, " ", q(v, "mouse middle")), "true MOUSE MOUSE2 (none)")
    _, ok = queryGet(v, "mouse bogus")
    check(t, "QUERY MOUSE bogus fails", ok, false)

    // Key meanings for SHOWKEY.
    check(t, "keyMeaning MOUSE1", keyMeaning(v, "MOUSE1"), "place cursor; drag marks a block")
    check(t, "keyMeaning C-MOUSE1", keyMeaning(v, "C-MOUSE1"), "place cursor; drag marks a box block")
    check(t, "keyMeaning WHEELUP", keyMeaning(v, "WHEELUP"), "scroll up")

    // Per-file KeyMap isolation for mouse actions.
    v1, sib, w := twoFiles(t)
    setMouse(v1, "right command top")
    check(t, "per-file mouse keymap", keymapOf(sib).cmd["MOUSE3"]+"|"+keymapOf(w).cmd["MOUSE3"], "top|")
}

func TestScrMouseEventsAndDrag(t *testing.T) {
    ut(t)
    scrKeysInit()
    scr.rows, scr.cols = 14, 60
    t.Cleanup(func() {
        scr.aidkeys, scr.keyfunc, scr.keycmd, scr.mouse, screens, baseKeys = nil, nil, nil, false, nil, nil
        scr.fields, scr.fieldAt, scr.drag, scr.dragto, scr.mouseDown = nil, nil, nil, nil, ""
    })

    v1 := aview(t, []string{"alpha", "beta", "gamma"})
    v2 := aview(t, []string{"one", "two", "three"})
    setMouse(v1, "c-left command split")
    setMouse(v1, "middle command input mid")
    setKey(v1, "s-wheelup command top")
    setMouse(v2, "right command bottom")

    screens = []*LScreen{
        {view: v1, top: 1, left: 1, rows: 7, cols: 60},
        {view: v2, top: 8, left: 1, rows: 7, cols: 60, status: "draw"},
    }
    curScr = 1
    var fl []*Field
    for i, s := range screens {
        lay, _, _ := layout(s.view, s.top, s.left, s.rows, s.cols, s.status)
        for _, f := range lay {
            f.scr = i + 1
            fl = append(fl, f)
        }
    }
    scrSet(fl, 1, 1)
    useKeys(keymapOf(v1))

    // Find a DATA cell in screen 1 and screen 2.
    var s1r, s1c, s2r, s2c int
    for _, f := range scr.fields {
        if f.id.kind == "DATA" && f.id.l == 1 {
            if f.scr == 1 && s1r == 0 {
                s1r, s1c = f.row, f.col+2
            } else if f.scr == 2 && s2r == 0 {
                s2r, s2c = f.row, f.col+1
            }
        }
    }
    scr.crow, scr.ccol = 1, 1

    // Unbound MOUSE3 on screen 1 is ignored and does not move cursor.
    kbd.mouse = [4]int{2, s1c, s1r, 1}
    m, aid := scrMouseEvent()
    check(t, "unbound MOUSE3 ignored", fmt.Sprint(m, "|", aid, "|", scr.crow, ",", scr.ccol), "||1,1")

    // Bound MOUSE2 on screen 1 moves cursor to clicked cell and returns MOUSE2.
    kbd.mouse = [4]int{1, s1c, s1r, 1}
    m, aid = scrMouseEvent()
    check(t, "bound MOUSE2 press", fmt.Sprint(m, "|", aid, "|", scr.crow, ",", scr.ccol), fmt.Sprintf("MOUSE2||%d,%d", s1r, s1c))
    kbd.mouse = [4]int{1, s1c, s1r, 0}
    m, aid = scrMouseEvent()
    check(t, "MOUSE2 release ignored", m+"|"+aid, "|")

    // Bound C-MOUSE1 click without drag fires C-MOUSE1 on release.
    kbd.mouse = [4]int{16, s1c + 1, s1r, 1}
    m, aid = scrMouseEvent()
    check(t, "C-MOUSE1 press defers", m+"|"+aid, "|")
    kbd.mouse = [4]int{16, s1c + 1, s1r, 0}
    m, aid = scrMouseEvent()
    check(t, "C-MOUSE1 click fires on release", fmt.Sprint(m, "|", scr.ccol), fmt.Sprintf("C-MOUSE1|%d", s1c+1))

    // Bound C-MOUSE1 drag STILL emits MARKDRAG box block instead of running C-MOUSE1.
    kbd.mouse = [4]int{16, s1c, s1r, 1}
    scrMouseEvent()
    kbd.mouse = [4]int{16 | 32, s1c + 2, s1r, 1}
    scrMouseEvent()
    kbd.mouse = [4]int{16, s1c + 2, s1r, 0}
    m, aid = scrMouseEvent()
    check(t, "C-MOUSE1 drag marks box", fmt.Sprint(m, "|", aid, "|", scr.marked), fmt.Sprintf("|MARKDRAG|[%d %d %d %d 1]", s1r, s1c, s1r, s1c+2))

    // Unbound WHEELUP returns built-in AID; bound S-WHEELUP returns mapped key without moving cursor.
    scr.crow, scr.ccol = s1r, s1c
    kbd.mouse = [4]int{64, s1c, s1r, 1}
    m, aid = scrMouseEvent()
    check(t, "unbound WHEELUP", m+"|"+aid, "|WHEELUP")
    kbd.mouse = [4]int{64 | 4, s1c, s1r, 1}
    m, aid = scrMouseEvent()
    check(t, "bound S-WHEELUP keeps cursor", fmt.Sprint(m, "|", aid, "|", scr.crow, ",", scr.ccol), fmt.Sprintf("S-WHEELUP||%d,%d", s1r, s1c))

    // Clicking MOUSE3 on screen 2 resolves screen 2's keymap and moves cursor into screen 2.
    kbd.mouse = [4]int{2, s2c, s2r, 1}
    m, aid = scrMouseEvent()
    check(t, "MOUSE3 on screen 2", fmt.Sprint(m, "|", aid, "|", scr.crow, ",", scr.ccol), fmt.Sprintf("MOUSE3||%d,%d", s2r, s2c))
}
