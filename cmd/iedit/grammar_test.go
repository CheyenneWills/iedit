package main

// Unit tests of grammar files (a user's own, mistakes in them,
// productions, lookahead, color and check rules, extend files) and of
// files only in memory -- ported from the Icon version's
// unit tests.

import (
    "fmt"
    "os"
    "strings"
    "testing"
)

// hasMsg: is there a message in ms with s in it?
func hasMsg(ms []string, s string) bool {
    for _, m := range ms {
        if strings.Contains(m, s) {
            return true
        }
    }
    return false
}

// useSyntax makes the grammars those in d, then the shipped ones.
func useSyntax(t *testing.T, d string) {
    t.Helper()
    t.Setenv("IEDIT_SYNTAX", d+":syntax")
    syntaxInit()
    t.Cleanup(func() {
        os.Setenv("IEDIT_SYNTAX", "syntax")
        syntaxInit()
    })
}

func writeFile(t *testing.T, name, s string) {
    t.Helper()
    if err := os.WriteFile(name, []byte(s), 0o644); err != nil {
        t.Fatal(err)
    }
}

func TestGrammarFiles(t *testing.T) {
    ut(t)
    d := t.TempDir()
    // a new language
    writeFile(t, d+"/ini.syn", "# INI files\nsyntax INI\nextensions ini cfg\n"+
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
    writeFile(t, d+"/myc.syn", "syntax C\nextensions c\nstate INIT\n   \"x\" => NUMBER\n")
    useSyntax(t, d)
    check(t, "grammar files: no errors", strings.Join(synErrors, " | "), "")
    check(t, "a user's grammar", toks("INI", "[core]", ""), "LABEL:[core] -> INIT")
    check(t, "INI key and folded keyword", toks("INI", "debug = TRUE ; no", ""), "KEYWORD:debug = BUILTIN:TRUE BUILTIN:no -> INIT")
    check(t, "INI comment line (pos(1) with a let)", toks("INI", "  ; note", ""), "COMMENT:  ; note -> INIT")
    check(t, "INI by extension", syntaxFor("app.CFG", "", false).name, "INI")
    check(t, "by its whole name", syntaxFor("src/Makefile", "", false).name, "MAKE")
    check(t, "a name in full wins over an abbreviation", syntaxNamed("JAVA").name, "JAVA")
    check(t, "an abbreviation", syntaxNamed("JAVAS").name, "JAVASCRIPT")
    check(t, "Rust raw string", toks("RUST", "r#\"a \"q\"\"#", ""), "STRING:r#\"a \"q\"\"# -> INIT")
    check(t, "HTML tag over two lines", toks("HTML", "<a href=\"x\"", ""), "KEYWORD:<a TYPE:href STRING:\"x\" -> TAG")
    check(t, "user's file replaces the shipped one", toks("C", "int x", ""), "NUMBER:x -> INIT")
    check(t, "starts worked out from the rules", syntaxNamed("C").starts["INIT"] == cs("x"), true)
    check(t, "starts: a pos(1) rule is not in them (it is tried at pos(1))", syntaxNamed("INI").starts["INIT"].Has(';'), false)
    v := aview(t, []string{"x"})
    v.fname = "t.ini"
    check(t, "Q SYNTAX * lists them", strings.Contains(q(v, "syntax *"), "INI ini cfg"), true)
    // mistakes are reported with the file and line
    writeFile(t, d+"/bad.syn", "syntax BAD\nstate INIT\n   \"a\" =>\n   span(nosuch) => STRING\n"+
        "   \"b\" => STRING -> NOWHERE\n   \"unterminated => STRING\n   any(digits => NUMBER\n")
    os.Remove(d + "/myc.syn")
    v.msgs = nil
    setSyntax(v, "reload")
    for _, m := range []string{"bad.syn:3: expected a class", "bad.syn:4: unknown set nosuch",
        "bad.syn:6: unterminated string", "bad.syn:7: unexpected \"=>\" in a set", "bad.syn:5: no state NOWHERE"} {
        check(t, "errors: "+m, hasMsg(v.msgs, m), true)
    }
    check(t, "a bad file is left out", syntaxNamed("BAD") == nil, true)
    check(t, "RELOAD: the shipped C again", toks("C", "int x", ""), "TYPE:int -> INIT")
    // productions: used before they are defined, used inside themselves,
    // with parts captured into classes of their own
    writeFile(t, d+"/prod.syn", "syntax PROD\nkeywords KEYWORD if def\nkeywords TYPE int\n"+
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
    setSyntax(v, "reload")
    check(t, "productions: no errors", hasMsg(synErrors, "prod.syn"), false)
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
        check(t, c[0], toks("PROD", c[1], ""), c[2])
    }
    // lookahead: &( ) where a pattern matches, ~( ) where it does not,
    // neither matching anything; a capture in &( ) counts
    writeFile(t, d+"/look.syn", "syntax LOOK\nset idc = letters digits \"_\"\n"+
        "ident ::= any(letters \"_\") [span(idc)]\n"+
        "state INIT\n"+
        "   (ident : FUNCTION) &([span(blank)] \"(\") => none\n"+
        "   span(digits) ~(any(letters)) => NUMBER\n"+
        "   \"<\" &(ident : TYPE) => KEYWORD\n"+
        "   ident => LABEL\n"+
        "   \"(\" span(digits) => STRING\n")
    setSyntax(v, "reload")
    check(t, "lookahead: no errors", hasMsg(synErrors, "look.syn"), false)
    check(t, "&( ): the ( is left for the next rule", toks("LOOK", "f (1 g", ""), "FUNCTION:f STRING:(1 LABEL:g -> INIT")
    check(t, "~( ): digits not followed by a letter", toks("LOOK", "12 34x", ""), "NUMBER:12 LABEL:x -> INIT")
    check(t, "a capture in &( ) counts", toks("LOOK", "<abc", ""), "KEYWORD:< TYPE:abc LABEL:abc -> INIT")
    writeFile(t, d+"/prod.syn", "syntax PROD\nstate INIT\n   nosuch => STRING\n"+
        "a ::= \"a\"\na ::= \"b\"\n   (\"x\" : ) => none\n"+
        "color MINE green high\ncolor OTHER sparkly\n"+
        "   \"y\" => MINE\n   &\"z\" => MINE\n")
    v.msgs = nil
    setSyntax(v, "reload")
    for _, m := range []string{"prod.syn:3: unknown name nosuch", "prod.syn:5: a is defined twice",
        "prod.syn:6: expected a class", "prod.syn:8: not a color: sparkly", "prod.syn:10: expected ("} {
        check(t, "errors: "+m, hasMsg(v.msgs, m), true)
    }
    check(t, "a grammar with errors leaves no colors", synDefcolors["MINE"] == nil, true)
    writeFile(t, d+"/prod.syn", "syntax PROD\nstate INIT\ncolor MINE green high\n   \"y\" => MINE\n")
    setSyntax(v, "reload")
    check(t, "a grammar's color line", synDefcolors["MINE"].name, "GREEN")
    setSyncolor(v, "mine red")
    check(t, "... SET SYNCOLOR over it", strings.Contains(synAttr(v, "MINE", "FILEAREA"), "31"), true)
    setSyncolor(v, "mine off")
}

func TestGrammarsShipped(t *testing.T) {
    ut(t)
    // a type word is a whole word: "main(" is not type "m" and name "ain"
    check(t, "C: GNU style definition", toks("C", "main(void)", "AFTERTYPE"), "FUNCTION:main PAREN:( TYPE:void PAREN:) -> INIT")
    check(t, "C: definition", toks("C", "static char *name(void)", ""),
        "KEYWORD:static TYPE:char FUNCTION:name PAREN:( TYPE:void PAREN:) -> INIT")
    check(t, "Java: a call is not a definition", toks("JAVA", "    foo(x);", ""), "CALL:foo -> INIT")
    // the type words alone on the line before the name (in column 1)
    check(t, "C: a line of type words", toks("C", "my_handle_t *", ""), "TYPE:my_handle_t -> AFTERTYPE")
    check(t, "C: an indented statement is not one", toks("C", "    total", ""), "-> INIT")
}

// check rules, in extend files: one adds to C (with a message, and an
// RGB color), one to every file.
func TestGrammarChecks(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/cchecks.syn", "# style checks for C\nextend C\n"+
        "color BADSTYLE RGB:ff0000 ON RGB:000080\ncheck\n"+
        "   (\"if\" | \"while\") ~(any(idc)) &(\"(\") => BADSTYLE not COMMENT STRING \"a blank between if and (\"\n")
    writeFile(t, d+"/all.syn", "extend *\ncheck\n   span(blank) rpos(0)  => BADSPACE\n")
    writeFile(t, d+"/nosuch.syn", "extend NOSUCH\ncheck\n   \"x\" => X\n")
    useSyntax(t, d)
    check(t, "check: marks over the tokens", toks("C", "if(x) y;", ""), "KEYWORD:if BADSTYLE:if -> INIT")
    check(t, "check: not in a comment", toks("C", "/* if(x) */", ""), "COMMENT:/* if(x) */ -> INIT")
    check(t, "check: not with a blank", toks("C", "if (x)", ""), "KEYWORD:if -> INIT")
    _, _, ms := synLine(syntaxNamed("C"), "if(x)", "INIT")
    check(t, "check: its message", strings.Join(ms, "|"), "a blank between if and (")
    check(t, "extend *: every grammar", toks("PYTHON", "x = 1   ", ""), "NUMBER:1 BADSPACE:    -> INIT")
    check(t, "a color line takes RGB", synDefcolors["BADSTYLE"].name+" "+synDefcolors["BADSTYLE"].bg, "RGB:FF0000 RGB:000080")
    check(t, "extend of no such grammar", hasMsg(synErrors, "extend NOSUCH: no such syntax"), true)
    v := aview(t, []string{"text   "})
    v.fd.syntax = nil
    v.fd.synAuto = true
    check(t, "extend *: a file with no grammar", vtoks(v, 1), "BADSPACE:    ")
    // checks of a grammar's own, with no extend * file to go with them
    os.Remove(d + "/all.syn")
    os.Remove(d + "/nosuch.syn")
    syntaxInit()
    check(t, "check: with no extend * file", toks("C", "if(x) y;", ""), "KEYWORD:if BADSTYLE:if -> INIT")
}

// Files only in memory: IEDIT name (MEMORY
func TestMemoryFiles(t *testing.T) {
    ut(t)
    old := ring
    t.Cleanup(func() { ring, ringSwitch = old, nil })
    d := t.TempDir() + "/mem"
    writeFile(t, d, "on disk\n")
    v := aview(t, []string{"a"})
    v.fname = d
    ring = []*View{v}
    ringSwitch = nil
    command(v, "xedit "+d+" (memory noprofile", false, "")
    w := ringSwitch
    check(t, "MEMORY: a file only in memory, nothing read", w != nil && w.fd.memory && w.nl() == 0 && len(ring) == 2, true)
    ringSwitch = nil
    command(v, "xedit "+d+" (mem noprof", false, "")
    check(t, "MEMORY: switching to it again", ringSwitch == w, true)
    check(t, "MEMORY: not the disk file of the same name", ringFind(d) == v, true)
    w.msgs = nil
    _, ok := cmdSave(w, "", false)
    check(t, "MEMORY: SAVE without a fileid refused", lastMsg(w, ok),
        "This file is only in memory: give a file to save it to (SAVE fileid)")
    insertLines(w, 0, []string{"new"}, nil)
    w.fd.alt = 1
    r, _ := cmdQuit(w, "")
    check(t, "MEMORY: QUIT keeps it while changed", fmt.Sprint(r, " ", msgOf(w)), " File has been changed; type QQUIT to quit anyway")
    _, has := journalOf(w)
    check(t, "MEMORY: no journal", has, false)
    _, ok = cmdSave(w, d+".copy", false)
    check(t, "MEMORY: SAVE fileid writes it", lastMsg(w, ok)+" "+fileText(d+".copy"), "ok new\n")
    check(t, "MEMORY: ... and it is that file now", fmt.Sprint(w.fd.memory, " ", w.fname == d+".copy"), "false true")
    check(t, "MEMORY: the disk file is untouched", fileText(d), "on disk\n")
    _, ok = command(v, "xedit (memory", false, "")
    check(t, "MEMORY needs a name", lastMsg(v, ok), "Missing operand(s)")
}
