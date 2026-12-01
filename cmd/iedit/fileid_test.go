package main

// SET FNAME, FTYPE, FMODE; STREAM; FILLER; BFSLINE.

import (
    "os"
    "strings"
    "testing"
)

func TestFileid(t *testing.T) {
    ut(t)
    for _, c := range [][4]string{
        {"/a/b/prog.tar.gz", "/a/b/", "prog.tar", "gz"},
        {"notes", "./", "notes", ""},
        {"src/.profile", "src/", ".profile", ""},
        {"x.", "./", "x", ""},
    } {
        m, n, ty := fileParts(c[0])
        check(t, "fileParts "+c[0], m+"|"+n+"|"+ty, c[1]+"|"+c[2]+"|"+c[3])
    }
    d := t.TempDir()
    os.Mkdir(d+"/sub", 0o755)
    writeFile(t, d+"/a.txt", "one\n")
    writeFile(t, d+"/taken.txt", "keep\n")
    v := loadFile(d+"/a.txt", false)
    sib := makeSibling(v)
    replaceLine(v, 1, "ONE")
    setFname(v, "b")
    check(t, "SET FNAME: the name, the extension kept", v.fname, d+"/b.txt")
    check(t, "... in every view", sib.fname, d+"/b.txt")
    check(t, "QUERY FNAME FTYPE FMODE", q(v, "fn")+"|"+q(v, "ft")+"|"+q(v, "fm"), "FNAME b|FTYPE txt|FMODE "+d+"/")
    setFtype(v, "md")
    check(t, "SET FTYPE", v.fname, d+"/b.md")
    setFmode(v, d+"/sub")
    check(t, "SET FMODE", v.fname, d+"/sub/b.md")
    _, ok := setFmode(v, d+"/nowhere")
    check(t, "SET FMODE: no such directory", lastMsg(v, ok), "No such directory: "+d+"/nowhere")
    _, ok = setFname(v, "x/y")
    check(t, "SET FNAME with a /", lastMsg(v, ok), "Invalid operand: x/y")
    cmdSave(v, "", false)
    check(t, "SAVE writes the new name", fileText(d+"/sub/b.md"), "ONE\n")
    check(t, "... the file it came from left", fileText(d+"/a.txt"), "one\n")
    // a file there already: not written over unless told
    setFmode(v, d)
    setFname(v, "taken")
    setFtype(v, "txt")
    _, ok = cmdSave(v, "", false)
    check(t, "SAVE over a file there: refused", lastMsg(v, ok), "'"+d+"/taken.txt' already exists; use FFILE or SSAVE")
    cmdSsave(v, "")
    check(t, "SSAVE writes over it", fileText(d+"/taken.txt"), "ONE\n")
    // the name of another file in the ring: refused
    old := ring
    t.Cleanup(func() { ring = old })
    w := loadFile(d+"/a.txt", false)
    ring = []*View{v, w}
    _, ok = setFname(v, "a")
    check(t, "SET FNAME to a file being edited", lastMsg(v, ok), "File "+d+"/a.txt is already being edited")
    // syntax AUTO follows the extension
    setFtype(v, "py")
    check(t, "SYNTAX AUTO by the new extension", q(v, "syntax"), "SYNTAX AUTO PYTHON")
}

func TestStream(t *testing.T) {
    ut(t)
    v := aview(t, []string{"alpha beta", "gamma", "delta beta", "omega"})
    check(t, "STREAM ON to begin with", q(v, "stream"), "STREAM ON")
    v.colptr = 7
    cmdClocate(v, "/beta/")
    check(t, "CLOCATE: on, to the next line it is in", fmtLC(v), "3,7")
    cmdClocate(v, "-/alpha/")
    check(t, "CLOCATE backward", fmtLC(v), "1,1")
    v.cur, v.colptr = 3, 8
    _, ok := cmdClocate(v, "/alpha/")
    check(t, "not found to the end", lastMsg(v, ok)+" "+fmtLC(v), "Target not found 3,8")
    v.wrap = true
    cmdClocate(v, "/alpha/")
    check(t, "WRAP ON: round", fmtLC(v)+" "+msgOf(v), "1,1 Wrapped ....")
    v.wrap = false
    setStream(v, "off")
    v.cur, v.colptr = 1, 7
    _, ok = cmdClocate(v, "/gamma/")
    check(t, "STREAM OFF: the current line only", lastMsg(v, ok)+" "+fmtLC(v), "Target not found 1,7")
    setStream(v, "on")
    // CDELETE over lines
    v = aview(t, []string{"keep this | gone", "all gone", "gone too | kept"})
    v.colptr = 11
    cmdCdelete(v, "/|/")
    check(t, "CDELETE to a later line", joined(v)+" "+msgOf(v), "keep this | kept 2 line(s) deleted")
    v = aview(t, []string{"aa [x", "middle", "y] bb"})
    v.cur, v.colptr = 3, 2
    step(v, func() { cmdCdelete(v, "-/[/") })
    check(t, "CDELETE to an earlier line", joined(v)+" "+fmtLC(v), "aa ] bb 1,4")
    cmdUndo(v, "")
    check(t, "UNDO puts them back", joined(v), "aa [x|middle|y] bb")
    v = aview(t, []string{"ab", "cd"})
    v.colptr = 1
    cmdCdelete(v, "/b/")
    check(t, "CDELETE in the line as before", joined(v), "b|cd")
}

func fmtLC(v *View) string { return itoa(v.cur) + "," + itoa(v.colptr) }

func TestFiller(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a\tb"})
    v.fd.lines[0].text = tabExpand(v, v.lt(1))
    setFiller(v, ".")
    check(t, "QUERY FILLER", q(v, "filler"), "FILLER .")
    command(v, "set tabs 1 5", false, "")
    command(v, "expand", false, "")
    check(t, "EXPAND with the filler", joined(v), "a...b")
    _, ok := setFiller(v, "ab")
    check(t, "FILLER of two", lastMsg(v, ok), "Invalid operand: ab")
    command(v, "set hex on", false, "")
    command(v, "set filler x'2D'", false, "")
    check(t, "FILLER in hex with HEX ON", v.filler, "-")
}

func TestBfsline(t *testing.T) {
    ut(t)
    d := t.TempDir()
    for _, c := range []struct {
        name, data, eol, lines string
    }{
        {"crlf", "one\r\ntwo\r\n", "CRLF", "one|two"},
        {"crlf, no end", "one\r\ntwo", "CRLF", "one|two"},
        {"cr", "one\rtwo\r", "/x'0D'/", "one|two"},
        {"nl", "one\ntwo\n", "NL", "one|two"},
        {"mixed: CRs kept", "one\r\ntwo\r\nthree\n", "NL", "one\r|two\r|three"},
    } {
        p := d + "/" + strings.ReplaceAll(c.name, " ", "_")
        writeFile(t, p, c.data)
        v := loadFile(p, false)
        check(t, c.name+": read", q(v, "bfsline")+" "+strings.Join(lineTexts(v, 1, v.nl()), "|"), "BFSLINE "+c.eol+" "+c.lines)
        replaceLine(v, 2, strings.Replace(v.lt(2), "two", "TWO", 1))
        saveFile(v, "")
        want := strings.Replace(c.data, "two", "TWO", 1)
        check(t, c.name+": written back so", fileText(p), want)
    }
    v := loadFile(d+"/nl", false)
    setBfsline(v, "crlf")
    saveFile(v, "")
    check(t, "SET BFSLINE CRLF", fileText(d+"/nl"), "one\r\nTWO\r\n")
    setBfsline(v, "/x'0D'/")
    check(t, "/x'0D'/", q(v, "bfsline"), "BFSLINE /x'0D'/")
    setBfsline(v, "/;/")
    saveFile(v, "")
    check(t, "/;/", fileText(d+"/nl"), "one;TWO;")
    _, ok := setBfsline(v, "/abc/")
    check(t, "three characters", lastMsg(v, ok), "Invalid operand: /abc/")
}
