package lsp_test

// Unit tests of the language server client (positions, configurations,
// diagnostics, semantic tokens, inactive regions, occurrences, changes
// sent) and of the journal -- ported from the Icon version's
// unit tests.

import (
    "fmt"
    "os"
    "strings"
    "testing"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/lsp"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// syncImage is a didChange's contentChanges as "first-last text" (lines
// from 0), or "all text" for the whole text; "none" if nothing is sent.
func syncImage(cs utils.JArr, ok bool) string {
    if !ok || len(cs) == 0 {
        return "none"
    }
    c := lsp.JObj(cs[0])
    text, _ := utils.JStr(c["text"])
    if c["range"] == nil {
        return "all " + text
    }
    a, _ := utils.JInt(lsp.JGet(c, "range", "start", "line"))
    b, _ := utils.JInt(lsp.JGet(c, "range", "end", "line"))
    return fmt.Sprintf("%d-%d %s", a, b, text)
}

func TestLsp(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"caf\xc3\xa9 \xe2\x9c\x93 x", "a\tb", "\xf0\x9f\x98\x80z"})
    for i := range v.Fd.Lines {
        v.Fd.Lines[i].Text, _ = editor.FromUTF8(v, v.Fd.Lines[i].Text)
    }
    col := func(l, ch int, enc string) int { c, _ := lsp.Col(v, l, ch, enc); return c }
    // columns: c a f é _ ✓ _ x -> 8 columns; é is 2 UTF-8 bytes, ✓ 3
    testkit.Check(t, "lspChar utf-8", lsp.Char(v, 1, 8, "utf-8"), 10)
    testkit.Check(t, "lspChar utf-16", lsp.Char(v, 1, 8, "utf-16"), 7)
    testkit.Check(t, "lspChar past the end", lsp.Char(v, 1, 11, "utf-16"), 10)
    testkit.Check(t, "lspCol utf-8", col(1, 10, "utf-8"), 8)
    testkit.Check(t, "lspCol utf-16", col(1, 7, "utf-16"), 8)
    testkit.Check(t, "lspCol past the end", col(1, 9, "utf-16"), 10)
    testkit.Check(t, "lspChar: an emoji is 2 in UTF-16", lsp.Char(v, 3, 2, "utf-16"), 2)
    testkit.Check(t, "lspCol: after an emoji", col(3, 2, "utf-16"), 2)
    // with TABSIN the tab's fillers are not characters
    v.Fd.Tabsin = 8
    v.Fd.Lines[1].Text = editor.TabExpand(v, "a\tb")
    testkit.Check(t, "lspChar with TABSIN", lsp.Char(v, 2, 9, "utf-16"), 2)
    testkit.Check(t, "lspCol with TABSIN", col(2, 2, "utf-16"), 9)
    v.Fd.Tabsin = 0
    testkit.Check(t, "lspURI", lsp.URI("/a b/c%d.e"), "file:///a%20b/c%25d.e")
    p, _ := lsp.UriPath("file:///a%20b/c%25d.e")
    testkit.Check(t, "uriPath", p, "/a b/c%d.e")
    e1, _ := lsp.FileExt("/x.y/z.tar.gz")
    _, ok := lsp.FileExt("/x.y/Makefile")
    testkit.Check(t, "fileExt", e1+" "+fmt.Sprint(ok), "gz false")
    c, _ := lsp.ReadConf("fake", "tests/config/lsp/fake.json")
    g, _ := utils.JsonGet(c.Settings, "fake.greeting")
    testkit.Check(t, "lsp conf", fmt.Sprint(c.Command[0], " ", c.Exts["fake"], " ", c.Langid, " ", g), "fakelsp.py true fake hello")
    // diagnostics from the server's form (UTF-16) to columns
    s := &lsp.Server{Conf: c, Enc: "utf-16"}
    d := testkit.Jdec(t, `{"range": {"start": {"line": 0, "character": 6}, "end": {"line": 0, "character": 7}},
		"severity": 2, "message": "tick", "source": "t"}`)
    v.Fd.Diags = lsp.Diags(s, v.Fd, utils.JArr{d})
    dg := v.Fd.Diags[0]
    testkit.Check(t, "lsp diagnostic", fmt.Sprintf("%d:%d-%d %s", dg.Line, dg.Col, dg.Ecol, dg.Text), "1:7-8 t: tick")
    pt, pa, _ := lsp.Mark(v, 1)
    testkit.Check(t, "lsp mark", pt+" "+pa, "W DIAGWARNING")
    _, _, ok = lsp.Mark(v, 2)
    testkit.Check(t, "lsp no mark", ok, false)
    // QUERY and EXTRACT /DIAGNOSTICS/: what the marks say
    v.Cur = 1
    testkit.Check(t, "QUERY DIAGNOSTICS (current line)", testkit.Q(v, "diag"), "DIAGNOSTICS 1 7 W t: tick")
    testkit.Check(t, "QUERY DIAGNOSTICS 2", testkit.Q(v, "diagnostics 2"), "DIAGNOSTICS (none)")
    testkit.Check(t, "QUERY DIAGNOSTICS *", testkit.Q(v, "diag *"), "DIAGNOSTICS 1 7 W t: tick")
    v.Msgs = nil
    editor.Command(v, "extract /diagnostics 1/", false, "")
    testkit.Check(t, "EXTRACT /DIAGNOSTICS/", strings.Join(v.Msgs, " "), "diagnostics.0=1 diagnostics.1=1 7 W t: tick")
    v.Msgs = nil
    editor.Command(v, "extract /diagnostics 2/", false, "")
    testkit.Check(t, "EXTRACT /DIAGNOSTICS/: none", strings.Join(v.Msgs, " "), "diagnostics.0=0")
    r := lsp.Runs(v, 1, 1, 20)
    testkit.Check(t, "lsp runs", fmt.Sprintf("%d,%d", r[0].Off, r[0].N), "7,1")
    v.Cur = 1
    v.Msgs = nil
    lsp.LineMsgs(v)
    testkit.Check(t, "lsp current line message", v.Msgs[0], "W t: tick")
    _, ok = lsp.GotoDiag(v, 1)
    testkit.Check(t, "LSP NEXT with none after", testkit.LastMsg(v, ok), "No more diagnostics")
    v.Cur = 3
    lsp.GotoDiag(v, -1)
    testkit.Check(t, "LSP PREV", fmt.Sprint(v.Cur, v.Colptr), "1 7")
    // semantic tokens: classes, and an answer put on the lines
    mods := utils.JArr{"declaration", "definition"}
    for _, x := range []struct {
        typ  string
        bits int
        want string
    }{{"parameter", 0, "PARAM"}, {"function", 2, "FUNCTION"}, {"function", 0, "CALL"}, {"method", 1, "FUNCTION"},
        {"struct", 0, "TYPE"}, {"enumMember", 0, "ENUMMEMBER"}, {"keyword", 0, "none"}} {
        cls, ok := lsp.SemClass(x.typ, x.bits, mods)
        if !ok {
            cls = "none"
        }
        testkit.Check(t, fmt.Sprintf("lspSemClass %s %d", x.typ, x.bits), cls, x.want)
    }
    s.Caps = lsp.JObj(testkit.Jdec(t, `{"semanticTokensProvider": {"legend": {"tokenTypes": ["parameter", "function", "keyword"],
		"tokenModifiers": ["declaration"]}, "full": true}}`))
    v.Fd.LspVer = 4
    v.Fd.SemReq = &editor.SemReq{Id: 7, Ver: 4}
    v.Fd.Lines[2].Sem = []editor.Run{{Off: 1, N: 1, Attr: "STALE"}}
    // line 1 (café ✓ x): x at character 7 (UTF-16); line 3: a function
    // at 2 (after the emoji), a keyword (left to the grammar) at 0
    x := utils.JObj{"result": utils.JObj{"data": utils.JArr{0, 7, 1, 0, 0, 2, 2, 1, 1, 1, 0, 1, 1, 2, 0}}}
    lsp.SemResult(s, v.Fd, x)
    sem := func(l int) string {
        if v.Fd.Lines[l-1].Sem == nil {
            return "none"
        }
        r := v.Fd.Lines[l-1].Sem
        return fmt.Sprint(r[0].Off, " ", r[0].N, " ", r[0].Attr, " ", len(r))
    }
    testkit.Check(t, "semantic tokens line 1", sem(1), "8 1 PARAM 1")
    testkit.Check(t, "semantic tokens line 2 none", sem(2), "none")
    testkit.Check(t, "semantic tokens line 3", sem(3), "2 1 FUNCTION 1")
    testkit.Check(t, "the request is done", v.Fd.SemReq == nil, true)
    // an answer for text that has changed since is dropped
    v.Fd.SemReq = &editor.SemReq{Id: 8, Ver: 3}
    v.Fd.Lines[2].Sem = []editor.Run{{Off: 1, N: 1, Attr: "KEPT"}}
    lsp.SemResult(s, v.Fd, x)
    testkit.Check(t, "a stale answer is dropped", v.Fd.Lines[2].Sem[0].Attr, "KEPT")
    v.Fd.Lines[0].Sem = nil
    editor.LineChanged(v, 3)
    testkit.Check(t, "a changed line loses its tokens", v.Fd.Lines[2].Sem == nil, true)
    // inactive regions: whole lines, a range ending at a line's start
    // leaves that line out; not while there are changes not sent
    v.Fd.LspDirty = false
    lsp.Inactive(s, v.Fd, utils.JArr{testkit.Jdec(t, `{"start": {"line": 1, "character": 0}, "end": {"line": 2, "character": 0}}`)})
    inact := func() string {
        return fmt.Sprint(v.Fd.Lines[0].Inact, v.Fd.Lines[1].Inact, v.Fd.Lines[2].Inact)
    }
    testkit.Check(t, "inactive lines", inact(), "false true false")
    v.Fd.LspDirty = true
    lsp.Inactive(s, v.Fd, utils.JArr{})
    testkit.Check(t, "inactive kept while changes are unsent", v.Fd.Lines[1].Inact, true)
    v.Fd.LspDirty = false
    // occurrences: their columns (UTF-16 on line 1) and kinds
    x = utils.JObj{"result": testkit.Jdec(t, `[{"range": {"start": {"line": 0, "character": 7}, "end": {"line": 0, "character": 8}}, "kind": 3},
		{"range": {"start": {"line": 1, "character": 0}, "end": {"line": 1, "character": 1}}}]`)}
    lsp.OccResult(s, v.Fd, v.Fd.LspVer, x)
    o := v.Fd.Occs
    testkit.Check(t, "occurrences", fmt.Sprintf("%d,%d-%d %d %d", o[0][0], o[0][1], o[0][2], o[0][3], o[1][3]), "1,8-9 3 1")
    testkit.Check(t, "occurrence runs", len(lsp.OccRuns(v, 1, 1, 20)) > 0, true)
    testkit.Check(t, "no occurrence runs elsewhere", len(lsp.OccRuns(v, 3, 1, 20)), 0)
    v.Fd.Occs = nil
    lsp.OccResult(s, v.Fd, v.Fd.LspVer-1, x)
    testkit.Check(t, "occurrences for old text are dropped", len(v.Fd.Occs), 0)
    // incremental sync: the lines that differ from what the server has
    s.Caps = lsp.JObj(testkit.Jdec(t, `{"textDocumentSync": {"change": 2}}`))
    v = testkit.Aview(t, []string{"a", "b", "c", "d"})
    lsp.Snapshot(v)
    ch := func() string { cs, ok := lsp.Changes(s, v); return syncImage(cs, ok) }
    testkit.Check(t, "sync: nothing changed", ch(), "none")
    editor.ReplaceLine(v, 2, "B")
    testkit.Check(t, "sync: a line replaced", ch(), "1-2 B\n")
    editor.InsertLines(v, 0, []string{"top"}, nil)
    testkit.Check(t, "sync: a line at the top", ch(), "0-0 top\n")
    editor.DeleteLines(v, 5, 1)
    testkit.Check(t, "sync: the last line deleted", ch(), "4-5 ")
    editor.ReplaceLine(v, 1, "TOP")
    editor.ReplaceLine(v, 4, "C")
    testkit.Check(t, "sync: both ends", ch(), "0-4 TOP\na\nB\nC\n")
    editor.ReplaceLine(v, 2, "x")
    editor.ReplaceLine(v, 2, "a")
    testkit.Check(t, "sync: changed and back", ch(), "none")
    v = testkit.Aview(t, []string{"a", "a"})
    lsp.Snapshot(v)
    editor.InsertLines(v, 1, []string{"a"}, nil)
    testkit.Check(t, "sync: the same lines", ch(), "2-2 a\n")
    v.Fd.Tabsin = 4 // (8 to begin with)
    testkit.Check(t, "sync: TABSIN changed: all of it", ch(), "all a\na\na\n")
    s.Caps = lsp.JObj(testkit.Jdec(t, `{"textDocumentSync": 1}`))
    editor.ReplaceLine(v, 1, "z")
    testkit.Check(t, "sync: whole text only", ch(), "all z\na\na\n")
}

// The journal: changes written as they are made, put back by JOURNAL
// RECOVER after a session that did not end, deleted on save.  (The Icon
// version's tests of telling whose a process is have no counterpart: the
// Go version locks a journal while it is in use.)
func TestJournal(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    // symbolic links: to a directory (a configuration directory may be
    // one), and to a file (its own time and size are what TIMECHECK needs)
    os.Mkdir(d+"/real", 0o755)
    os.Symlink("real", d+"/link")
    testkit.WriteFile(t, d+"/f0", "twelve bytes")
    os.Symlink("f0", d+"/f0link")
    testkit.Check(t, "a link to a directory is one", config.IsDir(d+"/link"), true)
    testkit.Check(t, "a file is not a directory", config.IsDir(d+"/f0"), false)
    st, _ := editor.ReadFileStat(d + "/f0link")
    testkit.Check(t, "fileStat follows a link", st.Size, 12)
    name := d + "/f.txt"
    testkit.WriteFile(t, name, "one\ntwo\n\tthree\nfour\n")
    v := editor.LoadFile(name, false)
    testkit.Step(v, func() {
        editor.ReplaceLine(v, 2, "TWO")
        editor.InsertLines(v, 3, []string{"new A", "new\tB"}, nil)
        editor.DeleteLines(v, 1, 1)
    })
    editor.JournalFlush(v)
    _, err := os.Stat(v.Fd.Journal.Path)
    testkit.Check(t, "journal written", err == nil, true)
    l := strings.Join(editor.LineTexts(v, 1, v.Nl()), "|")
    // (the editor is gone without saving: the file is read again)
    if v.Fd.Journal.File != nil {
        v.Fd.Journal.File.Close()
    }
    w := editor.LoadFile(name, false)
    testkit.Check(t, "a left journal is found", testkit.HasMsg(w.Msgs, "JOURNAL RECOVER"), true)
    testkit.Check(t, "JOURNAL RECOVER", testkit.CmdOK(w, "journal recover", func() string { return strings.Join(editor.LineTexts(w, 1, w.Nl()), "|") }), l)
    testkit.Check(t, "... once", testkit.CmdOK(w, "journal recover", func() string { return "again" }), "Nothing to recover")
    // changes made while it was OFF: a new journal starts with all lines
    editor.Command(w, "journal off", false, "")
    editor.ReplaceLine(w, 1, "first")
    editor.Command(w, "journal on", false, "")
    editor.ReplaceLine(w, 2, "second")
    editor.JournalFlush(w)
    if w.Fd.Journal.File != nil {
        w.Fd.Journal.File.Close()
    }
    v = editor.LoadFile(name, false)
    editor.Command(v, "journal recover", false, "")
    testkit.Check(t, "after a gap: all the lines", strings.Join(editor.LineTexts(v, 1, 2), "|"), "first|second")
    editor.Command(v, "ssave", false, "")
    _, err = os.Stat(v.Fd.Journal.Path)
    testkit.Check(t, "saving deletes the journal", err != nil, true)
    v = editor.LoadFile(name, false)
    testkit.Check(t, "no journal: nothing to recover", testkit.CmdOK(v, "journal recover", func() string { return "?" }), "Nothing to recover")
    // JOURNAL DISCARD
    editor.ReplaceLine(v, 1, "lost")
    editor.JournalFlush(v)
    if v.Fd.Journal.File != nil {
        v.Fd.Journal.File.Close()
    }
    w = editor.LoadFile(name, false)
    testkit.Check(t, "JOURNAL DISCARD", testkit.CmdOK(w, "journal discard", func() string { return w.Lt(1) }), "first")
}

// A TextEdit with a range a server got wrong -- a line before the first,
// an end before its start -- is kept to the file: no run-time error.
func TestLspApplyEditBadRange(t *testing.T) {
    testkit.Ut(t)
    for _, r := range []string{
        `{"start":{"line":-3,"character":0},"end":{"line":0,"character":1}}`,
        `{"start":{"line":2,"character":0},"end":{"line":0,"character":0}}`,
    } {
        v := testkit.Aview(t, []string{"one", "two", "three"})
        e, _ := utils.JsonDecode(`{"range":` + r + `,"newText":"X"}`)
        lsp.ApplyEdit(v, e, "utf-16")
        testkit.Check(t, r+": still lines", v.Nl() >= 1, true)
    }
}

// A definition answer's places: a Location alone, Locations, or
// LocationLinks, each place once; which one a position is in.
func TestLspLocations(t *testing.T) {
    testkit.Ut(t)
    dec := func(s string) interface{} {
        r, ok := utils.JsonDecode(s)
        if !ok {
            t.Fatalf("bad JSON %s", s)
        }
        return r
    }
    rg := func(l, a, b int) string {
        return fmt.Sprintf(`{"start":{"line":%d,"character":%d},"end":{"line":%d,"character":%d}}`, l, a, l, b)
    }
    one := lsp.Locations(dec(`{"uri":"file:///a.c","range":` + rg(4, 2, 5) + `}`))
    testkit.Check(t, "a Location alone", len(one), 1)
    testkit.Check(t, "null", len(lsp.Locations(nil)), 0)
    links := lsp.Locations(dec(`[{"targetUri":"file:///a.h","targetSelectionRange":` + rg(1, 4, 7) +
        `},{"targetUri":"file:///a.c","targetSelectionRange":` + rg(9, 0, 3) +
        `},{"targetUri":"file:///a.h","targetSelectionRange":` + rg(1, 4, 7) + `}]`))
    testkit.Check(t, "links, each once", len(links), 2)
    testkit.Check(t, "second's file", links[1].Uri, "file:///a.c")
    v := testkit.Aview(t, []string{"x"})
    v.Fd.LspURI = "file:///a.c"
    testkit.Check(t, "on the second", lsp.LocAt(v, links, 9, 2), 1)
    testkit.Check(t, "at its end", lsp.LocAt(v, links, 9, 3), 1)
    testkit.Check(t, "past it", lsp.LocAt(v, links, 9, 4), -1)
    testkit.Check(t, "another file's place", lsp.LocAt(v, links, 1, 5), -1)
}

// "The cursor" for an LSP command: where the cursor was in the text when
// the key was pressed; the current line and column pointer if it was on
// the command line (no place noted).
func TestLspAt(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"one", "two", "three"})
    v.Cur, v.Colptr = 2, 3
    l, c := lsp.LspAt(v)
    testkit.Check(t, "on the command line", fmt.Sprint(l, ",", c), "2,3")
    v.Aidpos = []int{3, 4}
    l, c = lsp.LspAt(v)
    testkit.Check(t, "in the text", fmt.Sprint(l, ",", c), "3,4")
    v.Aidpos = []int{3, 0}
    l, c = lsp.LspAt(v)
    testkit.Check(t, "prefix area: the column pointer", fmt.Sprint(l, ",", c), "3,3")
}
