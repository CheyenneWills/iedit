package main

import (
    "fmt"
    "os"
    "strings"
    "syscall"
    "testing"
    "time"
)

// spellView is a view of lines, with the fake speller (tests/fakespell.py).
func spellView(t *testing.T, lines []string) *View {
    t.Helper()
    ut(t)
    wd, _ := os.Getwd()
    t.Setenv("IEDIT_SPELLER", wd+"/tests/fakespell.py")
    t.Cleanup(spellShutdown)
    return aview(t, lines)
}

func swords(v *View, l int) string {
    var s []string
    for _, w := range spellWords(v, l) {
        s = append(s, fmt.Sprintf("%s@%d", w.w, w.col))
    }
    return strings.Join(s, " ")
}

// Which words are checked: letters, ' inside; not upper or mixed case,
// next to a digit, one letter, or in a path, address or file name.
func TestSpellWords(t *testing.T) {
    v := spellView(t, []string{
        "Hello wrold, see src/main.c and README.md or a@b.c; XEDIT camelCase utf8 x don't 'quoted' e.g. x_y",
        "",
    })
    v.ln(2).text = fromUTF8Or(v, "café crème") // (as the editor holds it)
    v.spell = "ON"
    check(t, "the words", swords(v, 1), "Hello@1 wrold@7 see@14 and@29 or@43 don't@76 quoted@83")
    check(t, "characters other than ASCII", swords(v, 2), "café@1 crème@6")
}

// SET SPELL ON: the classes the grammar's spell line lists, else COMMENT
// and STRING; a file of no language throughout; ALL everything; SET
// SPELLCLASS (a list) instead, and DEFAULT back; QUERY SPELLCLASS.
func TestSpellClasses(t *testing.T) {
    v := spellView(t, []string{`int teh = 1; /* teh comment */ x = "teh string";`})
    v.spell = "ON"
    check(t, "no language: all", swords(v, 1), "int@1 teh@5 teh@17 comment@21 teh@37 string@41")
    bc(v, "set syntax c")
    v.fd.synFrom = 1
    check(t, "C: comments and strings", swords(v, 1), "teh@17 comment@21 teh@37 string@41")
    check(t, "QUERY SPELLCLASS", q(v, "spellclass"), "SPELLCLASS C COMMENT STRING (DEFAULT)")
    bc(v, "set spellclass c comment")
    check(t, "SET SPELLCLASS C COMMENT", swords(v, 1), "teh@17 comment@21")
    check(t, "... QUERY", q(v, "spellclass"), "SPELLCLASS C COMMENT (SET)")
    bc(v, "set spellclass c comment string type")
    check(t, "a list of classes", q(v, "spellclass c"), "SPELLCLASS C COMMENT STRING TYPE (SET)")
    check(t, "... int is a TYPE in C", swords(v, 1), "int@1 teh@17 comment@21 teh@37 string@41")
    bc(v, "set spellclass c default")
    check(t, "DEFAULT: the grammar's again", swords(v, 1), "teh@17 comment@21 teh@37 string@41")
    v.spell = "ALL"
    check(t, "ALL: every word", swords(v, 1), "int@1 teh@5 teh@17 comment@21 teh@37 string@41")
    v.spell = "ON"
    check(t, "SET SPELLCLASS of no such syntax", bc(v, "set spellclass nosuch comment"), "ERROR No such syntax: nosuch")

    m := spellView(t, []string{"Some teh prose with `teh code` and <b>teh</b> html"})
    m.spell = "ON"
    bc(m, "set syntax markdown")
    m.fd.synFrom = 1
    check(t, "Markdown: its spell line (TEXT ...): not code or HTML", swords(m, 1), "Some@1 teh@6 prose@10 with@16 and@32 teh@39 html@47")
    check(t, "... QUERY", q(m, "spellclass"), "SPELLCLASS MARKDOWN TEXT COMMENT KEYWORD LABEL TYPE BUILTIN (GRAMMAR)")
}

// The speller: marked once it has answered; SPELL NEXT and PREV; IGNORE;
// ADD (saved in the personal dictionary); a word put in place of one;
// QUERY SPELL; a language it has no words for; no speller.
func TestSpellCheck(t *testing.T) {
    dict := t.TempDir() + "/dict"
    t.Setenv("FAKESPELL_DICT", dict)
    v := spellView(t, []string{"a good line", "teh wrold is here", "and more", "recieve it"})
    bc(v, "set spell on")
    check(t, "SET SPELL ON", msgOf(v), "")
    s, _, _ := spellerFor("")
    s.await([]string{"teh", "wrold", "good"}, time.Now().Add(SPELL_WAIT))
    runs := spellRuns(v, 2, 1, 40)
    check(t, "two words marked", fmt.Sprint(len(runs), " ", runs[0].off, " ", runs[0].n, " ", runs[1].off, " ", runs[1].n), "2 1 3 5 5")
    check(t, "none on a good line", len(spellRuns(v, 1, 1, 40)), 0)
    check(t, "QUERY SPELL", q(v, "spell"), "SPELL ON * fakespell.py")

    v.cur = 1
    bc(v, "spell next", 1, 1)
    check(t, "SPELL NEXT", fmt.Sprint(v.cur, " ", v.cursor != nil), "2 true")
    bc(v, "spell next", 2, 1)
    check(t, "SPELL NEXT again: the next word on the line", fmt.Sprint(v.cur, " ", v.cursor.off), "2 5")
    bc(v, "spell next", 2, 5)
    check(t, "... then the next line with one", v.cur, 4)
    check(t, "... and none after", bc(v, "spell next", 4, 1), "ERROR No more words spelled wrongly")
    bc(v, "spell prev", 4, 1)
    check(t, "SPELL PREV", fmt.Sprint(v.cur, " ", v.cursor.off), "2 5")

    bc(v, "spell ignore wrold")
    check(t, "SPELL IGNORE", len(spellRuns(v, 2, 1, 40)), 1)
    bc(v, "spell add", 4, 2)
    check(t, "SPELL ADD: the word at the cursor", msgOf(v), "'recieve' is added to your dictionary")
    check(t, "... not marked", len(spellRuns(v, 4, 1, 40)), 0)
    s.await([]string{"zebra"}, time.Now().Add(SPELL_WAIT)) // (answered after the ADD, in turn)
    b, _ := os.ReadFile(dict)
    check(t, "... saved in the personal dictionary", string(b), "recieve\n")

    v.cur = 2
    alt := v.fd.alt
    w := spellWords(v, 2)[0]
    beginStep(v)
    spellReplace(v, 2, w, "the")
    endStep(v)
    check(t, "a suggestion put in its place", fmt.Sprint(v.lt(2), " ", v.fd.alt-alt), "the wrold is here 1")

    _, ok := command(v, "set spell on xx", false, "")
    check(t, "a language it has no words for", fmt.Sprint(ok, " ", msgOf(v)),
        `false SPELL: Error: No word lists can be found for the language "xx".`)
    check(t, "... SPELL stays as it was", q(v, "spell"), "SPELL ON * fakespell.py")
    t.Setenv("IEDIT_SPELLER", "/nonexistent/speller")
    _, ok = command(v, "set spell on yy", false, "")
    check(t, "no speller", fmt.Sprint(ok, " ", msgOf(v)), "false SPELL: the spelling program could not be started: /nonexistent/speller")
    bc(v, "set spell off")
    check(t, "SET SPELL OFF", fmt.Sprint(q(v, "spell"), " ", len(spellRuns(v, 2, 1, 40))), "SPELL OFF * fakespell.py 0")
    check(t, "SPELL with SPELL OFF", bc(v, "spell next"), "ERROR SPELL is OFF (SET SPELL ON)")
}

// The editor ending: its spellers end too (none left running).
func TestSpellShutdown(t *testing.T) {
    v := spellView(t, []string{"x"})
    bc(v, "set spell on")
    s, _, ok := spellerFor("")
    if !ok {
        t.Fatal("no speller")
    }
    pid := s.cmd.Process.Pid
    spellShutdown()
    gone := false
    for i := 0; i < 200 && !gone; i++ {
        time.Sleep(10 * time.Millisecond)
        gone = syscall.Kill(pid, 0) != nil
    }
    check(t, "the speller has ended", gone, true)
}
