package screen_test

// SET TITLE: the file in the terminal's title bar.

import (
    "os"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
)

func TestTitle(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/a.txt", "x\n")
    wd, _ := os.Getwd()
    t.Chdir(d)
    v := editor.LoadFile("a.txt", false)
    testkit.Check(t, "the initial format", screen.TitleText(v), "iedit - a.txt")
    for _, c := range [][2]string{
        {"%n", "a.txt"},
        {"%p", d + "/a.txt"},
        {"[%a]", "[]"},
        {"100%% %n", "100% a.txt"},
        {"%x %", "%x %"},
        {"a\tb\x07c", "abc"},
    } {
        screen.TermTitle.Format = c[0]
        testkit.Check(t, "format "+c[0], screen.TitleText(v), c[1])
    }
    screen.TermTitle.Format = "%n%a"
    v.Fd.Alt = 1
    testkit.Check(t, "%a: changes not saved", screen.TitleText(v), "a.txt*")
    t.Chdir(wd)
    m := editor.LoadFile("*list*", true)
    screen.TermTitle.Format = "%p"
    testkit.Check(t, "%p of a file only in memory: its name", screen.TitleText(m), "*list*")

    commands.SetTitle(v, "on iedit: %n")
    testkit.Check(t, "SET TITLE ON format", testkit.Q(v, "title"), "TITLE ON iedit: %n")
    commands.SetTitle(v, "off")
    testkit.Check(t, "SET TITLE OFF keeps the format", testkit.Q(v, "title"), "TITLE OFF iedit: %n")
    _, ok := commands.SetTitle(v, "off %n")
    testkit.Check(t, "OFF with a format", testkit.LastMsg(v, ok), "Invalid operand: %n")
    _, ok = commands.SetTitle(v, "maybe")
    testkit.Check(t, "SET TITLE bad", testkit.LastMsg(v, ok), "Invalid operand: maybe")
    v.Msgs = nil
    commands.CmdExtract(v, "/title/")
    testkit.Check(t, "EXTRACT /TITLE/", testkit.MsgOf(v), "title.0=2 title.1=OFF title.2=iedit: %n")
    testkit.Check(t, "TITLE without SET", testkit.CmdOK(v, "tit on", func() string { return testkit.Q(v, "title") }), "TITLE ON iedit: %n")
}
