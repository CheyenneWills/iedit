package commands_test

// Unit tests of grammar files (a user's own, mistakes in them,
// productions, lookahead, color and check rules, extend files) and of
// files only in memory -- ported from the Icon version's
// unit tests.

import (
    "fmt"
    "os"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// useSyntax makes the grammars those in d, then the shipped ones.
func useSyntax(t *testing.T, d string) {
    t.Helper()
    t.Setenv("IEDIT_SYNTAX", d+":syntax")
    syntax.Init()
    t.Cleanup(func() {
        os.Setenv("IEDIT_SYNTAX", "syntax")
        syntax.Init()
    })
}

func TestGrammarFiles(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    // a new language
    testkit.WriteFile(t, d+"/ini.syn", "# INI files\nsyntax INI\nextensions ini cfg\n"+
        "keywords BUILTIN true false yes no\nfold\n"+
        "set name = letters digits \"_.-\"\n"+
        "let ws = [span(blank)]\n"+
        "state INIT\n"+
        "   pos(1) ws any(\";#\") rem    => COMMENT\n"+
        "   \"[\" break(\"]\") \"]\"   => LABEL\n"+
        "   span(name) ws \"=\"           => KEYWORD\n"+
        "   span(digits)                 => NUMBER\n"+
        "   span(letters)                => keywords\n")
    // replaces the shipped C grammar
    testkit.WriteFile(t, d+"/myc.syn", "syntax C\nextensions c\nstate INIT\n   \"x\" => NUMBER\n")
    useSyntax(t, d)
    testkit.Check(t, "grammar files: no errors", strings.Join(syntax.Errors, " | "), "")
    testkit.Check(t, "a user's grammar", toks("INI", "[core]", ""), "LABEL:[core] -> INIT")
    testkit.Check(t, "INI key and folded keyword", toks("INI", "debug = TRUE ; no", ""), "KEYWORD:debug = BUILTIN:TRUE BUILTIN:no -> INIT")
    testkit.Check(t, "INI comment line (pos(1) with a let)", toks("INI", "  ; note", ""), "COMMENT:  ; note -> INIT")
    testkit.Check(t, "INI by extension", syntax.For("app.CFG", "", false).Name, "INI")
    testkit.Check(t, "by its whole name", syntax.For("src/Makefile", "", false).Name, "MAKE")
    testkit.Check(t, "a name in full wins over an abbreviation", syntax.Named("JAVA").Name, "JAVA")
    testkit.Check(t, "an abbreviation", syntax.Named("JAVAS").Name, "JAVASCRIPT")
    testkit.Check(t, "Rust raw string", toks("RUST", "r#\"a \"q\"\"#", ""), "STRING:r#\"a \"q\"\"# -> INIT")
    testkit.Check(t, "HTML tag over two lines", toks("HTML", "<a href=\"x\"", ""), "KEYWORD:<a TYPE:href STRING:\"x\" -> TAG")
    testkit.Check(t, "user's file replaces the shipped one", toks("C", "int x", ""), "NUMBER:x -> INIT")
    testkit.Check(t, "starts worked out from the rules", syntax.Named("C").Starts["INIT"] == utils.Cs("x"), true)
    testkit.Check(t, "starts: a pos(1) rule is not in them (it is tried at pos(1))", syntax.Named("INI").Starts["INIT"].Has(';'), false)
    v := testkit.Aview(t, []string{"x"})
    v.Fname = "t.ini"
    testkit.Check(t, "Q SYNTAX * lists them", strings.Contains(testkit.Q(v, "syntax *"), "INI ini cfg"), true)
    // mistakes are reported with the file and line
    testkit.WriteFile(t, d+"/bad.syn", "syntax BAD\nstate INIT\n   \"a\" =>\n   span(nosuch) => STRING\n"+
        "   \"b\" => STRING -> NOWHERE\n   \"unterminated => STRING\n   any(digits => NUMBER\n")
    os.Remove(d + "/myc.syn")
    v.Msgs = nil
    commands.SetSyntax(v, "reload")
    for _, m := range []string{"bad.syn:3: expected a class", "bad.syn:4: unknown set nosuch",
        "bad.syn:6: unterminated string", "bad.syn:7: unexpected \"=>\" in a set", "bad.syn:5: no state NOWHERE"} {
        testkit.Check(t, "errors: "+m, testkit.HasMsg(v.Msgs, m), true)
    }
    testkit.Check(t, "a bad file is left out", syntax.Named("BAD") == nil, true)
    testkit.Check(t, "RELOAD: the shipped C again", toks("C", "int x", ""), "TYPE:int -> INIT")
    // productions: used before they are defined, used inside themselves,
    // with parts captured into classes of their own
    testkit.WriteFile(t, d+"/prod.syn", "syntax PROD\nkeywords KEYWORD if def\nkeywords TYPE int\n"+
        "set idc = letters digits \"_\"\n"+
        "def ::= (\"def\" : KEYWORD) ws (ident : FUNCTION) [ws] bal\n"+
        "bal ::= \"(\" arbno(span(~\"()\") | bal) \")\"\n"+
        "ident ::= any(letters \"_\") [span(idc)]\n"+
        "ws ::= span(blank)\n"+
        "state INIT\n"+
        "   def => none\n"+
        "   bal => STRING\n"+
        "   (ident : keywords/CALL) [ws] \"(\" => none\n"+
        "   ident => keywords/TYPE\n"+
        "   lr => NUMBER\n"+
        "lr ::= lr \"+\" span(digits) | span(digits)\n")
    commands.SetSyntax(v, "reload")
    testkit.Check(t, "productions: no errors", testkit.HasMsg(syntax.Errors, "prod.syn"), false)
    deep := strings.Repeat("(", 30) + strings.Repeat(")", 30)
    for _, c := range [][3]string{
        {"production used before it is defined, capture", "def f(a(b)c)", "KEYWORD:def FUNCTION:f -> INIT"},
        {"a production inside itself (balanced brackets)", "(a(b(c))d) x", "STRING:(a(b(c))d) TYPE:x -> INIT"},
        {"... as deep as the text goes", "(((((((x)))))))", "STRING:(((((((x))))))) -> INIT"},
        {"... thirty deep", deep, "STRING:" + deep + " -> INIT"},
        {"left recursion stops (its other alternative matches)", "1+2", "NUMBER:1 NUMBER:2 -> INIT"},
        {"keywords/CLASS: a keyword keeps its class", "if (x) g (y)", "KEYWORD:if TYPE:x CALL:g TYPE:y -> INIT"},
        {"keywords/CLASS for a rule: not a keyword", "int zz", "TYPE:int TYPE:zz -> INIT"},
    } {
        testkit.Check(t, c[0], toks("PROD", c[1], ""), c[2])
    }
    // lookahead: &( ) where a pattern matches, ~( ) where it does not,
    // neither matching anything; a capture in &( ) counts
    testkit.WriteFile(t, d+"/look.syn", "syntax LOOK\nset idc = letters digits \"_\"\n"+
        "ident ::= any(letters \"_\") [span(idc)]\n"+
        "state INIT\n"+
        "   (ident : FUNCTION) &([span(blank)] \"(\") => none\n"+
        "   span(digits) ~(any(letters)) => NUMBER\n"+
        "   \"<\" &(ident : TYPE) => KEYWORD\n"+
        "   ident => LABEL\n"+
        "   \"(\" span(digits) => STRING\n")
    commands.SetSyntax(v, "reload")
    testkit.Check(t, "lookahead: no errors", testkit.HasMsg(syntax.Errors, "look.syn"), false)
    testkit.Check(t, "&( ): the ( is left for the next rule", toks("LOOK", "f (1 g", ""), "FUNCTION:f STRING:(1 LABEL:g -> INIT")
    testkit.Check(t, "~( ): digits not followed by a letter", toks("LOOK", "12 34x", ""), "NUMBER:12 LABEL:x -> INIT")
    testkit.Check(t, "a capture in &( ) counts", toks("LOOK", "<abc", ""), "KEYWORD:< TYPE:abc LABEL:abc -> INIT")
    testkit.WriteFile(t, d+"/prod.syn", "syntax PROD\nstate INIT\n   nosuch => STRING\n"+
        "a ::= \"a\"\na ::= \"b\"\n   (\"x\" : ) => none\n"+
        "color MINE green high\ncolor OTHER sparkly\n"+
        "   \"y\" => MINE\n   &\"z\" => MINE\n")
    v.Msgs = nil
    commands.SetSyntax(v, "reload")
    for _, m := range []string{"prod.syn:3: unknown name nosuch", "prod.syn:5: a is defined twice",
        "prod.syn:6: expected a class", "prod.syn:8: not a color: sparkly", "prod.syn:10: expected ("} {
        testkit.Check(t, "errors: "+m, testkit.HasMsg(v.Msgs, m), true)
    }
    testkit.Check(t, "a grammar with errors leaves no colors", editor.SynDefcolors["MINE"] == nil, true)
    testkit.WriteFile(t, d+"/prod.syn", "syntax PROD\nstate INIT\ncolor MINE green high\n   \"y\" => MINE\n")
    commands.SetSyntax(v, "reload")
    testkit.Check(t, "a grammar's color line", editor.SynDefcolors["MINE"].Name, "GREEN")
    commands.SetSyncolor(v, "mine red")
    testkit.Check(t, "... SET SYNCOLOR over it", strings.Contains(syntax.Attr(v, "MINE", "FILEAREA"), "31"), true)
    commands.SetSyncolor(v, "mine off")
}

func TestGrammarsShipped(t *testing.T) {
    testkit.Ut(t)
    // a type word is a whole word: "main(" is not type "m" and name "ain"
    testkit.Check(t, "C: GNU style definition", toks("C", "main(void)", "AFTERTYPE"), "FUNCTION:main PAREN:( TYPE:void PAREN:) -> INIT")
    testkit.Check(t, "C: definition", toks("C", "static char *name(void)", ""),
        "KEYWORD:static TYPE:char FUNCTION:name PAREN:( TYPE:void PAREN:) -> INIT")
    testkit.Check(t, "Java: a call is not a definition", toks("JAVA", "    foo(x);", ""), "CALL:foo -> INIT")
    // the type words alone on the line before the name (in column 1)
    testkit.Check(t, "C: a line of type words", toks("C", "my_handle_t *", ""), "TYPE:my_handle_t -> AFTERTYPE")
    testkit.Check(t, "C: an indented statement is not one", toks("C", "    total", ""), "-> INIT")
}

// check rules, in extend files: one adds to C (with a message, and an
// RGB color), one to every file.
func TestGrammarChecks(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    testkit.WriteFile(t, d+"/cchecks.syn", "# style checks for C\nextend C\n"+
        "color BADSTYLE RGB:ff0000 ON RGB:000080\ncheck\n"+
        "   (\"if\" | \"while\") ~(any(idc)) &(\"(\") => BADSTYLE not COMMENT STRING \"a blank between if and (\"\n")
    testkit.WriteFile(t, d+"/all.syn", "extend *\ncheck\n   span(blank) rpos(0)  => BADSPACE\n")
    testkit.WriteFile(t, d+"/nosuch.syn", "extend NOSUCH\ncheck\n   \"x\" => X\n")
    useSyntax(t, d)
    testkit.Check(t, "check: marks over the tokens", toks("C", "if(x) y;", ""), "KEYWORD:if BADSTYLE:if -> INIT")
    testkit.Check(t, "check: not in a comment", toks("C", "/* if(x) */", ""), "COMMENT:/* if(x) */ -> INIT")
    testkit.Check(t, "check: not with a blank", toks("C", "if (x)", ""), "KEYWORD:if -> INIT")
    _, _, ms := syntax.Line(syntax.Named("C"), "if(x)", "INIT")
    testkit.Check(t, "check: its message", strings.Join(ms, "|"), "a blank between if and (")
    testkit.Check(t, "extend *: every grammar", toks("PYTHON", "x = 1   ", ""), "NUMBER:1 BADSPACE:    -> INIT")
    testkit.Check(t, "a color line takes RGB", editor.SynDefcolors["BADSTYLE"].Name+" "+editor.SynDefcolors["BADSTYLE"].Bg, "RGB:FF0000 RGB:000080")
    testkit.Check(t, "extend of no such grammar", testkit.HasMsg(syntax.Errors, "extend NOSUCH: no such syntax"), true)
    v := testkit.Aview(t, []string{"text   "})
    v.Fd.Syntax = nil
    v.Fd.SynAuto = true
    testkit.Check(t, "extend *: a file with no grammar", vtoks(v, 1), "BADSPACE:    ")
    // checks of a grammar's own, with no extend * file to go with them
    os.Remove(d + "/all.syn")
    os.Remove(d + "/nosuch.syn")
    syntax.Init()
    testkit.Check(t, "check: with no extend * file", toks("C", "if(x) y;", ""), "KEYWORD:if BADSTYLE:if -> INIT")
}

// Files only in memory: IEDIT name (MEMORY
func TestMemoryFiles(t *testing.T) {
    testkit.Ut(t)
    old := editor.Ring
    t.Cleanup(func() { editor.Ring, screen.RingSwitch = old, nil })
    d := t.TempDir() + "/mem"
    testkit.WriteFile(t, d, "on disk\n")
    v := testkit.Aview(t, []string{"a"})
    v.Fname = d
    editor.Ring = []*editor.View{v}
    screen.RingSwitch = nil
    editor.Command(v, "xedit "+d+" (memory noprofile", false, "")
    w := screen.RingSwitch
    testkit.Check(t, "MEMORY: a file only in memory, nothing read", w != nil && w.Fd.Memory && w.Nl() == 0 && len(editor.Ring) == 2, true)
    screen.RingSwitch = nil
    editor.Command(v, "xedit "+d+" (mem noprof", false, "")
    testkit.Check(t, "MEMORY: switching to it again", screen.RingSwitch == w, true)
    testkit.Check(t, "MEMORY: not the disk file of the same name", editor.RingFind(d) == v, true)
    w.Msgs = nil
    _, ok := commands.CmdSave(w, "", false)
    testkit.Check(t, "MEMORY: SAVE without a fileid refused", testkit.LastMsg(w, ok),
        "This file is only in memory: give a file to save it to (SAVE fileid)")
    editor.InsertLines(w, 0, []string{"new"}, nil)
    w.Fd.Alt = 1
    r, _ := commands.CmdQuit(w, "")
    testkit.Check(t, "MEMORY: QUIT keeps it while changed", fmt.Sprint(r, " ", testkit.MsgOf(w)), " File has been changed; type QQUIT to quit anyway")
    _, has := editor.JournalOf(w)
    testkit.Check(t, "MEMORY: no journal", has, false)
    _, ok = commands.CmdSave(w, d+".copy", false)
    testkit.Check(t, "MEMORY: SAVE fileid writes it", testkit.LastMsg(w, ok)+" "+testkit.FileText(d+".copy"), "ok new\n")
    testkit.Check(t, "MEMORY: ... and it is that file now", fmt.Sprint(w.Fd.Memory, " ", w.Fname == d+".copy"), "false true")
    testkit.Check(t, "MEMORY: the disk file is untouched", testkit.FileText(d), "on disk\n")
    _, ok = editor.Command(v, "xedit (memory", false, "")
    testkit.Check(t, "MEMORY needs a name", testkit.LastMsg(v, ok), "Missing operand(s)")
}
