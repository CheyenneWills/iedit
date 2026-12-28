package main

// Unit tests of the language server client (positions, configurations,
// diagnostics, semantic tokens, inactive regions, occurrences, changes
// sent) and of the journal -- ported from the Icon version's
// unit tests.

import (
    "fmt"
    "os"
    "strings"
    "testing"
)

func jdec(t *testing.T, s string) interface{} {
    t.Helper()
    x, ok := jsonDecode(s)
    if !ok {
        t.Fatalf("bad JSON: %s", s)
    }
    return x
}

// syncImage is a didChange's contentChanges as "first-last text" (lines
// from 0), or "all text" for the whole text; "none" if nothing is sent.
func syncImage(cs JArr, ok bool) string {
    if !ok || len(cs) == 0 {
        return "none"
    }
    c := jObj(cs[0])
    text, _ := jStr(c["text"])
    if c["range"] == nil {
        return "all " + text
    }
    a, _ := jInt(jGet(c, "range", "start", "line"))
    b, _ := jInt(jGet(c, "range", "end", "line"))
    return fmt.Sprintf("%d-%d %s", a, b, text)
}

func TestLsp(t *testing.T) {
    ut(t)
    v := aview(t, []string{"caf\xc3\xa9 \xe2\x9c\x93 x", "a\tb", "\xf0\x9f\x98\x80z"})
    for i := range v.fd.lines {
        v.fd.lines[i].text, _ = fromUTF8(v, v.fd.lines[i].text)
    }
    col := func(l, ch int, enc string) int { c, _ := lspCol(v, l, ch, enc); return c }
    // columns: c a f é _ ✓ _ x -> 8 columns; é is 2 UTF-8 bytes, ✓ 3
    check(t, "lspChar utf-8", lspChar(v, 1, 8, "utf-8"), 10)
    check(t, "lspChar utf-16", lspChar(v, 1, 8, "utf-16"), 7)
    check(t, "lspChar past the end", lspChar(v, 1, 11, "utf-16"), 10)
    check(t, "lspCol utf-8", col(1, 10, "utf-8"), 8)
    check(t, "lspCol utf-16", col(1, 7, "utf-16"), 8)
    check(t, "lspCol past the end", col(1, 9, "utf-16"), 10)
    check(t, "lspChar: an emoji is 2 in UTF-16", lspChar(v, 3, 2, "utf-16"), 2)
    check(t, "lspCol: after an emoji", col(3, 2, "utf-16"), 2)
    // with TABSIN the tab's fillers are not characters
    v.fd.tabsin = 8
    v.fd.lines[1].text = tabExpand(v, "a\tb")
    check(t, "lspChar with TABSIN", lspChar(v, 2, 9, "utf-16"), 2)
    check(t, "lspCol with TABSIN", col(2, 2, "utf-16"), 9)
    v.fd.tabsin = 0
    check(t, "lspURI", lspURI("/a b/c%d.e"), "file:///a%20b/c%25d.e")
    p, _ := uriPath("file:///a%20b/c%25d.e")
    check(t, "uriPath", p, "/a b/c%d.e")
    e1, _ := fileExt("/x.y/z.tar.gz")
    _, ok := fileExt("/x.y/Makefile")
    check(t, "fileExt", e1+" "+fmt.Sprint(ok), "gz false")
    c, _ := lspReadConf("fake", "tests/config/lsp/fake.json")
    g, _ := jsonGet(c.settings, "fake.greeting")
    check(t, "lsp conf", fmt.Sprint(c.command[0], " ", c.exts["fake"], " ", c.langid, " ", g), "fakelsp.py true fake hello")
    // diagnostics from the server's form (UTF-16) to columns
    s := &LspSrv{conf: c, enc: "utf-16"}
    d := jdec(t, `{"range": {"start": {"line": 0, "character": 6}, "end": {"line": 0, "character": 7}},
		"severity": 2, "message": "tick", "source": "t"}`)
    v.fd.diags = lspDiags(s, v.fd, JArr{d})
    dg := v.fd.diags[0]
    check(t, "lsp diagnostic", fmt.Sprintf("%d:%d-%d %s", dg.line, dg.col, dg.ecol, dg.text), "1:7-8 t: tick")
    pt, pa, _ := lspMark(v, 1)
    check(t, "lsp mark", pt+" "+pa, "W DIAGWARNING")
    _, _, ok = lspMark(v, 2)
    check(t, "lsp no mark", ok, false)
    // QUERY and EXTRACT /DIAGNOSTICS/: what the marks say
    v.cur = 1
    check(t, "QUERY DIAGNOSTICS (current line)", q(v, "diag"), "DIAGNOSTICS 1 7 W t: tick")
    check(t, "QUERY DIAGNOSTICS 2", q(v, "diagnostics 2"), "DIAGNOSTICS (none)")
    check(t, "QUERY DIAGNOSTICS *", q(v, "diag *"), "DIAGNOSTICS 1 7 W t: tick")
    v.msgs = nil
    command(v, "extract /diagnostics 1/", false, "")
    check(t, "EXTRACT /DIAGNOSTICS/", strings.Join(v.msgs, " "), "diagnostics.0=1 diagnostics.1=1 7 W t: tick")
    v.msgs = nil
    command(v, "extract /diagnostics 2/", false, "")
    check(t, "EXTRACT /DIAGNOSTICS/: none", strings.Join(v.msgs, " "), "diagnostics.0=0")
    r := lspRuns(v, 1, 1, 20)
    check(t, "lsp runs", fmt.Sprintf("%d,%d", r[0].off, r[0].n), "7,1")
    v.cur = 1
    v.msgs = nil
    lspLineMsgs(v)
    check(t, "lsp current line message", v.msgs[0], "W t: tick")
    _, ok = lspGotoDiag(v, 1)
    check(t, "LSP NEXT with none after", lastMsg(v, ok), "No more diagnostics")
    v.cur = 3
    lspGotoDiag(v, -1)
    check(t, "LSP PREV", fmt.Sprint(v.cur, v.colptr), "1 7")
    // semantic tokens: classes, and an answer put on the lines
    mods := JArr{"declaration", "definition"}
    for _, x := range []struct {
        typ  string
        bits int
        want string
    }{{"parameter", 0, "PARAM"}, {"function", 2, "FUNCTION"}, {"function", 0, "CALL"}, {"method", 1, "FUNCTION"},
        {"struct", 0, "TYPE"}, {"enumMember", 0, "ENUMMEMBER"}, {"keyword", 0, "none"}} {
        cls, ok := lspSemClass(x.typ, x.bits, mods)
        if !ok {
            cls = "none"
        }
        check(t, fmt.Sprintf("lspSemClass %s %d", x.typ, x.bits), cls, x.want)
    }
    s.caps = jObj(jdec(t, `{"semanticTokensProvider": {"legend": {"tokenTypes": ["parameter", "function", "keyword"],
		"tokenModifiers": ["declaration"]}, "full": true}}`))
    v.fd.lspVer = 4
    v.fd.semReq = &SemReq{7, 4}
    v.fd.lines[2].sem = []Run{{1, 1, "STALE"}}
    // line 1 (café ✓ x): x at character 7 (UTF-16); line 3: a function
    // at 2 (after the emoji), a keyword (left to the grammar) at 0
    x := JObj{"result": JObj{"data": JArr{0, 7, 1, 0, 0, 2, 2, 1, 1, 1, 0, 1, 1, 2, 0}}}
    lspSemResult(s, v.fd, x)
    sem := func(l int) string {
        if v.fd.lines[l-1].sem == nil {
            return "none"
        }
        r := v.fd.lines[l-1].sem
        return fmt.Sprint(r[0].off, " ", r[0].n, " ", r[0].attr, " ", len(r))
    }
    check(t, "semantic tokens line 1", sem(1), "8 1 PARAM 1")
    check(t, "semantic tokens line 2 none", sem(2), "none")
    check(t, "semantic tokens line 3", sem(3), "2 1 FUNCTION 1")
    check(t, "the request is done", v.fd.semReq == nil, true)
    // an answer for text that has changed since is dropped
    v.fd.semReq = &SemReq{8, 3}
    v.fd.lines[2].sem = []Run{{1, 1, "KEPT"}}
    lspSemResult(s, v.fd, x)
    check(t, "a stale answer is dropped", v.fd.lines[2].sem[0].attr, "KEPT")
    v.fd.lines[0].sem = nil
    lineChanged(v, 3)
    check(t, "a changed line loses its tokens", v.fd.lines[2].sem == nil, true)
    // inactive regions: whole lines, a range ending at a line's start
    // leaves that line out; not while there are changes not sent
    v.fd.lspDirty = false
    lspInactive(s, v.fd, JArr{jdec(t, `{"start": {"line": 1, "character": 0}, "end": {"line": 2, "character": 0}}`)})
    inact := func() string {
        return fmt.Sprint(v.fd.lines[0].inact, v.fd.lines[1].inact, v.fd.lines[2].inact)
    }
    check(t, "inactive lines", inact(), "false true false")
    v.fd.lspDirty = true
    lspInactive(s, v.fd, JArr{})
    check(t, "inactive kept while changes are unsent", v.fd.lines[1].inact, true)
    v.fd.lspDirty = false
    // occurrences: their columns (UTF-16 on line 1) and kinds
    x = JObj{"result": jdec(t, `[{"range": {"start": {"line": 0, "character": 7}, "end": {"line": 0, "character": 8}}, "kind": 3},
		{"range": {"start": {"line": 1, "character": 0}, "end": {"line": 1, "character": 1}}}]`)}
    lspOccResult(s, v.fd, v.fd.lspVer, x)
    o := v.fd.occs
    check(t, "occurrences", fmt.Sprintf("%d,%d-%d %d %d", o[0][0], o[0][1], o[0][2], o[0][3], o[1][3]), "1,8-9 3 1")
    check(t, "occurrence runs", len(lspOccRuns(v, 1, 1, 20)) > 0, true)
    check(t, "no occurrence runs elsewhere", len(lspOccRuns(v, 3, 1, 20)), 0)
    v.fd.occs = nil
    lspOccResult(s, v.fd, v.fd.lspVer-1, x)
    check(t, "occurrences for old text are dropped", len(v.fd.occs), 0)
    // incremental sync: the lines that differ from what the server has
    s.caps = jObj(jdec(t, `{"textDocumentSync": {"change": 2}}`))
    v = aview(t, []string{"a", "b", "c", "d"})
    lspSnapshot(v)
    ch := func() string { cs, ok := lspChanges(s, v); return syncImage(cs, ok) }
    check(t, "sync: nothing changed", ch(), "none")
    replaceLine(v, 2, "B")
    check(t, "sync: a line replaced", ch(), "1-2 B\n")
    insertLines(v, 0, []string{"top"}, nil)
    check(t, "sync: a line at the top", ch(), "0-0 top\n")
    deleteLines(v, 5, 1)
    check(t, "sync: the last line deleted", ch(), "4-5 ")
    replaceLine(v, 1, "TOP")
    replaceLine(v, 4, "C")
    check(t, "sync: both ends", ch(), "0-4 TOP\na\nB\nC\n")
    replaceLine(v, 2, "x")
    replaceLine(v, 2, "a")
    check(t, "sync: changed and back", ch(), "none")
    v = aview(t, []string{"a", "a"})
    lspSnapshot(v)
    insertLines(v, 1, []string{"a"}, nil)
    check(t, "sync: the same lines", ch(), "2-2 a\n")
    v.fd.tabsin = 4 // (8 to begin with)
    check(t, "sync: TABSIN changed: all of it", ch(), "all a\na\na\n")
    s.caps = jObj(jdec(t, `{"textDocumentSync": 1}`))
    replaceLine(v, 1, "z")
    check(t, "sync: whole text only", ch(), "all z\na\na\n")
}

// The journal: changes written as they are made, put back by JOURNAL
// RECOVER after a session that did not end, deleted on save.  (The Icon
// version's tests of telling whose a process is have no counterpart: the
// Go version locks a journal while it is in use.)
func TestJournal(t *testing.T) {
    ut(t)
    d := t.TempDir()
    // symbolic links: to a directory (a configuration directory may be
    // one), and to a file (its own time and size are what TIMECHECK needs)
    os.Mkdir(d+"/real", 0o755)
    os.Symlink("real", d+"/link")
    writeFile(t, d+"/f0", "twelve bytes")
    os.Symlink("f0", d+"/f0link")
    check(t, "a link to a directory is one", isDir(d+"/link"), true)
    check(t, "a file is not a directory", isDir(d+"/f0"), false)
    st, _ := fileStat(d + "/f0link")
    check(t, "fileStat follows a link", st.size, 12)
    name := d + "/f.txt"
    writeFile(t, name, "one\ntwo\n\tthree\nfour\n")
    v := loadFile(name, false)
    step(v, func() {
        replaceLine(v, 2, "TWO")
        insertLines(v, 3, []string{"new A", "new\tB"}, nil)
        deleteLines(v, 1, 1)
    })
    journalFlush(v)
    _, err := os.Stat(v.fd.journal.path)
    check(t, "journal written", err == nil, true)
    l := strings.Join(lineTexts(v, 1, v.nl()), "|")
    // (the editor is gone without saving: the file is read again)
    if v.fd.journal.file != nil {
        v.fd.journal.file.Close()
    }
    w := loadFile(name, false)
    check(t, "a left journal is found", hasMsg(w.msgs, "JOURNAL RECOVER"), true)
    check(t, "JOURNAL RECOVER", cmdOK(w, "journal recover", func() string { return strings.Join(lineTexts(w, 1, w.nl()), "|") }), l)
    check(t, "... once", cmdOK(w, "journal recover", func() string { return "again" }), "Nothing to recover")
    // changes made while it was OFF: a new journal starts with all lines
    command(w, "journal off", false, "")
    replaceLine(w, 1, "first")
    command(w, "journal on", false, "")
    replaceLine(w, 2, "second")
    journalFlush(w)
    if w.fd.journal.file != nil {
        w.fd.journal.file.Close()
    }
    v = loadFile(name, false)
    command(v, "journal recover", false, "")
    check(t, "after a gap: all the lines", strings.Join(lineTexts(v, 1, 2), "|"), "first|second")
    command(v, "ssave", false, "")
    _, err = os.Stat(v.fd.journal.path)
    check(t, "saving deletes the journal", err != nil, true)
    v = loadFile(name, false)
    check(t, "no journal: nothing to recover", cmdOK(v, "journal recover", func() string { return "?" }), "Nothing to recover")
    // JOURNAL DISCARD
    replaceLine(v, 1, "lost")
    journalFlush(v)
    if v.fd.journal.file != nil {
        v.fd.journal.file.Close()
    }
    w = loadFile(name, false)
    check(t, "JOURNAL DISCARD", cmdOK(w, "journal discard", func() string { return w.lt(1) }), "first")
}
