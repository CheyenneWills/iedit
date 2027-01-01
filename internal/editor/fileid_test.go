package editor_test

// SET FNAME, FTYPE, FMODE; STREAM; FILLER; BFSLINE.

import (
    "os"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func TestFileid(t *testing.T) {
    testkit.Ut(t)
    for _, c := range [][4]string{
        {"/a/b/prog.tar.gz", "/a/b/", "prog.tar", "gz"},
        {"notes", "./", "notes", ""},
        {"src/.profile", "src/", ".profile", ""},
        {"x.", "./", "x", ""},
    } {
        m, n, ty := editor.FileParts(c[0])
        testkit.Check(t, "fileParts "+c[0], m+"|"+n+"|"+ty, c[1]+"|"+c[2]+"|"+c[3])
    }
    d := t.TempDir()
    os.Mkdir(d+"/sub", 0o755)
    testkit.WriteFile(t, d+"/a.txt", "one\n")
    testkit.WriteFile(t, d+"/taken.txt", "keep\n")
    v := editor.LoadFile(d+"/a.txt", false)
    sib := screen.MakeSibling(v)
    editor.ReplaceLine(v, 1, "ONE")
    commands.SetFname(v, "b")
    testkit.Check(t, "SET FNAME: the name, the extension kept", v.Fname, d+"/b.txt")
    testkit.Check(t, "... in every view", sib.Fname, d+"/b.txt")
    testkit.Check(t, "QUERY FNAME FTYPE FMODE", testkit.Q(v, "fn")+"|"+testkit.Q(v, "ft")+"|"+testkit.Q(v, "fm"), "FNAME b|FTYPE txt|FMODE "+d+"/")
    commands.SetFtype(v, "md")
    testkit.Check(t, "SET FTYPE", v.Fname, d+"/b.md")
    commands.SetFmode(v, d+"/sub")
    testkit.Check(t, "SET FMODE", v.Fname, d+"/sub/b.md")
    _, ok := commands.SetFmode(v, d+"/nowhere")
    testkit.Check(t, "SET FMODE: no such directory", testkit.LastMsg(v, ok), "No such directory: "+d+"/nowhere")
    _, ok = commands.SetFname(v, "x/y")
    testkit.Check(t, "SET FNAME with a /", testkit.LastMsg(v, ok), "Invalid operand: x/y")
    commands.CmdSave(v, "", false)
    testkit.Check(t, "SAVE writes the new name", testkit.FileText(d+"/sub/b.md"), "ONE\n")
    testkit.Check(t, "... the file it came from left", testkit.FileText(d+"/a.txt"), "one\n")
    // a file there already: not written over unless told
    commands.SetFmode(v, d)
    commands.SetFname(v, "taken")
    commands.SetFtype(v, "txt")
    _, ok = commands.CmdSave(v, "", false)
    testkit.Check(t, "SAVE over a file there: refused", testkit.LastMsg(v, ok), "'"+d+"/taken.txt' already exists; use FFILE or SSAVE")
    commands.CmdSsave(v, "")
    testkit.Check(t, "SSAVE writes over it", testkit.FileText(d+"/taken.txt"), "ONE\n")
    // the name of another file in the ring: refused
    old := editor.Ring
    t.Cleanup(func() { editor.Ring = old })
    w := editor.LoadFile(d+"/a.txt", false)
    editor.Ring = []*editor.View{v, w}
    _, ok = commands.SetFname(v, "a")
    testkit.Check(t, "SET FNAME to a file being edited", testkit.LastMsg(v, ok), "File "+d+"/a.txt is already being edited")
    // syntax AUTO follows the extension
    commands.SetFtype(v, "py")
    testkit.Check(t, "SYNTAX AUTO by the new extension", testkit.Q(v, "syntax"), "SYNTAX AUTO PYTHON")
}

func TestStream(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"alpha beta", "gamma", "delta beta", "omega"})
    testkit.Check(t, "STREAM ON to begin with", testkit.Q(v, "stream"), "STREAM ON")
    v.Colptr = 7
    commands.CmdClocate(v, "/beta/")
    testkit.Check(t, "CLOCATE: on, to the next line it is in", fmtLC(v), "3,7")
    commands.CmdClocate(v, "-/alpha/")
    testkit.Check(t, "CLOCATE backward", fmtLC(v), "1,1")
    v.Cur, v.Colptr = 3, 8
    _, ok := commands.CmdClocate(v, "/alpha/")
    testkit.Check(t, "not found to the end", testkit.LastMsg(v, ok)+" "+fmtLC(v), "Target not found 3,8")
    v.Wrap = true
    commands.CmdClocate(v, "/alpha/")
    testkit.Check(t, "WRAP ON: round", fmtLC(v)+" "+testkit.MsgOf(v), "1,1 Wrapped ....")
    v.Wrap = false
    commands.SetStream(v, "off")
    v.Cur, v.Colptr = 1, 7
    _, ok = commands.CmdClocate(v, "/gamma/")
    testkit.Check(t, "STREAM OFF: the current line only", testkit.LastMsg(v, ok)+" "+fmtLC(v), "Target not found 1,7")
    commands.SetStream(v, "on")
    // CDELETE over lines
    v = testkit.Aview(t, []string{"keep this | gone", "all gone", "gone too | kept"})
    v.Colptr = 11
    commands.CmdCdelete(v, "/|/")
    testkit.Check(t, "CDELETE to a later line", testkit.Joined(v)+" "+testkit.MsgOf(v), "keep this | kept 2 line(s) deleted")
    v = testkit.Aview(t, []string{"aa [x", "middle", "y] bb"})
    v.Cur, v.Colptr = 3, 2
    testkit.Step(v, func() { commands.CmdCdelete(v, "-/[/") })
    testkit.Check(t, "CDELETE to an earlier line", testkit.Joined(v)+" "+fmtLC(v), "aa ] bb 1,4")
    commands.CmdUndo(v, "")
    testkit.Check(t, "UNDO puts them back", testkit.Joined(v), "aa [x|middle|y] bb")
    v = testkit.Aview(t, []string{"ab", "cd"})
    v.Colptr = 1
    commands.CmdCdelete(v, "/b/")
    testkit.Check(t, "CDELETE in the line as before", testkit.Joined(v), "b|cd")
}

func fmtLC(v *editor.View) string { return utils.Itoa(v.Cur) + "," + utils.Itoa(v.Colptr) }

func TestFiller(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a\tb"})
    v.Fd.Lines[0].Text = editor.TabExpand(v, v.Lt(1))
    commands.SetFiller(v, ".")
    testkit.Check(t, "QUERY FILLER", testkit.Q(v, "filler"), "FILLER .")
    editor.Command(v, "set tabs 1 5", false, "")
    editor.Command(v, "expand", false, "")
    testkit.Check(t, "EXPAND with the filler", testkit.Joined(v), "a...b")
    _, ok := commands.SetFiller(v, "ab")
    testkit.Check(t, "FILLER of two", testkit.LastMsg(v, ok), "Invalid operand: ab")
    editor.Command(v, "set hex on", false, "")
    editor.Command(v, "set filler x'2D'", false, "")
    testkit.Check(t, "FILLER in hex with HEX ON", v.Filler, "-")
}

func TestBfsline(t *testing.T) {
    testkit.Ut(t)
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
        testkit.WriteFile(t, p, c.data)
        v := editor.LoadFile(p, false)
        testkit.Check(t, c.name+": read", testkit.Q(v, "bfsline")+" "+strings.Join(editor.LineTexts(v, 1, v.Nl()), "|"), "BFSLINE "+c.eol+" "+c.lines)
        editor.ReplaceLine(v, 2, strings.Replace(v.Lt(2), "two", "TWO", 1))
        editor.SaveFile(v, "")
        want := strings.Replace(c.data, "two", "TWO", 1)
        testkit.Check(t, c.name+": written back so", testkit.FileText(p), want)
    }
    v := editor.LoadFile(d+"/nl", false)
    commands.SetBfsline(v, "crlf")
    editor.SaveFile(v, "")
    testkit.Check(t, "SET BFSLINE CRLF", testkit.FileText(d+"/nl"), "one\r\nTWO\r\n")
    commands.SetBfsline(v, "/x'0D'/")
    testkit.Check(t, "/x'0D'/", testkit.Q(v, "bfsline"), "BFSLINE /x'0D'/")
    commands.SetBfsline(v, "/;/")
    editor.SaveFile(v, "")
    testkit.Check(t, "/;/", testkit.FileText(d+"/nl"), "one;TWO;")
    _, ok := commands.SetBfsline(v, "/abc/")
    testkit.Check(t, "three characters", testkit.LastMsg(v, ok), "Invalid operand: /abc/")
}
