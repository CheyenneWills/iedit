package main

import (
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "testing"
)

func TestFileLineColAndCLI(t *testing.T) {
    ut(t)
    d := t.TempDir()
    t.Chdir(d)
    writeFile(t, d+"/plain.txt", "one\ntwo\nthree\nfour\n")
    writeFile(t, d+"/a:b.go", "alpha\nbeta\ngamma\n")
    writeFile(t, d+"/lit:12", "literal 12\n")
    writeFile(t, d+"/lit:12:3", "literal 12:3\n")
    writeFile(t, d+"/exist:12", "x1\nx2\nx3\nx4\n")
    os.MkdirAll(d+"/sub", 0755)

    // Exact existing paths are never split.
    for _, p := range []string{"lit:12", "lit:12:3", "sub"} {
        sp := splitFileLineCol(p)
        check(t, "literal "+p, fmt.Sprint(sp.name, " ", sp.hasPos), p+" false")
    }

    // Standard file:line and file:line:col.
    sp := splitFileLineCol("plain.txt:3:5")
    check(t, "plain:3:5", fmt.Sprint(sp.name, " ", sp.line, " ", sp.col, " ", sp.hasPos), "plain.txt 3 5 true")
    sp = splitFileLineCol("plain.txt:2")
    check(t, "plain:2", fmt.Sprint(sp.name, " ", sp.line, " ", sp.col, " ", sp.hasPos), "plain.txt 2 0 true")
    sp = splitFileLineCol("a:b.go:7:3")
    check(t, "colon in filename", fmt.Sprint(sp.name, " ", sp.line, " ", sp.col, " ", sp.hasPos), "a:b.go 7 3 true")
    // Prefer existing file base ("exist:12") over non-existent "exist".
    sp = splitFileLineCol("exist:12:4")
    check(t, "exist:12 at 4", fmt.Sprint(sp.name, " ", sp.line, " ", sp.col, " ", sp.hasPos), "exist:12 4 0 true")
    // Grep trailing colon on existing file.
    sp = splitFileLineCol("plain.txt:4:")
    check(t, "trailing colon existing", fmt.Sprint(sp.name, " ", sp.line, " ", sp.hasPos), "plain.txt 4 true")
    // Non-existent trailing colon or directory:line stays literal.
    for _, raw := range []string{"missing.txt:4:", "sub:10", ":5", "", "plain.txt:abc", "plain.txt:16rFF"} {
        sp = splitFileLineCol(raw)
        check(t, "unsplit "+raw, fmt.Sprint(sp.name, " ", sp.hasPos), raw+" false")
    }
    // Non-existent new file with :line:col still splits.
    sp = splitFileLineCol("newfile.txt:10:2")
    check(t, "new file :line:col", fmt.Sprint(sp.name, " ", sp.line, " ", sp.col, " ", sp.hasPos), "newfile.txt 10 2 true")

    // +line and +line:col CLI parsing.
    co, ok := parseCLIArgs([]string{"-nosys", "+10:5", "-noprof", "plain.txt", "a:b.go:2:4", "exist:12", "+3"})
    check(t, "parseCLIArgs ok", ok, true)
    check(t, "parseCLIArgs flags", fmt.Sprint(co.nosys, " ", co.noprof, " ", len(co.specs)), "true true 3")
    check(t, "spec 0", fmt.Sprint(co.specs[0].name, " ", co.specs[0].line, " ", co.specs[0].col), "plain.txt 10 5")
    check(t, "spec 1", fmt.Sprint(co.specs[1].name, " ", co.specs[1].line, " ", co.specs[1].col), "a:b.go 2 4")
    check(t, "spec 2", fmt.Sprint(co.specs[2].name, " ", co.specs[2].line, " ", co.specs[2].col), "exist:12 3 0")

    co, ok = parseCLIArgs([]string{"--", "+10", "plain.txt:2:1"})
    check(t, "-- stops +line", fmt.Sprint(ok, " ", co.specs[0].name, " ", co.specs[0].hasPos, " ", co.specs[1].line, " ", co.specs[1].col),
        "true +10 false 2 1")

    co, ok = parseCLIArgs([]string{"-pick", "+8:2", "sub", "*.txt"})
    check(t, "pick + pending", fmt.Sprint(ok, " ", co.pick, " ", len(co.specs), " ", co.pend.line, " ", co.pend.col),
        "true true 2 8 2")

    _, ok = parseCLIArgs([]string{"-bogus"})
    check(t, "unknown flag fails", ok, false)
    co, _ = parseCLIArgs([]string{"--bogus"})
    check(t, "... and says so, as typed", co.bad, "unknown option --bogus")
    co, _ = parseCLIArgs([]string{"-p"})
    check(t, "-p with no name", co.bad, "-p needs the profile's name")
    for _, a := range []string{"-h", "-help", "--help"} {
        co, ok = parseCLIArgs([]string{a})
        check(t, a, ok && co.help, true)
    }
    // (every option the parser takes is in iedit -help)
    for _, o := range []string{"-p ", "-noprof", "-nosys", "-readonly", "-pick", "--remote",
        "--wait", "-version", "-help", "+line", "--  "} {
        check(t, "in -help: "+o, strings.Contains(cliHelp, o), true)
    }
}

func TestIeditCommandAndDropFiles(t *testing.T) {
    ut(t)
    d := t.TempDir()
    t.Chdir(d)
    t.Setenv("HOME", d)
    writeFile(t, d+"/one.txt", "alpha\nbeta line two\n"+strings.Repeat("x", 100)+"\n")
    writeFile(t, d+"/two.txt", "first\nsecond col target\nthird\n")
    writeFile(t, d+"/space name.txt", "space line\n")
    writeFile(t, d+"/it's here.txt", "quote line\n")
    writeFile(t, d+"/café.txt", "coffee\n")
    os.MkdirAll(d+"/sub", 0755)

    v := loadFile(d+"/one.txt", false)
    ring = []*View{v}
    t.Cleanup(func() { ring, ringSwitch, ringSwitchPos, scr.drop, screens = nil, nil, nil, nil, nil })

    // gotoFilePos clamps lines and scrolls wide columns.
    v.dataLen = 40
    gotoFilePos(v, 99, 80)
    check(t, "gotoFilePos clamp+scroll", fmt.Sprint(v.cur, " ", v.colptr, " ", v.hshift > 0, " ", v.cursor != nil),
        "3 80 true true")

    // IEDIT command opens file:line:col and moves cursor when switching.
    ringSwitch, ringSwitchPos = nil, nil
    _, ok := command(v, "iedit two.txt:2:8", false, "")
    check(t, "IEDIT two.txt:2:8 ok", ok && ringSwitch != nil, true)
    check(t, "two.txt position", fmt.Sprint(ringSwitch.cur, " ", ringSwitch.colptr, " ", ringSwitch.cursor != nil),
        "2 8 true")
    // Re-running on already open file updates target line/col.
    _, ok = command(v, "iedit two.txt:3:2", false, "")
    check(t, "re-IEDIT two.txt:3:2", fmt.Sprint(ok, " ", ringSwitch.cur, " ", ringSwitch.colptr), "true 3 2")

    // Sibling view shown in another screen does not mutate the other screen's cursor before showInScreen.
    two := ringSwitch
    two.cur, two.colptr, two.cursor = 1, 1, nil
    screens = []*LScreen{{view: v, top: 1, left: 1, rows: 12, cols: 80}, {view: makeSibling(two), top: 13, left: 1, rows: 12, cols: 80}}
    curScr = 1
    ringSwitch, ringSwitchPos = nil, nil
    _, ok = command(v, "iedit two.txt:2:6", false, "")
    check(t, "multi-screen defers via ringSwitchPos", fmt.Sprint(ok, " ", two.cur, " ", ringSwitchPos), "true 1 [2 6]")
    showInScreen(curScr, ringSwitch)
    gotoFilePos(screens[curScr-1].view, ringSwitchPos[0], ringSwitchPos[1])
    check(t, "sibling updated in target screen", fmt.Sprint(screens[0].view.cur, " ", screens[0].view.colptr, " ", screens[1].view.cur),
        "2 6 1")
    screens = nil

    // MEMORY names are not split on :line.
    _, ok = command(v, "iedit m:12 (memory", false, "")
    check(t, "MEMORY name kept literal", fmt.Sprint(ok, " ", filepath.Base(ringSwitch.fname)), "true m:12")

    // dropFiles URI, single-quoted, backslash-escaped, newline-separated, ~/, and :line:col.
    specs, ok := dropFiles("file://" + d + "/space%20name.txt\r\n")
    check(t, "file:// URI", fmt.Sprint(ok, " ", len(specs), " ", specs[0].name), "true 1 "+d+"/space name.txt")

    specs, ok = dropFiles("'" + d + "/space name.txt' '" + d + "/it'\\''s here.txt' ")
    check(t, "VTE single-quoted pair", fmt.Sprint(ok, " ", len(specs), " ", specs[1].name), "true 2 "+d+"/it's here.txt")

    esc := strings.ReplaceAll(d+"/space name.txt", " ", "\\ ")
    specs, ok = dropFiles(esc + " " + d + "/café.txt")
    check(t, "backslash-escaped + UTF-8", fmt.Sprint(ok, " ", len(specs), " ", specs[0].name, " ", specs[1].name),
        "true 2 "+d+"/space name.txt "+d+"/café.txt")

    specs, ok = dropFiles(d + "/space name.txt\n" + d + "/two.txt\n")
    check(t, "newline unquoted with spaces", fmt.Sprint(ok, " ", len(specs)), "true 2")

    specs, ok = dropFiles("~/one.txt\n")
    check(t, "tilde path", fmt.Sprint(ok, " ", specs[0].name), "true "+d+"/one.txt")

    specs, ok = dropFiles(d + "/two.txt:2:4")
    check(t, "dropped path:line:col", fmt.Sprint(ok, " ", specs[0].name, " ", specs[0].line, " ", specs[0].col),
        "true "+d+"/two.txt 2 4")

    for _, bad := range []string{"", "   ", "/", "//", "///", "one.txt", d + "/missing.txt", "one " + d + "/one.txt"} {
        _, ok = dropFiles(bad)
        check(t, "reject non-drop "+bad, ok, false)
    }

    // openDroppedFiles opens multiple files and switches to the first.
    ring = []*View{v}
    ringSwitch, ringSwitchPos = nil, nil
    _, ok = openDroppedFiles(v, []fileSpec{{name: d + "/café.txt"}, {name: d + "/space name.txt"}})
    check(t, "openDroppedFiles multi", fmt.Sprint(ok, " ", len(ring), " ", filepath.Base(ringSwitch.fname)),
        "true 3 café.txt")

    // Narrow scrDropDraw does not panic at tiny screen sizes.
    oldRows, oldCols, oldPrev := scr.rows, scr.cols, scr.prev
    defer func() { scr.rows, scr.cols, scr.prev = oldRows, oldCols, oldPrev }()
    for _, sz := range [][2]int{{1, 1}, {4, 10}, {24, 80}} {
        scr.rows, scr.cols = sz[0], sz[1]
        scrDropDraw([]fileSpec{{name: d + "/café.txt", line: 2, col: 3, hasPos: true}, {name: d + "/two.txt"}})
    }
}
