package commands_test

// Unit tests of COPY and MOVE, SPLIT and JOIN, SOS, FIND, SCHANGE, files
// that are not text, character sets and tabs -- ported from the Icon
// version's unit tests.

import (
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func TestCopyMove(t *testing.T) {
    testkit.Ut(t)
    v := five(t)
    v.Cur = 2
    commands.CmdCopy(v, "2 :4")
    testkit.Check(t, "COPY 2 :4", testkit.Joined(v), "1|2|3|4|2|3|5")
    testkit.Check(t, "COPY: last copied line current", v.Cur, 6)
    v = five(t)
    commands.CmdMove(v, "1 *")
    testkit.Check(t, "MOVE 1 * (to the end)", testkit.Joined(v), "2|3|4|5|1")
    v = five(t)
    v.Cur = 4
    commands.CmdMove(v, "2 :0")
    testkit.Check(t, "MOVE 2 :0 (to the top)", testkit.Joined(v), "4|5|1|2|3")
    testkit.Check(t, "MOVE: last moved line current", v.Cur, 2)
    v = testkit.Aview(t, []string{"1", "2", "3"})
    _, ok := commands.CmdMove(v, "2 :1")
    testkit.Check(t, "MOVE into itself", testkit.LastMsg(v, ok), "Cannot move lines into themselves")
    _, ok = commands.CmdCopy(v, "2")
    testkit.Check(t, "COPY one target", testkit.LastMsg(v, ok), "Missing operand(s)")
    v = testkit.Aview(t, []string{"a", "b", "c"})
    commands.CmdDuplicat(v, "")
    testkit.Check(t, "DUPLICAT", testkit.Joined(v), "a|a|b|c")
    v = testkit.Aview(t, []string{"a", "b", "c"})
    commands.CmdDuplicat(v, "2 2")
    testkit.Check(t, "DUPLICAT 2 2", testkit.Joined(v), "a|b|a|b|a|b|c")
    testkit.Check(t, "DUPLICAT: last line of last copy current", v.Cur, 6)
    // line names move with the lines (as on VM)
    names := func(v *editor.View) string {
        return testkit.Joined(v) + " " + fmt.Sprint(v.Points["TWO"], v.Points["FIVE"])
    }
    v = five(t)
    v.Points["TWO"], v.Points["FIVE"] = 2, 5
    v.Cur = 2
    testkit.Step(v, func() { commands.CmdMove(v, "2 :4") })
    testkit.Check(t, "MOVE down keeps names", names(v), "1|4|2|3|5 3 5")
    commands.CmdUndo(v, "")
    testkit.Check(t, "UNDO MOVE puts names back", names(v), "1|2|3|4|5 2 5")
    v.Cur = 4
    commands.CmdMove(v, "1 :1")
    testkit.Check(t, "MOVE up keeps names", names(v), "1|4|2|3|5 3 5")
    v = five(t)
    v.Points["X"] = 4
    v.Cur = 4
    commands.CmdCopy(v, "1 :1")
    testkit.Check(t, "COPY leaves names on the original", testkit.Joined(v)+" "+utils.Itoa(v.Points["X"]), "1|4|2|3|4|5 5")
    v = testkit.Aview(t, []string{"a", "b", "c", "d", "e"})
    v.Points["C"] = 3
    testkit.Pfx(v, testkit.Pin{L: 2, Text: "m2", Shadow: false}, testkit.Pin{L: 5, Text: "f", Shadow: false})
    testkit.Check(t, "prefix M keeps names", testkit.Joined(v)+" "+utils.Itoa(v.Points["C"]), "a|d|e|b|c 5")
    // splices keep every view of the file in step
    v = testkit.Aview(t, []string{"a", "b", "c", "d"})
    w := screen.MakeSibling(v)
    editor.InsertLines(v, 2, []string{"x", "y", "z"}, nil)
    testkit.Check(t, "splice insert", testkit.Joined(v)+" "+utils.Itoa(v.Nl()), "a|b|x|y|z|c|d 7")
    testkit.Check(t, "splice insert: sibling sees it", testkit.Joined(w)+" "+utils.Itoa(w.Nl()), "a|b|x|y|z|c|d 7")
    editor.DeleteLines(w, 2, 3)
    testkit.Check(t, "splice delete: other view sees it", testkit.Joined(v)+" "+utils.Itoa(v.Nl()), "a|z|c|d 4")
    v.Number = true
    testkit.Check(t, "prefix numbers on TOF and EOF", screen.PrefixText(v, 0, 5)+screen.PrefixText(v, 5, 5), "0000000005")
}

func TestSplitJoin(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"hello world", "next"})
    v.Colptr = 7
    commands.CmdSplit(v, "")
    testkit.Check(t, "SPLIT at the column pointer", testkit.Joined(v), "hello|world|next")
    testkit.Check(t, "SPLIT: the new line is current", v.Cur, 2)
    v = testkit.Aview(t, []string{"   abc def", "x"})
    v.Aidpos = []int{1, 8}
    commands.CmdSplit(v, "aligned cursor")
    testkit.Check(t, "SPLIT ALIGNED CURSOR", testkit.Joined(v), "   abc|   def|x")
    testkit.Check(t, "SPLIT CURSOR: line pointer stays", v.Cur, 1)
    v.Aidpos = []int{3, 0}
    _, ok := commands.CmdSplit(v, "cursor")
    testkit.Check(t, "SPLIT CURSOR off the text", testkit.LastMsg(v, ok), "The cursor is not on a line of the file")
    v = testkit.Aview(t, []string{"abc", "def", "g"})
    commands.CmdJoin(v, "")
    testkit.Check(t, "JOIN (after the first trailing blank)", testkit.Joined(v), "abc def|g")
    testkit.Check(t, "JOIN: line pointer stays", v.Cur, 1)
    v = testkit.Aview(t, []string{"abc  ", "   def"})
    commands.CmdJoin(v, "aligned")
    testkit.Check(t, "JOIN ALIGNED", testkit.Joined(v), "abc def")
    v = testkit.Aview(t, []string{"abc", "def"})
    v.Aidpos = []int{1, 6}
    commands.CmdJoin(v, "cursor")
    testkit.Check(t, "JOIN CURSOR (past the end)", testkit.Joined(v), "abc  def")
    v = testkit.Aview(t, []string{"abc"})
    _, ok = commands.CmdJoin(v, "")
    testkit.Check(t, "JOIN on the last line", testkit.LastMsg(v, ok), "There is no line to join")
    v = testkit.Aview(t, []string{"  abc def", "next"})
    v.Aidpos = []int{1, 7}
    commands.CmdSpltjoin(v, "")
    testkit.Check(t, "SPLTJOIN splits (aligned)", testkit.Joined(v), "  abc|  def|next")
    v.Aidpos = []int{2, 8}
    commands.CmdSpltjoin(v, "")
    testkit.Check(t, "SPLTJOIN joins after the text", testkit.Joined(v), "  abc|  def  next")
    v = testkit.Aview(t, []string{"  abc", "      def"})
    v.Aidpos = []int{1, 8}
    commands.CmdSpltjoin(v, "")
    testkit.Check(t, "SPLTJOIN join keeps the line's indent", testkit.Joined(v), "  abc    def")
    // SPLIT at a column, ALIGNED, after and before strings
    goat := "Mountain goat can negotiate ledges of 300 meters."
    v = testkit.Aview(t, []string{goat})
    commands.CmdSplit(v, "29")
    testkit.Check(t, "SP 29", testkit.Joined(v), "Mountain goat can negotiate|ledges of 300 meters.")
    v = testkit.Aview(t, []string{"    " + goat})
    commands.CmdSplit(v, "aligned 23")
    testkit.Check(t, "SP ALIGNED 23", testkit.Joined(v), "    Mountain goat can|    negotiate ledges of 300 meters.")
    v = testkit.Aview(t, []string{goat})
    commands.CmdSplit(v, "a/negotiate /")
    testkit.Check(t, "SP A/negotiate /", testkit.Joined(v), "Mountain goat can negotiate|ledges of 300 meters.")
    v = testkit.Aview(t, []string{goat})
    commands.CmdSplit(v, "15 b/ledges/")
    testkit.Check(t, "SP 15 B/ledges/", testkit.Joined(v), "Mountain goat|can negotiate|ledges of 300 meters.")
    testkit.Check(t, "SP 15 B/ledges/: last line added is current", v.Cur, 3)
    v = testkit.Aview(t, []string{"Mountain goat"})
    _, ok = commands.CmdSplit(v, "/xyz")
    testkit.Check(t, "SPLIT string not found", testkit.LastMsg(v, ok)+" "+testkit.Joined(v), "Not found Mountain goat")
    _, ok = commands.CmdSplit(v, "9 3")
    testkit.Check(t, "SPLIT columns out of order", testkit.LastMsg(v, ok), "Invalid SPLIT column(s) defined")
    // JOIN forms
    v = testkit.Aview(t, []string{"a", "b", "c", "d"})
    commands.CmdJoin(v, "/;/ /; /")
    testkit.Check(t, "JOIN /;/ /; /", testkit.Joined(v), "a;b; c|d")
    v = testkit.Aview(t, []string{"abcdefgh", "XY", "Z"})
    commands.CmdJoin(v, "3 7")
    testkit.Check(t, "JOIN 3 7 (overlays)", testkit.Joined(v), "abXYefZh")
    v = testkit.Aview(t, []string{"This line is xx", "too short."})
    v.Aidpos = []int{1, 14}
    commands.CmdJoin(v, "cursor")
    testkit.Check(t, "JOIN CURSOR overlays", testkit.Joined(v), "This line is too short.")
    v = testkit.Aview(t, []string{"abcdef", "XY"})
    v.Colptr = 2
    commands.CmdJoin(v, "column")
    testkit.Check(t, "JOIN COLUMN", testkit.Joined(v), "aXYdef")
    v = testkit.Aview(t, []string{"abc", "def", "ghi"})
    v.Trunc = 5
    commands.CmdJoin(v, "")
    testkit.Check(t, "JOIN spills past TRUNC", testkit.Joined(v), "abc d|ef|ghi")
    v = testkit.Aview(t, []string{"ab", "12cd"})
    v.ZoneL = 3
    commands.CmdJoin(v, "")
    testkit.Check(t, "JOIN leaves text before the zone", testkit.Joined(v), "ab cd|12")
}

func TestSos(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b", "c"})
    v.Aidpos = []int{1, 1}
    commands.CmdSos(v, "lineadd")
    testkit.Check(t, "SOS LINEADD after the cursor line", testkit.Joined(v), "a||b|c")
    testkit.Check(t, "SOS LINEADD cursor", testkit.CursorLine(v), 2)
    // (the current line moves down a number wherever the cursor is: the
    // lines above the new one scroll up, as XEDIT has it)
    for _, c := range []struct{ cur, at int }{{4, 2}, {2, 4}, {3, 3}} {
        w := testkit.Aview(t, []string{"a", "b", "c", "d", "e"})
        w.Cur, w.Aidpos = c.cur, []int{c.at, 1}
        commands.CmdSos(w, "lineadd")
        testkit.Check(t, fmt.Sprintf("SOS LINEADD, current %d, cursor on %d", c.cur, c.at),
            fmt.Sprint(w.Cur, " ", w.Lt(c.at+1) == "", " ", testkit.CursorLine(w)), fmt.Sprint(c.cur+1, " true ", c.at+1))
    }
    v.Aidpos = nil
    v.Cur = 3
    commands.CmdSos(v, "linedel")
    testkit.Check(t, "SOS LINEDEL on the current line", testkit.Joined(v), "a||c")
    // (above the current line: the current line keeps its number, so the
    // lines below move up, as XEDIT has it)
    w := testkit.Aview(t, []string{"a", "b", "c", "d", "e"})
    w.Cur, w.Aidpos = 4, []int{2, 1}
    commands.CmdSos(w, "linedel")
    testkit.Check(t, "SOS LINEDEL above the current line", fmt.Sprint(testkit.Joined(w), " ", w.Cur, " ", w.Lt(w.Cur)), "a|c|d|e 4 e")
    w.Cur, w.Aidpos = 4, []int{1, 1}
    commands.CmdSos(w, "linedel")
    testkit.Check(t, "... the current line the last: End of File becomes current", fmt.Sprint(testkit.Joined(w), " ", w.Cur == editor.Eofl(w)), "c|d|e true")
    v.Aidpos = []int{3, 1}
    commands.CmdSos(v, "makecurr")
    testkit.Check(t, "SOS MAKECURR", v.Cur, 3)
    v.Cursor = &editor.Cursor{Kind: "ABS", Row: 5, Col: 5}
    commands.CmdSos(v, "tabcmd")
    testkit.Check(t, "SOS TABCMD (to the command line)", v.Cursor == nil, true)
    v.Tabs = []int{1, 5, 10}
    v.Aidpos = []int{1, 6}
    commands.CmdSos(v, "tabf")
    testkit.Check(t, "SOS TABF", testkit.CursorCol(v), 10)
    commands.CmdSos(v, "tabb")
    testkit.Check(t, "SOS TABB", testkit.CursorCol(v), 5)
    _, ok := commands.CmdSos(v, "frob")
    testkit.Check(t, "SOS bad", testkit.LastMsg(v, ok), "Invalid SOS subcommand: FROB")
}

func TestFind(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"apple pie", "banana", "  apple", "apricot", "Apple"})
    v.Cur = 0
    commands.CmdFind(v, "apple")
    testkit.Check(t, "FIND", v.Cur, 1)
    commands.CmdFind(v, "ap")
    testkit.Check(t, "FIND again", v.Cur, 4)
    commands.CmdFindup(v, "apple")
    testkit.Check(t, "FINDUP", v.Cur, 1)
    v.Cur = 0
    commands.CmdFind(v, "_ apple")
    testkit.Check(t, "FIND with _ for a blank and blank for any", v.Cur, 3)
    v.Cur = 0
    commands.CmdNfind(v, "a")
    testkit.Check(t, "NFIND", v.Cur, 2)
    v.Cur = 5
    commands.CmdNfindup(v, "a")
    testkit.Check(t, "NFINDUP", v.Cur, 3)
    v.Cur = 1
    commands.CmdFind(v, "cherry")
    testkit.Check(t, "FIND not found, STAY OFF -> End of File", utils.Itoa(v.Cur)+" "+testkit.MsgOf(v), "6 Target not found")
    v.CaseIgnore = true
    v.Cur = 1
    commands.CmdFind(v, "APPLE")
    testkit.Check(t, "FIND with CASE IGNORE", v.Cur, 5)
    _, ok := commands.CmdFind(v, "")
    testkit.Check(t, "FIND with nothing", testkit.LastMsg(v, ok), "Missing operand(s)")
}

// setShown makes lines ls the ones on the screen.
func setShown(v *editor.View, ls ...int) {
    v.Shown = map[int]*editor.Field{}
    for _, l := range ls {
        v.Shown[l] = &editor.Field{}
    }
}

func schAt(v *editor.View) string {
    if v.Sch == nil {
        return "nil"
    }
    return fmt.Sprintf("%d,%d", v.Sch.Line, v.Sch.Col)
}

func TestSchange(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a x a", "b", "a"})
    setShown(v, 1, 2, 3)
    commands.CmdSchange(v, "6", "c/a/Z/ * *")
    testkit.Check(t, "SCHANGE finds the first", schAt(v)+" "+testkit.MsgOf(v), "1,1 String a found; --- PF6 set for selective CHANGE")
    v.Aidpos = []int{1, 1}
    commands.SchangeChange(v)
    testkit.Check(t, "the change key changes it", testkit.Joined(v)+" "+testkit.MsgOf(v), "Z x a|b|a String a changed to Z")
    commands.CmdSchange(v, "6", "")
    testkit.Check(t, "SCHANGE again finds the next", schAt(v), "1,5")
    commands.CmdSchange(v, "6", "")
    testkit.Check(t, "SCHANGE again skips it", fmt.Sprintf("%s %s colptr %d cur %d", testkit.Joined(v), schAt(v), v.Colptr, v.Cur),
        "Z x a|b|a 3,1 colptr 1 cur 1")
    v.Aidpos = []int{2, 1}
    commands.SchangeChange(v)
    testkit.Check(t, "change key after the cursor moved", testkit.Joined(v)+" "+testkit.MsgOf(v), "Z x a|b|a CHANGE not valid after cursor movement")
    v.Sch = nil
    v.Cur = 1
    commands.CmdSchange(v, "6", "")
    testkit.Check(t, "SCHANGE with no command uses LASTLORC", schAt(v), "1,5")
    commands.CmdSchange(v, "6", "")
    setShown(v, 1, 2)
    commands.CmdSchange(v, "6", "")
    testkit.Check(t, "SCHANGE to the end", schAt(v)+" "+testkit.MsgOf(v), "nil Not found")
    v = testkit.Aview(t, []string{"one", "two", "x two"})
    setShown(v, 1, 2)
    commands.CmdSchange(v, "6", "cl /two/")
    commands.CmdSchange(v, "6", "")
    testkit.Check(t, "SCHANGE CLOCATE, off the screen scrolls", fmt.Sprintf("%s cur %d %s", schAt(v), v.Cur, testkit.MsgOf(v)),
        "3,3 cur 3 Target two found")
    v.Aidpos = []int{3, 3}
    _, ok := commands.SchangeChange(v)
    testkit.Check(t, "CHANGE key with CLOCATE", testkit.LastMsg(v, ok), "CHANGE not valid with CLOCATE")
    _, ok = commands.CmdSchange(v, "6", "top")
    testkit.Check(t, "SCHANGE needs a CHANGE or CLOCATE", testkit.LastMsg(v, ok), "No CHANGE or CLOCATE subcommand specified")
    v.Lastlorc, v.Sch = "", nil
    _, ok = commands.CmdSchange(v, "6", "")
    testkit.Check(t, "SCHANGE with nothing to use", testkit.LastMsg(v, ok), "No CHANGE or CLOCATE subcommand specified")
}

// Files that are not text: every byte must come back as it was.
func TestBinaryFiles(t *testing.T) {
    testkit.Ut(t)
    name := filepath.Join(t.TempDir(), "binary")
    var all strings.Builder
    for i := 0; i < 256; i++ {
        all.WriteByte(byte(i))
    }
    for _, data := range []string{"a\rb\r\nc\n", "no newline at the end", "", "\n",
        "x\xFFy\t\xFF\x00z\n" + all.String() + "\n" + all.String()} {
        os.WriteFile(name, []byte(data), 0o644)
        v := editor.LoadFile(name, false)
        f, _ := os.Create(name)
        editor.WriteLines(v, f)
        f.Close()
        out, _ := os.ReadFile(name)
        testkit.Check(t, fmt.Sprintf("binary round trip %.20q", data), string(out), data)
    }
    os.WriteFile(name, []byte("a\rb\nc"), 0o644)
    lines, noeol, _ := editor.ReadLines(name)
    testkit.Check(t, "readLines: a lone CR does not end a line", fmt.Sprintf("%q", lines), `["a\rb" "c"]`)
    testkit.Check(t, "readLines: no newline at the end", noeol, true)
    testkit.Check(t, "binary: NUL early", editor.IsBinary([]string{"abc", "d\x00e"}), true)
    testkit.Check(t, "binary: text", editor.IsBinary([]string{"abc", "caf\xC3\xA9\t"}), false)
    testkit.Check(t, "binary: NUL past 8000 bytes", editor.IsBinary([]string{strings.Repeat("x", 9000), "\x00"}), false)
}

func TestCharsets(t *testing.T) {
    testkit.Ut(t)
    testkit.Check(t, "ascii file is UTF8", editor.CodecFor([]string{"abc", "def"}).Kind, "UTF8")
    c := editor.CodecFor([]string{"caf\xC3\xA9", "\xE2\x9C\x93 ok"})
    testkit.Check(t, "utf-8 file", c.Kind, "UTF8")
    d, _ := editor.DecodeLine(c, "caf\xC3\xA9 \xC3\xA9")
    testkit.Check(t, "one byte per character", len(d), 6)
    testkit.Check(t, "same character, same byte", d[3] == d[5], true)
    testkit.Check(t, "round trip", editor.EncodeLine(c, d), "caf\xC3\xA9 \xC3\xA9")
    d2, _ := editor.DecodeLine(c, "caf\xC3\xA9 au lait")
    testkit.Check(t, "round trip ending in ASCII", editor.EncodeLine(c, d2), "caf\xC3\xA9 au lait")
    testkit.Check(t, "round trip, ASCII only after", editor.EncodeLine(c, "plain"), "plain")
    g, _ := editor.CodecGlyph(c, d[3])
    testkit.Check(t, "glyph", g, "\xC3\xA9")
    in, ok := editor.CodecInput(c, "\xC3\xBC")
    testkit.Check(t, "typed character", ok && in != "", true)
    testkit.Check(t, "typed character round trip", editor.EncodeLine(c, in), "\xC3\xBC")
    testkit.Check(t, "latin-1 file", editor.CodecFor([]string{"caf\xE9"}).Kind, "LATIN1")
    c = editor.CodecFor([]string{"caf\xE9"})
    d, _ = editor.DecodeLine(c, "caf\xE9")
    testkit.Check(t, "latin-1 kept", editor.EncodeLine(c, d), "caf\xE9")
    g, _ = editor.CodecGlyph(c, 0xE9)
    testkit.Check(t, "latin-1 glyph", g, "\xC3\xA9")
    in, _ = editor.CodecInput(c, "\xC3\xA9")
    testkit.Check(t, "latin-1 input", in, "\xE9")
    _, ok = editor.CodecInput(c, "\xE2\x9C\x93")
    testkit.Check(t, "latin-1 cannot take a checkmark", ok, false)
    var raws []string
    for n := 256; n <= 400; n++ {
        raws = append(raws, utils.Utf8Encode(n))
    }
    testkit.Check(t, "too many characters", editor.CodecFor(raws).Kind, "BYTES")
    n, _ := editor.Utf8Codepoint(utils.Utf8Encode(0x1F600))
    testkit.Check(t, "utf8Encode/codepoint", n, 0x1F600)
    testkit.Check(t, "invalid utf-8", editor.Utf8Valid("a\xC3"), false)
    testkit.Check(t, "overlong lead", editor.Utf8Valid("\xC0\xAF"), false)
}

func TestTabs(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"x"})
    s := editor.TabExpand(v, "\tab")
    testkit.Check(t, "tab at column 1", fmt.Sprint(len(s), " ", s[8] == 'a'), "10 true")
    s = editor.TabExpand(v, "abc\tz")
    testkit.Check(t, "tab after text", fmt.Sprintf("%q %d", s[3], len(s)), `'\t' 9`)
    testkit.Check(t, "compress", editor.TabCompress(s), "abc\tz")
    testkit.Check(t, "tab on a stop", len(editor.TabExpand(v, "12345678\tz")), 17)
    testkit.Check(t, "normalize: typed over a tab", editor.TabCompress(editor.TabNormalize(v, "abX"+strings.Repeat("\xFF", 5)+"z")), "abXz")
    testkit.Check(t, "normalize: text before a tab", string(editor.TabNormalize(v, "abcd\t\xFF\xFF\xFFz")[8]), "z")
    v.Fd.Tabsin = 4
    testkit.Check(t, "tabsin 4", len(editor.TabExpand(v, "\tz")), 5)
    v.Fd.Tabsin = 0
    testkit.Check(t, "tabsin off", editor.TabExpand(v, "\tz"), "\tz")
    v = testkit.Aview(t, []string{"a\tb"})
    v.Fd.Lines[0].Text = editor.TabExpand(v, v.Lt(1))
    editor.ReplaceLine(v, 1, v.Lt(1)+"!")
    testkit.Check(t, "replaceLine keeps the tab", editor.TabCompress(v.Lt(1)), "a\tb!")
}
