package spell_test

import (
    "fmt"
    "os"
    "strings"
    "syscall"
    "testing"
    "time"

    "iedit/internal/editor"
    "iedit/internal/spell"
    "iedit/internal/testkit"
)

// spellView is a view of lines, with the fake speller (tests/fakespell.py).
func spellView(t *testing.T, lines []string) *editor.View {
    t.Helper()
    testkit.Ut(t)
    wd, _ := os.Getwd()
    t.Setenv("IEDIT_SPELLER", wd+"/tests/fakespell.py")
    t.Cleanup(spell.Shutdown)
    return testkit.Aview(t, lines)
}

func swords(v *editor.View, l int) string {
    var s []string
    for _, w := range spell.Words(v, l) {
        s = append(s, fmt.Sprintf("%s@%d", w.W, w.Col))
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
    v.Ln(2).Text = editor.FromUTF8Or(v, "café crème") // (as the editor holds it)
    v.Spell = "ON"
    testkit.Check(t, "the words", swords(v, 1), "Hello@1 wrold@7 see@14 and@29 or@43 don't@76 quoted@83")
    testkit.Check(t, "characters other than ASCII", swords(v, 2), "café@1 crème@6")
}

// SET SPELL ON: the classes the grammar's spell line lists, else COMMENT
// and STRING; a file of no language throughout; ALL everything; SET
// SPELLCLASS (a list) instead, and DEFAULT back; QUERY SPELLCLASS.
func TestSpellClasses(t *testing.T) {
    v := spellView(t, []string{`int teh = 1; /* teh comment */ x = "teh string";`})
    v.Spell = "ON"
    testkit.Check(t, "no language: all", swords(v, 1), "int@1 teh@5 teh@17 comment@21 teh@37 string@41")
    testkit.Bc(v, "set syntax c")
    v.Fd.SynFrom = 1
    testkit.Check(t, "C: comments and strings", swords(v, 1), "teh@17 comment@21 teh@37 string@41")
    testkit.Check(t, "QUERY SPELLCLASS", testkit.Q(v, "spellclass"), "SPELLCLASS C COMMENT STRING (DEFAULT)")
    testkit.Bc(v, "set spellclass c comment")
    testkit.Check(t, "SET SPELLCLASS C COMMENT", swords(v, 1), "teh@17 comment@21")
    testkit.Check(t, "... QUERY", testkit.Q(v, "spellclass"), "SPELLCLASS C COMMENT (SET)")
    testkit.Bc(v, "set spellclass c comment string type")
    testkit.Check(t, "a list of classes", testkit.Q(v, "spellclass c"), "SPELLCLASS C COMMENT STRING TYPE (SET)")
    testkit.Check(t, "... int is a TYPE in C", swords(v, 1), "int@1 teh@17 comment@21 teh@37 string@41")
    testkit.Bc(v, "set spellclass c default")
    testkit.Check(t, "DEFAULT: the grammar's again", swords(v, 1), "teh@17 comment@21 teh@37 string@41")
    v.Spell = "ALL"
    testkit.Check(t, "ALL: every word", swords(v, 1), "int@1 teh@5 teh@17 comment@21 teh@37 string@41")
    v.Spell = "ON"
    testkit.Check(t, "SET SPELLCLASS of no such syntax", testkit.Bc(v, "set spellclass nosuch comment"), "ERROR No such syntax: nosuch")

    m := spellView(t, []string{"Some teh prose with `teh code` and <b>teh</b> html"})
    m.Spell = "ON"
    testkit.Bc(m, "set syntax markdown")
    m.Fd.SynFrom = 1
    testkit.Check(t, "Markdown: its spell line (TEXT ...): not code or HTML", swords(m, 1), "Some@1 teh@6 prose@10 with@16 and@32 teh@39 html@47")
    testkit.Check(t, "... QUERY", testkit.Q(m, "spellclass"), "SPELLCLASS MARKDOWN TEXT COMMENT KEYWORD LABEL TYPE BUILTIN (GRAMMAR)")
}

// The speller: marked once it has answered; SPELL NEXT and PREV; IGNORE;
// ADD (saved in the personal dictionary); a word put in place of one;
// QUERY SPELL; a language it has no words for; no speller.
func TestSpellCheck(t *testing.T) {
    dict := t.TempDir() + "/dict"
    t.Setenv("FAKESPELL_DICT", dict)
    v := spellView(t, []string{"a good line", "teh wrold is here", "and more", "recieve it"})
    testkit.Bc(v, "set spell on")
    testkit.Check(t, "SET SPELL ON", testkit.MsgOf(v), "")
    s, _, _ := spell.SpellerFor("")
    s.Await([]string{"teh", "wrold", "good"}, time.Now().Add(spell.SPELL_WAIT))
    runs := spell.Runs(v, 2, 1, 40)
    testkit.Check(t, "two words marked", fmt.Sprint(len(runs), " ", runs[0].Off, " ", runs[0].N, " ", runs[1].Off, " ", runs[1].N), "2 1 3 5 5")
    testkit.Check(t, "none on a good line", len(spell.Runs(v, 1, 1, 40)), 0)
    testkit.Check(t, "QUERY SPELL", testkit.Q(v, "spell"), "SPELL ON * fakespell.py")

    v.Cur = 1
    testkit.Bc(v, "spell next", 1, 1)
    testkit.Check(t, "SPELL NEXT", fmt.Sprint(v.Cur, " ", v.Cursor != nil), "2 true")
    testkit.Bc(v, "spell next", 2, 1)
    testkit.Check(t, "SPELL NEXT again: the next word on the line", fmt.Sprint(v.Cur, " ", v.Cursor.Off), "2 5")
    testkit.Bc(v, "spell next", 2, 5)
    testkit.Check(t, "... then the next line with one", v.Cur, 4)
    testkit.Check(t, "... and none after", testkit.Bc(v, "spell next", 4, 1), "ERROR No more words spelled wrongly")
    testkit.Bc(v, "spell prev", 4, 1)
    testkit.Check(t, "SPELL PREV", fmt.Sprint(v.Cur, " ", v.Cursor.Off), "2 5")

    testkit.Bc(v, "spell ignore wrold")
    testkit.Check(t, "SPELL IGNORE", len(spell.Runs(v, 2, 1, 40)), 1)
    testkit.Bc(v, "spell add", 4, 2)
    testkit.Check(t, "SPELL ADD: the word at the cursor", testkit.MsgOf(v), "'recieve' is added to your dictionary")
    testkit.Check(t, "... not marked", len(spell.Runs(v, 4, 1, 40)), 0)
    s.Await([]string{"zebra"}, time.Now().Add(spell.SPELL_WAIT)) // (answered after the ADD, in turn)
    b, _ := os.ReadFile(dict)
    testkit.Check(t, "... saved in the personal dictionary", string(b), "recieve\n")

    v.Cur = 2
    alt := v.Fd.Alt
    w := spell.Words(v, 2)[0]
    editor.BeginStep(v)
    spell.Replace(v, 2, w, "the")
    editor.EndStep(v)
    testkit.Check(t, "a suggestion put in its place", fmt.Sprint(v.Lt(2), " ", v.Fd.Alt-alt), "the wrold is here 1")

    _, ok := editor.Command(v, "set spell on xx", false, "")
    testkit.Check(t, "a language it has no words for", fmt.Sprint(ok, " ", testkit.MsgOf(v)),
        `false SPELL: Error: No word lists can be found for the language "xx".`)
    testkit.Check(t, "... SPELL stays as it was", testkit.Q(v, "spell"), "SPELL ON * fakespell.py")
    t.Setenv("IEDIT_SPELLER", "/nonexistent/speller")
    _, ok = editor.Command(v, "set spell on yy", false, "")
    testkit.Check(t, "no speller", fmt.Sprint(ok, " ", testkit.MsgOf(v)), "false SPELL: the spelling program could not be started: /nonexistent/speller")
    testkit.Bc(v, "set spell off")
    testkit.Check(t, "SET SPELL OFF", fmt.Sprint(testkit.Q(v, "spell"), " ", len(spell.Runs(v, 2, 1, 40))), "SPELL OFF * fakespell.py 0")
    testkit.Check(t, "SPELL with SPELL OFF", testkit.Bc(v, "spell next"), "ERROR SPELL is OFF (SET SPELL ON)")
}

// The editor ending: its spellers end too (none left running).
func TestSpellShutdown(t *testing.T) {
    v := spellView(t, []string{"x"})
    testkit.Bc(v, "set spell on")
    s, _, ok := spell.SpellerFor("")
    if !ok {
        t.Fatal("no speller")
    }
    pid := s.Cmd.Process.Pid
    spell.Shutdown()
    gone := false
    for i := 0; i < 200 && !gone; i++ {
        time.Sleep(10 * time.Millisecond)
        gone = syscall.Kill(pid, 0) != nil
    }
    testkit.Check(t, "the speller has ended", gone, true)
}
