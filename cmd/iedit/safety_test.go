package main

// Regression tests for data loss, hangs and crashes found by review
// (REVIEW.md, 2026-11-26).

import (
    "bufio"
    "fmt"
    "io"
    "os"
    "path/filepath"
    "strings"
    "testing"
    "unicode/utf8"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/fuzzy"
    "iedit/internal/lsp"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func TestScreenLayoutsQuitHandoffAndSyntaxFixes(t *testing.T) {
    testkit.Ut(t)
    savedOut := screen.Out
    screen.Out = bufio.NewWriter(io.Discard)
    t.Cleanup(func() {
        screen.Out = savedOut
        editor.Screens = nil
        screen.CurScr = 0
        screen.Kind = "H"
        screen.Sizes = nil
        editor.Scr.Geo = nil
        editor.Scr.Fields, editor.Scr.FieldAt, editor.Scr.Sig, editor.Scr.Prev = nil, nil, nil, nil
        editor.Scr.Autoindent = nil
        editor.Ring = nil
    })

    // R2-6 (now): QUIT on a file shown in two screens closes both views;
    // both screens show the next file, the ring's view in this one
    v1 := testkit.Aview(t, []string{"one", "two"})
    v1.Cur = 1
    v2 := screen.MakeSibling(v1)
    v2.Cur = 2
    v2.Autosave = 3
    vb := testkit.Aview(t, []string{"other"})
    editor.Ring = []*editor.View{v1, vb}
    editor.Screens = []*editor.LScreen{{View: v1}, {View: v2}}
    screen.CurScr = 1
    screen.ScreensGeometry()
    testkit.Check(t, "quitInScreen succeeds", quitInScreen(1, v1), true)
    testkit.Check(t, "both screens show the next file", len(editor.Screens) == 2 && editor.Screens[0].View == vb && editor.Screens[1].View != vb && editor.Screens[1].View.Fd == vb.Fd, true)
    testkit.Check(t, "the file is gone from the ring", len(editor.Ring) == 1 && editor.Ring[0] == vb, true)

    // R2-27: screensGeometry clamps size to >= 1 when terminal smaller than screen count
    screen.Kind = "H"
    screen.Sizes = nil
    editor.Scr.Rows, editor.Scr.Cols = 1, 40
    editor.Screens = []*editor.LScreen{{View: v2}, {View: vb}}
    screen.ScreensGeometry()
    testkit.Check(t, "screensGeometry H keeps rows >= 1 on 1-row terminal",
        editor.Screens[0].Rows >= 1 && editor.Screens[1].Rows >= 1, true)
    screen.Kind = "V"
    editor.Scr.Rows, editor.Scr.Cols = 10, 2
    screen.ScreensGeometry()
    testkit.Check(t, "screensGeometry V keeps cols >= 1 on narrow terminal",
        editor.Screens[0].Cols >= 1 && editor.Screens[1].Cols >= 1, true)

    // R2-26: scrPickerDraw does not panic at scr.cols <= 5
    editor.Scr.Rows, editor.Scr.Cols = 10, 5
    screen.PickerDraw("Pick", "abcdef", nil, 1, 1, nil, "open")
    editor.Scr.Rows, editor.Scr.Cols = 10, 2
    screen.PickerDraw("Pick", "abcdef", nil, 1, 1, nil, "open")

    // R2-28: scrUse restores per-screen AUTOINDENT
    editor.Scr.Geo = []*editor.ScrGeo{
        {Top: 1, Left: 1, Rows: 10, Cols: 40, Autoindent: &editor.AutoIndent{Openers: utils.Cs("{"), Step: 4}},
        {Top: 11, Left: 1, Rows: 10, Cols: 40, Autoindent: nil},
    }
    editor.Scr.Fields = nil
    screen.Use(1)
    testkit.Check(t, "scrUse restores screen 1 autoindent", editor.Scr.Autoindent != nil && editor.Scr.Autoindent.Step == 4, true)
    screen.Use(2)
    testkit.Check(t, "scrUse restores screen 2 autoindent nil", editor.Scr.Autoindent == nil, true)

    // R2-29: synLoad accepts bare directive-word rules and synLine resets endTried across branches
    syn := testkit.SynTestLoad(t, `syntax TESTDIR
let state = "state"
let fold = "fold"
state INIT
   "x" => none -> branch P A B C
   state => KEYWORD
   fold => STRING
state A
   "abc" => STRING
   rpos(0) => none -> fail P
state B
   "abc" => COMMENT
   rpos(0) => none -> fail P
state C
   "abc" => NUMBER
`)
    runs, _ := testkit.SynTestRuns(syn, "xabc", "INIT")
    testkit.Check(t, "multiple EOL fail branches backtrack cleanly to C", runs, "abc=NUMBER")
    runs, _ = testkit.SynTestRuns(syn, "statefold", "INIT")
    testkit.Check(t, "bare directive names work as production rules", runs, "state=KEYWORD fold=STRING")
}

func TestFreshReviewFixes(t *testing.T) {
    testkit.Ut(t)
    testkit.InternalClip(t)
    savedLspOn := lsp.Lsp.On
    savedBuf := commands.PutBuffer
    t.Cleanup(func() {
        lsp.Lsp.On = savedLspOn
        commands.PutBuffer = savedBuf
        editor.Synonyms = nil
        commands.ResetBlock()
        commands.LastPasted = nil
        editor.Ring, editor.Screens, lsp.Lsp.View, lsp.Lsp.Servers = nil, nil, nil, nil
        editor.Scr.Cols, editor.Scr.Rows = 80, 24
        editor.Scr.Codec, editor.Scr.Bg, editor.Scr.Nondisp = nil, "", ""
        editor.Scr.Fields, editor.Scr.FieldAt, editor.Scr.Sig, editor.Scr.Prev = nil, nil, nil, nil
        editor.Scr.Keycmd, editor.Scr.Aidkeys, editor.Scr.CompleteHook = nil, nil, nil
        screen.CurScr = 0
        screen.Kbd.Typeahead = nil
        editor.TgtCodec, editor.TgtHex = nil, nil
    })

    // 1. Dead-on-startup LSP server detaches cleanly and STOP/RESTART work while starting
    lsp.Lsp.Servers = nil
    v := testkit.Aview(t, []string{"one"})
    v.Fname = t.TempDir() + "/main.go"
    editor.Ring = []*editor.View{v}
    editor.Screens = []*editor.LScreen{{View: v}}
    screen.CurScr = 1
    pr, pw := io.Pipe()
    t.Cleanup(func() { pr.Close(); pw.Close() })
    deadStart := &lsp.Server{
        Conf:  &lsp.Conf{Name: "badlsp"},
        Root:  ".",
        State: "starting",
        Out:   macro.NewPipeWriter(pw),
        Msgs:  make(chan []byte),
        Docs:  map[string]*editor.FData{},
    }
    lsp.Lsp.Servers = append(lsp.Lsp.Servers, deadStart)
    lsp.SetServer(v.Fd, deadStart)
    v.Fd.LspTried = true
    lsp.Died(deadStart)
    testkit.Check(t, "lspDied clears un-opened starting view fd.lsp", lsp.Of(v.Fd) == nil, true)
    // A second starting server allows STOP even while starting (and SET LSP OFF stops multiple)
    pr2, pw2 := io.Pipe()
    pr3, pw3 := io.Pipe()
    t.Cleanup(func() { pr2.Close(); pw2.Close(); pr3.Close(); pw3.Close() })
    s2 := &lsp.Server{Conf: &lsp.Conf{Name: "s2"}, Root: ".", State: "starting", Out: macro.NewPipeWriter(pw2), Msgs: make(chan []byte), Docs: map[string]*editor.FData{}}
    s3 := &lsp.Server{Conf: &lsp.Conf{Name: "s3"}, Root: ".", State: "starting", Out: macro.NewPipeWriter(pw3), Msgs: make(chan []byte), Docs: map[string]*editor.FData{}}
    close(s2.Msgs)
    close(s3.Msgs)
    lsp.Lsp.Servers = []*lsp.Server{s2, s3}
    lsp.SetServer(v.Fd, s2)
    _, ok := lsp.CmdLsp(v, "stop")
    testkit.Check(t, "LSP STOP succeeds while starting", ok && lsp.Of(v.Fd) == nil, true)
    lsp.Lsp.Servers = []*lsp.Server{s3, &lsp.Server{Conf: &lsp.Conf{Name: "s4"}, Root: ".", State: "starting", Out: macro.NewPipeWriter(pw2), Msgs: func() chan []byte { ch := make(chan []byte); close(ch); return ch }(), Docs: map[string]*editor.FData{}}}
    lsp.SetLsp(v, "off")
    testkit.Check(t, "SET LSP OFF stops all servers", len(lsp.Lsp.Servers), 0)
    v.Fd.Lsp = nil
    v.Fd.LspTried = false

    // 2. Command line populates v.lastlorc without duplicating subcommands in history
    v = testkit.Aview(t, []string{"alpha", "beta", "gamma"})
    v.Cur = 1
    editor.RunCmdline(v, "top#/beta/#c/beta/BETA/")
    testkit.Check(t, "cmdline sets lastlorc to last locate/change", v.Lastlorc, "c/beta/BETA/")
    testkit.Check(t, "QUERY LASTLORC returns UTF-8 cmdline search", testkit.Q(v, "lastlorc"), "LASTLORC c/beta/BETA/")
    testkit.Check(t, "history keeps single combined cmdline entry", fmt.Sprint(len(v.Fd.History), " ", v.Fd.History[0]), "1 top#/beta/#c/beta/BETA/")
    v.Sch = nil
    v.Cur = 1
    v.Ln(2).Text = "beta"
    commands.CmdSchange(v, "6", "")
    testkit.Check(t, "bare SCHANGE picks up cmdline lastlorc", v.Sch != nil && v.Sch.S1 == "beta" && v.Sch.S2 == "BETA", true)

    // 3. PUT /string/ treats delimited string target as target, not file, and empty scope fails cleanly
    d := t.TempDir()
    v = testkit.Aview(t, []string{"first", "second", "stop"})
    v.Cur = 1
    commands.PutBuffer = nil
    _, ok = editor.Command(v, "put /stop/", false, "")
    testkit.Check(t, "PUT /stop/ uses target into putBuffer", ok && len(commands.PutBuffer) == 2 && commands.PutBuffer[1] == "second", true)
    v.Cur = 1
    _, ok = editor.Command(v, "put "+d+"/abs.txt", false, "")
    testkit.Check(t, "PUT absolute filepath writes file", ok && testkit.FileText(d+"/abs.txt") == "first\n", true)
    testkit.Bc(v, "display 1 1")
    v.Ln(1).Sel, v.Ln(2).Sel = 0, 0
    v.Fd.Alt = 0
    commands.PutBuffer = []string{"keep"}
    _, ok = editor.Command(v, "putd 2 "+d+"/empty.txt", false, "")
    _, errEmpty := os.Stat(d + "/empty.txt")
    testkit.Check(t, "PUTD empty scope fails without opening file or bumping alt", !ok && errEmpty != nil && v.Fd.Alt == 0, true)
    _, ok = editor.Command(v, "put 2", false, "")
    testkit.Check(t, "PUT empty scope fails without wiping putBuffer", !ok && len(commands.PutBuffer) == 1 && commands.PutBuffer[0] == "keep", true)

    // 4. CLOCATE -* at ZONE 1 followed by CINSERT/CREPLACE/COVERLAY: the
    // line is kept, and they fail "No line(s) changed" (XEDIT's
    // behavior, checked on a real one)
    for _, c := range []string{"cinsert XX", "creplace YY", "coverlay A C"} {
        v = testkit.Aview(t, []string{"hello"})
        v.Cur = 1
        testkit.Bc(v, "clocate -*")
        _, ok := editor.Command(v, c, false, "")
        testkit.Check(t, c+" at colptr 0", fmt.Sprint(ok, " ", testkit.MsgOf(v), " ", testkit.Joined(v), " ", v.Fd.Alt), "false No line(s) changed hello 0")
    }

    // 5. TEXTWRAP ON + TRUNC never emits 0-width continuation Field or moves cursor past f.col
    v = testkit.Aview(t, []string{strings.Repeat("a", 40)})
    v.Textwrap = true
    v.Trunc = 40
    testkit.Check(t, "lineRows caps at TRUNC when line length reaches dlen", screen.LineRows(v, 1, 40, 1), 1)
    v.VerifyL, v.VerifyR, v.Trunc = 1, 50, 20
    testkit.Check(t, "lineRows caps verifyR at TRUNC", screen.LineRows(v, 1, 40, 1), 1)
    fs, _, _ := screen.Layout(v, 1, 1, 10, 46, "draw")
    for _, f := range fs {
        if (f.Id.Kind == "DATA" || f.Id.Kind == "INPUT") && !f.Prot && f.Len == 0 {
            t.Errorf("zero-width editable field emitted: %+v", f)
        }
    }
    zf := &editor.Field{Id: editor.FidLC("DATA", 1, 1), Row: 3, Col: 7, Len: 0}
    editor.Scr.Fields = []*editor.Field{zf}
    editor.Scr.Crow, editor.Scr.Ccol = 3, 7
    screen.FieldEnd()
    testkit.Check(t, "scrFieldEnd clamps zero-len field cursor to f.col", editor.Scr.Ccol, 7)

    // 6. Overlay & picker bounds, UTF-8 rule/highlighting/completion/files
    editor.Scr.Rows, editor.Scr.Cols = 2, 4
    screen.OverlayDraw([]string{"hello"}, nil, 1, 0, "Title", "Foot")
    rule := screen.OverlayRule(" café ", 10)
    testkit.Check(t, "scrOverlayRule counts UTF-8 runes for padding", utf8.RuneCountInString(rule), 10)
    editor.Scr.Rows, editor.Scr.Cols = 5, 6
    screen.PickerDraw("Pick", "abcdef", nil, 1, 1, nil, "go")
    it := screen.PickerItem(screen.PickItem{Label: "  12", Text: "crème", Pos: []int{3}}, 12, nil, "", "\x1b[0m", "\x1b[1m")
    testkit.Check(t, "scrPickerItem highlights UTF-8 rune without splitting bytes", strings.Contains(it, "\x1b[1mè\x1b[0m"), true)
    _, posU, okU := fuzzy.MatchUTF8("è", "aé è", true)
    testkit.Check(t, "fuzzyMatchUTF8 skips leading UTF-8 bytes of other runes", fmt.Sprint(okU, " ", posU), "true [4]")
    cFull := editor.NewCodec("UTF8")
    for i := 0; i < 126; i++ {
        editor.Utf8Internal(cFull, string(rune(0x0100+i)))
    }
    vfz := testkit.Aview(t, []string{"x"})
    vfz.Codec = cFull
    fuzzy.Fz.View = vfz
    fuzzy.Fz.Root = "/"
    fuzzy.Fz.Files = []string{"crème/x.go"}
    fuzzy.Fz.Last = nil
    fitems := fuzzy.FileItems("èx")
    fuzzy.Fz.Root = ""
    testkit.Check(t, "fuzzyFileItems keeps UTF-8 and rune positions without touching v.codec",
        len(fitems) == 1 && fitems[0].Text == "crème/x.go" && fmt.Sprint(fitems[0].Pos) == "[3 7]" && cFull.Nextb == 254, true)
    lsp.Lsp.Items = utils.JArr{lsp.Tbl("label", "crème", "detail", "fn()"), lsp.Tbl("title", "Fix crème")}
    cits := lsp.CompleteItems("èm")
    fits := lsp.FixItems("crè")
    testkit.Check(t, "lspCompleteItems & lspFixItems highlight UTF-8 runes without touching v.codec",
        len(cits) == 1 && fmt.Sprint(cits[0].Pos) == "[3 4]" && len(fits) == 1 && fmt.Sprint(fits[0].Pos) == "[5 6 7]" && cFull.Nextb == 254, true)

    // 7. STAT git branch and BLAME render UTF-8 via uiText without consuming v.codec slots
    gd, grun := testkit.GitSandbox(t)
    testkit.WriteFile(t, gd+"/café.txt", "line1\n")
    grun("add", "café.txt")
    grun("commit", "-q", "-m", "init")
    grun("checkout", "-q", "-b", "bré")
    vg := editor.LoadFile(gd+"/café.txt", false)
    vg.Codec = cFull
    vg.Git = "HEAD"
    vg.Gitblame = true
    vg.Cur = 1
    gfs, _, _ := screen.Layout(vg, 1, 1, 12, 80, "draw")
    var statF, blameF *editor.Field
    for _, f := range gfs {
        if f.Id.Kind == "STAT" {
            statF = f
        }
        if f.Id.Kind == "BLAME" {
            blameF = f
        }
    }
    testkit.Check(t, "STAT displays UTF-8 branch with dedicated UI codec",
        statF != nil && statF.Cs != nil && statF.Cs != cFull && strings.HasPrefix(editor.EncodeLine(statF.Cs, statF.Text), "bré  "), true)
    testkit.Check(t, "BLAME displays with dedicated UI codec without consuming v.codec",
        blameF != nil && blameF.Cs != nil && blameF.Cs != cFull && cFull.Nextb == 254, true)

    // 8. Multi-line SPILL & tab boundary truncation in CHANGE, EXPAND, INPUT, truncFit
    v = testkit.Aview(t, []string{"x", "tail"})
    testkit.Bc(v, "set trunc 4")
    testkit.Bc(v, "set spill on")
    v.Cur = 1
    testkit.Bc(v, "c/x/abcdefghij/")
    testkit.Check(t, "CHANGE spills across >2 lines and shifts stayline", testkit.Joined(v), "abcd|efgh|ij|tail")
    v = testkit.Aview(t, []string{"\t\xff\xff\xffx"})
    v.Fd.Tabsin = 4
    v.Trunc = 3
    testkit.Check(t, "truncFit untabs across TRUNC instead of leaving broken tab", v.Trunc == 3 && !strings.Contains(editor.TruncFit(v, v.Lt(1))[0], "\t"), true)
    v = testkit.Aview(t, []string{"a\tbcdefghij"})
    testkit.Bc(v, "set tabs 1 4")
    testkit.Bc(v, "set trunc 4")
    testkit.Bc(v, "set spill on")
    testkit.Bc(v, "expand")
    testkit.Check(t, "EXPAND spills across >2 lines", testkit.Joined(v), "a  b|cdef|ghij")
    v = testkit.Aview(t, []string{"\t"})
    v.Fd.Tabsin = 8
    testkit.Bc(v, "set trunc 4")
    testkit.Bc(v, "set spill off")
    v.Msgs = nil
    testkit.Bc(v, "input \tx")
    testkit.Check(t, "INPUT detects TRUNC after tabExpand", testkit.MsgOf(v), "Truncated")

    // 9. SHIFT moves the whole line from the left zone, the right zone
    // notwithstanding (XEDIT's behavior), and no-op shifts do
    // not bump alt
    v = testkit.Aview(t, []string{"1234567"})
    testkit.Bc(v, "set zone 2 5")
    v.Fd.Alt = 0
    testkit.Check(t, "SHIFT RIGHT with ZONE: the whole line from the left zone", testkit.Bc(v, "shift right 2 1"), "1  234567")
    v = testkit.Aview(t, []string{"1234567"})
    testkit.Bc(v, "set zone 2 5")
    testkit.Check(t, "SHIFT LEFT with ZONE: the whole line from the left zone", testkit.Bc(v, "shift left 2 1"), "14567")
    v = testkit.Aview(t, []string{"ab"})
    testkit.Bc(v, "set zone 5 *")
    v.Fd.Alt = 0
    testkit.Bc(v, "shift right 2 1")
    testkit.Check(t, "no-op SHIFT does not bump alt", v.Fd.Alt, 0)
    testkit.Pfx(v, testkit.Pin{L: 1, Text: ">2", Shadow: false})
    testkit.Check(t, "no-op prefix > does not bump alt", v.Fd.Alt, 0)
    testkit.MarkEnds(v, "LINE", 1, 0, 1, 0)
    testkit.Bc(v, "shift right 2 block")
    testkit.Check(t, "no-op SHIFT BLOCK does not bump alt", v.Fd.Alt, 0)

    // 10. STREAM blockLines untabs ends; OVERLAYBOX & pasteBox expand tabs and honor TRUNC
    commands.ResetBlock()
    v = testkit.Aview(t, []string{"\tabc", "\txyz"})
    v.Fd.Tabsin = 8
    v.Ln(1).Text = editor.TabNormalize(v, "\tabc")
    v.Ln(2).Text = editor.TabNormalize(v, "\txyz")
    testkit.MarkEnds(v, "STREAM", 1, 3, 2, 5)
    blines, okB := commands.BlockLines()
    testkit.Check(t, "STREAM blockLines untabs ends", okB && blines[0] == "      abc" && blines[1] == "     ", true)
    v = testkit.Aview(t, []string{"\ta", "1234567890"})
    v.Fd.Tabsin = 4
    v.Ln(1).Text = editor.TabNormalize(v, "\ta")
    testkit.MarkEnds(v, "LINE", 1, 0, 1, 0)
    v.Cur, v.Colptr, v.Aidpos = 2, 1, nil
    testkit.Bc(v, "overlaybox")
    testkit.Check(t, "OVERLAYBOX LINE with tab computes expanded width", editor.EncodeLine(v.Codec, editor.TabCompress(v.Lt(2))), "\ta67890")
    v = testkit.Aview(t, []string{"x", "y"})
    testkit.Bc(v, "set trunc 4")
    testkit.Bc(v, "set spill on")
    v.Aidpos = []int{1, 1}
    commands.PasteBox(v, []string{"123456", ""}, true)
    testkit.Check(t, "pasteBox respects TRUNC/SPILL and valid Pasted col", testkit.Joined(v) == "1234|56x|y" && commands.LastPasted.C2 >= commands.LastPasted.C1, true)

    // 11. deleteLines clears SET RANGE when all lines deleted; hexOperand rejects X'FF' in LATIN1+TABSIN; SPAN skips hidden & handles regexes
    v = testkit.Aview(t, []string{"1", "2", "3", "4", "5"})
    testkit.Bc(v, "set range :2 :4")
    v.Cur = 2
    testkit.Bc(v, "delete 3")
    testkit.Check(t, "deleteLines clears exhausted SET RANGE", fmt.Sprint(v.RangeLo, v.RangeHi), "0 0")
    vl := testkit.Aview(t, []string{"a"})
    vl.Codec = editor.NewCodec("LATIN1")
    vl.Fd.Tabsin = 8
    testkit.Bc(vl, "set hex on")
    _, okFF := editor.Command(vl, "c/a/x'FF'/", false, "")
    testkit.Check(t, "hexOperand rejects X'FF' under LATIN1 with TABSIN ON", okFF, false)
    vs := testkit.Aview(t, []string{"foo", "hidden", "bar"})
    vs.Ln(2).Sel = 1
    testkit.Bc(vs, "set display 0 0")
    testkit.Bc(vs, "set scope display")
    testkit.Bc(vs, "set span on blank 2")
    testkit.Check(t, "SPAN skips excluded lines", testkit.Findt(vs, "/foo bar/", 0), "1 0")
    testkit.Check(t, "SPAN + regex matches single-line ^foo$", testkit.Findt(vs, "`^foo$`", 0), "1 0")

    // 12. POWERINP honors v.facols when TRUNC * (0)
    vp := testkit.Aview(t, []string{"x"})
    vp.Facols = 110
    vp.Trunc = 0
    longLine := strings.Repeat("word ", 21) // 105 chars (>80, <110)
    commands.ApplyChanges(vp, []*editor.Field{{Id: editor.FidL("POWER", 1), Text: longLine}})
    testkit.Check(t, "POWERINP uses facols 110 instead of hardcoded 80 when TRUNC *", vp.Nl() == 2 && len(vp.Lt(2)) > 80, true)

    // 13. Multi-screen QUIT on sibling view when original ring view was replaced by showInScreen
    va1 := testkit.Aview(t, []string{"file A"})
    vb1 := testkit.Aview(t, []string{"file B"})
    va2 := screen.MakeSibling(va1)
    editor.Ring = []*editor.View{va1, vb1}
    editor.Screens = []*editor.LScreen{{View: va1}, {View: va2}}
    screen.CurScr = 1
    screen.ScreensGeometry()
    screen.ShowInScreen(1, vb1)
    testkit.Check(t, "showInScreen hands ring slot to sibling", screen.InRing(va2) && !screen.InRing(va1), true)
    testkit.Check(t, "quitInScreen removes file A and leaves only file B", quitInScreen(2, va2) && len(editor.Ring) == 1 && editor.Ring[0] == vb1, true)
    testkit.Check(t, "the screens stay, both showing file B", len(editor.Screens) == 2 && editor.Screens[0].View == vb1 && editor.Screens[1].View != vb1 && editor.Screens[1].View.Fd == vb1.Fd, true)

    // 14. Low fixes: TABSIN tooFar, SYNONYM min & UTF-8 global, HEXTYPE STAY, bare TAG scope/range, PASTE control filter, fsSync symlink, LSP RANGE/SCOPE & showSpan
    vt := testkit.Aview(t, []string{"a"})
    _, okTab := commands.SetTabsin(vt, "on 99999999")
    testkit.Check(t, "setTabsin rejects tooFar", okTab, false)
    vlat := testkit.Aview(t, []string{"caf\xe9"})
    vlat.Codec = editor.NewCodec("LATIN1")
    vutf := testkit.Aview(t, []string{"x"})
    vutf.Ln(1).Text = editor.FromUTF8Or(vutf, "café")
    _, ok = editor.Command(vlat, "set synonym caf\xe9 99 c/\xe9/e/", false, "")
    testkit.Check(t, "SET SYNONYM: a minimum longer than the name is refused (as XEDIT)",
        fmt.Sprint(ok, " ", testkit.MsgOf(vlat), " ", editor.SynonymLookup("CAFÉ") == nil), "false Synonym abbreviation too large true")
    editor.Command(vlat, "set synonym caf\xe9 4 c/\xe9/e/", false, "")
    s := editor.SynonymLookup("CAFÉ")
    testkit.Check(t, "setSynonym counts characters, stores UTF-8", s != nil && s.Min == utf8.RuneCountInString("CAFÉ") && s.Def == "c/é/e/", true)
    editor.Command(vutf, editor.FromUTF8Or(vutf, "café"), false, "")
    testkit.Check(t, "UTF-8 synonym invoked across LATIN1->UTF8 views", editor.ToUTF8(vutf, vutf.Lt(1)), "cafe")
    vht := testkit.Aview(t, []string{"ab", "cd"})
    vht.Cur, vht.Stay = 1, true
    testkit.Bc(vht, "hextype 2")
    testkit.Check(t, "HEXTYPE: the last line shown is current, STAY ON or not", vht.Cur, 2)
    vtg := testkit.Aview(t, []string{"a", "b", "c", "d"})
    for l := 1; l <= 4; l++ {
        vtg.Ln(l).Tag = true
    }
    testkit.Bc(vtg, "set range :2 :3")
    vtg.Ln(2).Sel = 1
    testkit.Bc(vtg, "set display 0 0")
    testkit.Bc(vtg, "set scope display")
    testkit.Bc(vtg, "tag")
    testkit.Check(t, "bare TAG only untags in RANGE and SCOPE", fmt.Sprint(vtg.Ln(1).Tag, vtg.Ln(2).Tag, vtg.Ln(3).Tag, vtg.Ln(4).Tag), "true true false true")

    // LSP NEXT/PREV honors RANGE/SCOPE and showSpan
    vlsp := testkit.Aview(t, []string{strings.Repeat("x", 90), strings.Repeat("y", 90), strings.Repeat("z", 90)})
    vlsp.DataLen = 40
    testkit.Bc(vlsp, "set range :1 :2")
    vlsp.Ln(2).Sel = 1
    testkit.Bc(vlsp, "set display 0 0")
    testkit.Bc(vlsp, "set scope display")
    vlsp.Fd.Diags = []*editor.LDiag{{Line: 2, Col: 70, Eline: 2, Ecol: 71, Sev: 1}, {Line: 3, Col: 70, Eline: 3, Ecol: 71, Sev: 1}}
    vlsp.Cur = 1
    _, okDiag := lsp.GotoDiag(vlsp, 1)
    testkit.Check(t, "lspGotoDiag skips out-of-scope and out-of-range diagnostics", okDiag, false)
    lsp.Moveto(vlsp, 1, 70)
    testkit.Check(t, "lspMoveto calls showSpan", vlsp.Hshift > 0, true)

    // fsSync watches symlink target directory cleanly
    editor.Watcher.On = true
    t.Cleanup(func() { editor.Watcher.On = false; editor.FsWatchDirs(map[string]map[string]bool{}) })
    sd := t.TempDir()
    realDir := sd + "/real"
    linkDir := sd + "/links"
    os.MkdirAll(realDir, 0o755)
    os.MkdirAll(linkDir, 0o755)
    testkit.WriteFile(t, realDir+"/tgt.txt", "hi\n")
    if os.Symlink(realDir+"/tgt.txt", linkDir+"/sym.txt") == nil {
        vsym := editor.LoadFile(linkDir+"/sym.txt", false)
        editor.Ring = []*editor.View{vsym}
        _ = filepath.Clean(sd)
        editor.FsSync()
    }
}
