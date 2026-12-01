package main

// SET TITLE: the file in the terminal's title bar.

import (
    "os"
    "testing"
)

func TestTitle(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/a.txt", "x\n")
    wd, _ := os.Getwd()
    t.Chdir(d)
    v := loadFile("a.txt", false)
    check(t, "the initial format", titleText(v), "iedit - a.txt")
    for _, c := range [][2]string{
        {"%n", "a.txt"},
        {"%p", d + "/a.txt"},
        {"[%a]", "[]"},
        {"100%% %n", "100% a.txt"},
        {"%x %", "%x %"},
        {"a\tb\x07c", "abc"},
    } {
        termTitle.format = c[0]
        check(t, "format "+c[0], titleText(v), c[1])
    }
    termTitle.format = "%n%a"
    v.fd.alt = 1
    check(t, "%a: changes not saved", titleText(v), "a.txt*")
    t.Chdir(wd)
    m := loadFile("*list*", true)
    termTitle.format = "%p"
    check(t, "%p of a file only in memory: its name", titleText(m), "*list*")

    setTitle(v, "on iedit: %n")
    check(t, "SET TITLE ON format", q(v, "title"), "TITLE ON iedit: %n")
    setTitle(v, "off")
    check(t, "SET TITLE OFF keeps the format", q(v, "title"), "TITLE OFF iedit: %n")
    _, ok := setTitle(v, "off %n")
    check(t, "OFF with a format", lastMsg(v, ok), "Invalid operand: %n")
    _, ok = setTitle(v, "maybe")
    check(t, "SET TITLE bad", lastMsg(v, ok), "Invalid operand: maybe")
    v.msgs = nil
    cmdExtract(v, "/title/")
    check(t, "EXTRACT /TITLE/", msgOf(v), "title.0=2 title.1=OFF title.2=iedit: %n")
    check(t, "TITLE without SET", cmdOK(v, "tit on", func() string { return q(v, "title") }), "TITLE ON iedit: %n")
}
