package main

// Unit tests of COPY and MOVE, SPLIT and JOIN, SOS, FIND, SCHANGE, files
// that are not text, character sets and tabs -- ported from the Icon
// version's unit tests.

import (
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "testing"
)

func TestCopyMove(t *testing.T) {
    ut(t)
    v := five(t)
    v.cur = 2
    cmdCopy(v, "2 :4")
    check(t, "COPY 2 :4", joined(v), "1|2|3|4|2|3|5")
    check(t, "COPY: last copied line current", v.cur, 6)
    v = five(t)
    cmdMove(v, "1 *")
    check(t, "MOVE 1 * (to the end)", joined(v), "2|3|4|5|1")
    v = five(t)
    v.cur = 4
    cmdMove(v, "2 :0")
    check(t, "MOVE 2 :0 (to the top)", joined(v), "4|5|1|2|3")
    check(t, "MOVE: last moved line current", v.cur, 2)
    v = aview(t, []string{"1", "2", "3"})
    _, ok := cmdMove(v, "2 :1")
    check(t, "MOVE into itself", lastMsg(v, ok), "Cannot move lines into themselves")
    _, ok = cmdCopy(v, "2")
    check(t, "COPY one target", lastMsg(v, ok), "Missing operand(s)")
    v = aview(t, []string{"a", "b", "c"})
    cmdDuplicat(v, "")
    check(t, "DUPLICAT", joined(v), "a|a|b|c")
    v = aview(t, []string{"a", "b", "c"})
    cmdDuplicat(v, "2 2")
    check(t, "DUPLICAT 2 2", joined(v), "a|b|a|b|a|b|c")
    check(t, "DUPLICAT: last line of last copy current", v.cur, 6)
    // line names move with the lines (as on VM)
    names := func(v *View) string {
        return joined(v) + " " + fmt.Sprint(v.points["TWO"], v.points["FIVE"])
    }
    v = five(t)
    v.points["TWO"], v.points["FIVE"] = 2, 5
    v.cur = 2
    step(v, func() { cmdMove(v, "2 :4") })
    check(t, "MOVE down keeps names", names(v), "1|4|2|3|5 3 5")
    cmdUndo(v, "")
    check(t, "UNDO MOVE puts names back", names(v), "1|2|3|4|5 2 5")
    v.cur = 4
    cmdMove(v, "1 :1")
    check(t, "MOVE up keeps names", names(v), "1|4|2|3|5 3 5")
    v = five(t)
    v.points["X"] = 4
    v.cur = 4
    cmdCopy(v, "1 :1")
    check(t, "COPY leaves names on the original", joined(v)+" "+itoa(v.points["X"]), "1|4|2|3|4|5 5")
    v = aview(t, []string{"a", "b", "c", "d", "e"})
    v.points["C"] = 3
    pfx(v, pin{2, "m2", false}, pin{5, "f", false})
    check(t, "prefix M keeps names", joined(v)+" "+itoa(v.points["C"]), "a|d|e|b|c 5")
    // splices keep every view of the file in step
    v = aview(t, []string{"a", "b", "c", "d"})
    w := makeSibling(v)
    insertLines(v, 2, []string{"x", "y", "z"}, nil)
    check(t, "splice insert", joined(v)+" "+itoa(v.nl()), "a|b|x|y|z|c|d 7")
    check(t, "splice insert: sibling sees it", joined(w)+" "+itoa(w.nl()), "a|b|x|y|z|c|d 7")
    deleteLines(w, 2, 3)
    check(t, "splice delete: other view sees it", joined(v)+" "+itoa(v.nl()), "a|z|c|d 4")
    v.number = true
    check(t, "prefix numbers on TOF and EOF", prefixText(v, 0, 5)+prefixText(v, 5, 5), "0000000005")
}

func TestSplitJoin(t *testing.T) {
    ut(t)
    v := aview(t, []string{"hello world", "next"})
    v.colptr = 7
    cmdSplit(v, "")
    check(t, "SPLIT at the column pointer", joined(v), "hello|world|next")
    check(t, "SPLIT: the new line is current", v.cur, 2)
    v = aview(t, []string{"   abc def", "x"})
    v.aidpos = []int{1, 8}
    cmdSplit(v, "aligned cursor")
    check(t, "SPLIT ALIGNED CURSOR", joined(v), "   abc|   def|x")
    check(t, "SPLIT CURSOR: line pointer stays", v.cur, 1)
    v.aidpos = []int{3, 0}
    _, ok := cmdSplit(v, "cursor")
    check(t, "SPLIT CURSOR off the text", lastMsg(v, ok), "The cursor is not on a line of the file")
    v = aview(t, []string{"abc", "def", "g"})
    cmdJoin(v, "")
    check(t, "JOIN (after the first trailing blank)", joined(v), "abc def|g")
    check(t, "JOIN: line pointer stays", v.cur, 1)
    v = aview(t, []string{"abc  ", "   def"})
    cmdJoin(v, "aligned")
    check(t, "JOIN ALIGNED", joined(v), "abc def")
    v = aview(t, []string{"abc", "def"})
    v.aidpos = []int{1, 6}
    cmdJoin(v, "cursor")
    check(t, "JOIN CURSOR (past the end)", joined(v), "abc  def")
    v = aview(t, []string{"abc"})
    _, ok = cmdJoin(v, "")
    check(t, "JOIN on the last line", lastMsg(v, ok), "There is no line to join")
    v = aview(t, []string{"  abc def", "next"})
    v.aidpos = []int{1, 7}
    cmdSpltjoin(v, "")
    check(t, "SPLTJOIN splits (aligned)", joined(v), "  abc|  def|next")
    v.aidpos = []int{2, 8}
    cmdSpltjoin(v, "")
    check(t, "SPLTJOIN joins after the text", joined(v), "  abc|  def  next")
    v = aview(t, []string{"  abc", "      def"})
    v.aidpos = []int{1, 8}
    cmdSpltjoin(v, "")
    check(t, "SPLTJOIN join keeps the line's indent", joined(v), "  abc    def")
    // SPLIT at a column, ALIGNED, after and before strings
    goat := "Mountain goat can negotiate ledges of 300 meters."
    v = aview(t, []string{goat})
    cmdSplit(v, "29")
    check(t, "SP 29", joined(v), "Mountain goat can negotiate|ledges of 300 meters.")
    v = aview(t, []string{"    " + goat})
    cmdSplit(v, "aligned 23")
    check(t, "SP ALIGNED 23", joined(v), "    Mountain goat can|    negotiate ledges of 300 meters.")
    v = aview(t, []string{goat})
    cmdSplit(v, "a/negotiate /")
    check(t, "SP A/negotiate /", joined(v), "Mountain goat can negotiate|ledges of 300 meters.")
    v = aview(t, []string{goat})
    cmdSplit(v, "15 b/ledges/")
    check(t, "SP 15 B/ledges/", joined(v), "Mountain goat|can negotiate|ledges of 300 meters.")
    check(t, "SP 15 B/ledges/: last line added is current", v.cur, 3)
    v = aview(t, []string{"Mountain goat"})
    _, ok = cmdSplit(v, "/xyz")
    check(t, "SPLIT string not found", lastMsg(v, ok)+" "+joined(v), "Not found Mountain goat")
    _, ok = cmdSplit(v, "9 3")
    check(t, "SPLIT columns out of order", lastMsg(v, ok), "Invalid SPLIT column(s) defined")
    // JOIN forms
    v = aview(t, []string{"a", "b", "c", "d"})
    cmdJoin(v, "/;/ /; /")
    check(t, "JOIN /;/ /; /", joined(v), "a;b; c|d")
    v = aview(t, []string{"abcdefgh", "XY", "Z"})
    cmdJoin(v, "3 7")
    check(t, "JOIN 3 7 (overlays)", joined(v), "abXYefZh")
    v = aview(t, []string{"This line is xx", "too short."})
    v.aidpos = []int{1, 14}
    cmdJoin(v, "cursor")
    check(t, "JOIN CURSOR overlays", joined(v), "This line is too short.")
    v = aview(t, []string{"abcdef", "XY"})
    v.colptr = 2
    cmdJoin(v, "column")
    check(t, "JOIN COLUMN", joined(v), "aXYdef")
    v = aview(t, []string{"abc", "def", "ghi"})
    v.trunc = 5
    cmdJoin(v, "")
    check(t, "JOIN spills past TRUNC", joined(v), "abc d|ef|ghi")
    v = aview(t, []string{"ab", "12cd"})
    v.zoneL = 3
    cmdJoin(v, "")
    check(t, "JOIN leaves text before the zone", joined(v), "ab cd|12")
}

// cursorCol is the column of the file the cursor is in, or -1.
func cursorCol(v *View) int {
    if v.cursor == nil || v.cursor.kind != "FIELD" {
        return -1
    }
    return v.cursor.off
}

func TestSos(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b", "c"})
    v.aidpos = []int{1, 1}
    cmdSos(v, "lineadd")
    check(t, "SOS LINEADD after the cursor line", joined(v), "a||b|c")
    check(t, "SOS LINEADD cursor", cursorLine(v), 2)
    // (the current line moves down a number wherever the cursor is: the
    // lines above the new one scroll up, as XEDIT has it)
    for _, c := range []struct{ cur, at int }{{4, 2}, {2, 4}, {3, 3}} {
        w := aview(t, []string{"a", "b", "c", "d", "e"})
        w.cur, w.aidpos = c.cur, []int{c.at, 1}
        cmdSos(w, "lineadd")
        check(t, fmt.Sprintf("SOS LINEADD, current %d, cursor on %d", c.cur, c.at),
            fmt.Sprint(w.cur, " ", w.lt(c.at+1) == "", " ", cursorLine(w)), fmt.Sprint(c.cur+1, " true ", c.at+1))
    }
    v.aidpos = nil
    v.cur = 3
    cmdSos(v, "linedel")
    check(t, "SOS LINEDEL on the current line", joined(v), "a||c")
    // (above the current line: the current line keeps its number, so the
    // lines below move up, as XEDIT has it)
    w := aview(t, []string{"a", "b", "c", "d", "e"})
    w.cur, w.aidpos = 4, []int{2, 1}
    cmdSos(w, "linedel")
    check(t, "SOS LINEDEL above the current line", fmt.Sprint(joined(w), " ", w.cur, " ", w.lt(w.cur)), "a|c|d|e 4 e")
    w.cur, w.aidpos = 4, []int{1, 1}
    cmdSos(w, "linedel")
    check(t, "... the current line the last: End of File becomes current", fmt.Sprint(joined(w), " ", w.cur == eofl(w)), "c|d|e true")
    v.aidpos = []int{3, 1}
    cmdSos(v, "makecurr")
    check(t, "SOS MAKECURR", v.cur, 3)
    v.cursor = &Cursor{kind: "ABS", row: 5, col: 5}
    cmdSos(v, "tabcmd")
    check(t, "SOS TABCMD (to the command line)", v.cursor == nil, true)
    v.tabs = []int{1, 5, 10}
    v.aidpos = []int{1, 6}
    cmdSos(v, "tabf")
    check(t, "SOS TABF", cursorCol(v), 10)
    cmdSos(v, "tabb")
    check(t, "SOS TABB", cursorCol(v), 5)
    _, ok := cmdSos(v, "frob")
    check(t, "SOS bad", lastMsg(v, ok), "Invalid SOS subcommand: FROB")
}

func TestFind(t *testing.T) {
    ut(t)
    v := aview(t, []string{"apple pie", "banana", "  apple", "apricot", "Apple"})
    v.cur = 0
    cmdFind(v, "apple")
    check(t, "FIND", v.cur, 1)
    cmdFind(v, "ap")
    check(t, "FIND again", v.cur, 4)
    cmdFindup(v, "apple")
    check(t, "FINDUP", v.cur, 1)
    v.cur = 0
    cmdFind(v, "_ apple")
    check(t, "FIND with _ for a blank and blank for any", v.cur, 3)
    v.cur = 0
    cmdNfind(v, "a")
    check(t, "NFIND", v.cur, 2)
    v.cur = 5
    cmdNfindup(v, "a")
    check(t, "NFINDUP", v.cur, 3)
    v.cur = 1
    cmdFind(v, "cherry")
    check(t, "FIND not found, STAY OFF -> End of File", itoa(v.cur)+" "+msgOf(v), "6 Target not found")
    v.caseIgnore = true
    v.cur = 1
    cmdFind(v, "APPLE")
    check(t, "FIND with CASE IGNORE", v.cur, 5)
    _, ok := cmdFind(v, "")
    check(t, "FIND with nothing", lastMsg(v, ok), "Missing operand(s)")
}

// setShown makes lines ls the ones on the screen.
func setShown(v *View, ls ...int) {
    v.shown = map[int]*Field{}
    for _, l := range ls {
        v.shown[l] = &Field{}
    }
}

func schAt(v *View) string {
    if v.sch == nil {
        return "nil"
    }
    return fmt.Sprintf("%d,%d", v.sch.line, v.sch.col)
}

func TestSchange(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a x a", "b", "a"})
    setShown(v, 1, 2, 3)
    cmdSchange(v, "6", "c/a/Z/ * *")
    check(t, "SCHANGE finds the first", schAt(v)+" "+msgOf(v), "1,1 String a found; --- PF6 set for selective CHANGE")
    v.aidpos = []int{1, 1}
    schangeChange(v)
    check(t, "the change key changes it", joined(v)+" "+msgOf(v), "Z x a|b|a String a changed to Z")
    cmdSchange(v, "6", "")
    check(t, "SCHANGE again finds the next", schAt(v), "1,5")
    cmdSchange(v, "6", "")
    check(t, "SCHANGE again skips it", fmt.Sprintf("%s %s colptr %d cur %d", joined(v), schAt(v), v.colptr, v.cur),
        "Z x a|b|a 3,1 colptr 1 cur 1")
    v.aidpos = []int{2, 1}
    schangeChange(v)
    check(t, "change key after the cursor moved", joined(v)+" "+msgOf(v), "Z x a|b|a CHANGE not valid after cursor movement")
    v.sch = nil
    v.cur = 1
    cmdSchange(v, "6", "")
    check(t, "SCHANGE with no command uses LASTLORC", schAt(v), "1,5")
    cmdSchange(v, "6", "")
    setShown(v, 1, 2)
    cmdSchange(v, "6", "")
    check(t, "SCHANGE to the end", schAt(v)+" "+msgOf(v), "nil Not found")
    v = aview(t, []string{"one", "two", "x two"})
    setShown(v, 1, 2)
    cmdSchange(v, "6", "cl /two/")
    cmdSchange(v, "6", "")
    check(t, "SCHANGE CLOCATE, off the screen scrolls", fmt.Sprintf("%s cur %d %s", schAt(v), v.cur, msgOf(v)),
        "3,3 cur 3 Target two found")
    v.aidpos = []int{3, 3}
    _, ok := schangeChange(v)
    check(t, "CHANGE key with CLOCATE", lastMsg(v, ok), "CHANGE not valid with CLOCATE")
    _, ok = cmdSchange(v, "6", "top")
    check(t, "SCHANGE needs a CHANGE or CLOCATE", lastMsg(v, ok), "No CHANGE or CLOCATE subcommand specified")
    v.lastlorc, v.sch = "", nil
    _, ok = cmdSchange(v, "6", "")
    check(t, "SCHANGE with nothing to use", lastMsg(v, ok), "No CHANGE or CLOCATE subcommand specified")
}

// Files that are not text: every byte must come back as it was.
func TestBinaryFiles(t *testing.T) {
    ut(t)
    name := filepath.Join(t.TempDir(), "binary")
    var all strings.Builder
    for i := 0; i < 256; i++ {
        all.WriteByte(byte(i))
    }
    for _, data := range []string{"a\rb\r\nc\n", "no newline at the end", "", "\n",
        "x\xFFy\t\xFF\x00z\n" + all.String() + "\n" + all.String()} {
        os.WriteFile(name, []byte(data), 0o644)
        v := loadFile(name, false)
        f, _ := os.Create(name)
        writeLines(v, f)
        f.Close()
        out, _ := os.ReadFile(name)
        check(t, fmt.Sprintf("binary round trip %.20q", data), string(out), data)
    }
    os.WriteFile(name, []byte("a\rb\nc"), 0o644)
    lines, noeol, _ := readLines(name)
    check(t, "readLines: a lone CR does not end a line", fmt.Sprintf("%q", lines), `["a\rb" "c"]`)
    check(t, "readLines: no newline at the end", noeol, true)
    check(t, "binary: NUL early", isBinary([]string{"abc", "d\x00e"}), true)
    check(t, "binary: text", isBinary([]string{"abc", "caf\xC3\xA9\t"}), false)
    check(t, "binary: NUL past 8000 bytes", isBinary([]string{strings.Repeat("x", 9000), "\x00"}), false)
}

func TestCharsets(t *testing.T) {
    ut(t)
    check(t, "ascii file is UTF8", codecFor([]string{"abc", "def"}).kind, "UTF8")
    c := codecFor([]string{"caf\xC3\xA9", "\xE2\x9C\x93 ok"})
    check(t, "utf-8 file", c.kind, "UTF8")
    d, _ := decodeLine(c, "caf\xC3\xA9 \xC3\xA9")
    check(t, "one byte per character", len(d), 6)
    check(t, "same character, same byte", d[3] == d[5], true)
    check(t, "round trip", encodeLine(c, d), "caf\xC3\xA9 \xC3\xA9")
    d2, _ := decodeLine(c, "caf\xC3\xA9 au lait")
    check(t, "round trip ending in ASCII", encodeLine(c, d2), "caf\xC3\xA9 au lait")
    check(t, "round trip, ASCII only after", encodeLine(c, "plain"), "plain")
    g, _ := codecGlyph(c, d[3])
    check(t, "glyph", g, "\xC3\xA9")
    in, ok := codecInput(c, "\xC3\xBC")
    check(t, "typed character", ok && in != "", true)
    check(t, "typed character round trip", encodeLine(c, in), "\xC3\xBC")
    check(t, "latin-1 file", codecFor([]string{"caf\xE9"}).kind, "LATIN1")
    c = codecFor([]string{"caf\xE9"})
    d, _ = decodeLine(c, "caf\xE9")
    check(t, "latin-1 kept", encodeLine(c, d), "caf\xE9")
    g, _ = codecGlyph(c, 0xE9)
    check(t, "latin-1 glyph", g, "\xC3\xA9")
    in, _ = codecInput(c, "\xC3\xA9")
    check(t, "latin-1 input", in, "\xE9")
    _, ok = codecInput(c, "\xE2\x9C\x93")
    check(t, "latin-1 cannot take a checkmark", ok, false)
    var raws []string
    for n := 256; n <= 400; n++ {
        raws = append(raws, utf8Encode(n))
    }
    check(t, "too many characters", codecFor(raws).kind, "BYTES")
    n, _ := utf8Codepoint(utf8Encode(0x1F600))
    check(t, "utf8Encode/codepoint", n, 0x1F600)
    check(t, "invalid utf-8", utf8Valid("a\xC3"), false)
    check(t, "overlong lead", utf8Valid("\xC0\xAF"), false)
}

func TestTabs(t *testing.T) {
    ut(t)
    v := aview(t, []string{"x"})
    s := tabExpand(v, "\tab")
    check(t, "tab at column 1", fmt.Sprint(len(s), " ", s[8] == 'a'), "10 true")
    s = tabExpand(v, "abc\tz")
    check(t, "tab after text", fmt.Sprintf("%q %d", s[3], len(s)), `'\t' 9`)
    check(t, "compress", tabCompress(s), "abc\tz")
    check(t, "tab on a stop", len(tabExpand(v, "12345678\tz")), 17)
    check(t, "normalize: typed over a tab", tabCompress(tabNormalize(v, "abX"+strings.Repeat("\xFF", 5)+"z")), "abXz")
    check(t, "normalize: text before a tab", string(tabNormalize(v, "abcd\t\xFF\xFF\xFFz")[8]), "z")
    v.fd.tabsin = 4
    check(t, "tabsin 4", len(tabExpand(v, "\tz")), 5)
    v.fd.tabsin = 0
    check(t, "tabsin off", tabExpand(v, "\tz"), "\tz")
    v = aview(t, []string{"a\tb"})
    v.fd.lines[0].text = tabExpand(v, v.lt(1))
    replaceLine(v, 1, v.lt(1)+"!")
    check(t, "replaceLine keeps the tab", tabCompress(v.lt(1)), "a\tb!")
}
