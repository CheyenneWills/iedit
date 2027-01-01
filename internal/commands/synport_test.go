package commands_test

// Unit tests of syntax coloring, FOLD and bracket matching -- ported
// from the Icon version's unit tests.

import (
    "fmt"
    "math/rand"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/syntax"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

// toks is text's tokens lexed with grammar name from state st, as
// "CLASS:text ...", then the state it ends in.
func toks(name, text, st string) string {
    if st == "" {
        st = "INIT"
    }
    runs, end, _ := syntax.Line(syntax.Named(name), text, st)
    var b strings.Builder
    for _, r := range runs {
        b.WriteString(r.Attr + ":" + text[r.Off-1:r.Off-1+r.N] + " ")
    }
    return b.String() + "-> " + end
}

// vtoks is the tokens of line l of view v, by synRuns.
func vtoks(v *editor.View, l int) string {
    runs, _ := syntax.Runs(v, l)
    var b strings.Builder
    t := v.Lt(l)
    for _, r := range runs {
        b.WriteString(r.Cls + ":" + t[r.Col-1:r.Col-1+r.N] + " ")
    }
    return b.String()
}

// joinedShown is the numbers of the lines of view v displayed.
func joinedShown(v *editor.View) string {
    var s []string
    for l := 1; l <= v.Nl(); l++ {
        if editor.InDisplay(v, l) {
            s = append(s, utils.Itoa(l))
        }
    }
    return strings.Join(s, " ")
}

func partner(v *editor.View, l, c int) string {
    p, ok := syntax.BracketMap(v).Partner[syntax.Bkey(l, c)]
    if !ok {
        return "skipped"
    }
    if len(p) == 0 {
        return "none"
    }
    return fmt.Sprintf("%d,%d", p[0], p[1])
}

// bracketFuzz makes n random edits to a file of brackets (colored by
// grammar syn, if given), checking after each that every bracket's
// partner is what matching the same text afresh gives.
func bracketFuzz(t *testing.T, syn string, n int) string {
    rnd := rand.New(rand.NewSource(42))
    bits := []string{"(", ")", "{", "}", "[", "]", "x", " ", "/*", "*/", "\""}
    line := func() string {
        s := ""
        for k := rnd.Intn(8) + 1; k > 0; k-- {
            s += bits[rnd.Intn(len(bits))]
        }
        return s
    }
    var texts []string
    for i := 0; i < 30; i++ {
        texts = append(texts, line())
    }
    v := testkit.Aview(t, texts)
    if syn != "" {
        syntax.Use(v, syntax.Named(syn))
    }
    for i := 1; i <= n; i++ {
        l := rnd.Intn(v.Nl()) + 1
        switch rnd.Intn(3) {
        case 0:
            editor.ReplaceLine(v, l, line())
        case 1:
            editor.InsertLines(v, l-1, []string{line()}, nil)
        case 2:
            if v.Nl() > 5 {
                editor.DeleteLines(v, l, 1+rnd.Intn(3))
            }
        }
        syntax.BracketMap(v)
        w := testkit.Aview(t, texts[:0:0])
        w.Fd.Lines = testkit.MakeLines(strings.Split(testkit.Joined(v), "|"))
        if syn != "" {
            syntax.Use(w, syntax.Named(syn))
        }
        for k := 1; k <= v.Nl(); k++ {
            for c := utils.Upto(syntax.BracketsCs, v.Lt(k), 1); c > 0; c = utils.Upto(syntax.BracketsCs, v.Lt(k), c+1) {
                if a, b := partner(v, k, c), partner(w, k, c); a != b {
                    return fmt.Sprintf("edit %d, line %d col %d: %s not %s", i, k, c, a, b)
                }
            }
        }
    }
    return "same"
}

func TestSyntaxPort(t *testing.T) {
    testkit.Ut(t)
    for _, c := range [][4]string{
        {"C tokens", "C", "int x = 42; /* c */ s = \"a\\\"b\"; // end", "TYPE:int NUMBER:42 COMMENT:/* c */ STRING:\"a\\\"b\" COMMENT:// end -> INIT"},
        {"C comment opened", "C", "x = 1; /* open", "NUMBER:1 COMMENT:/* open -> INIT/COMMENT"},
        {"C comment closed", "C", "still */ return 0;|COMMENT", "COMMENT:still */ KEYWORD:return NUMBER:0 -> INIT"},
        {"C preprocessor", "C", "  #include <stdio.h>", "PREPROC:#include <stdio.h> -> INIT"},
        {"C unclosed string ends at the line end", "C", "s = \"abc", "STRING:\"abc -> INIT"},
        {"C #define continued", "C", "#define M(a) \\", "PREPROC:#define M(a) \\ -> INIT/PPCONT"},
        {"... its next line", "C", "   (a) + 1|PPCONT", "PREPROC:   (a) + 1 -> INIT"},
        {"C string continued", "C", "s = \"one \\", "STRING:\"one \\ -> INIT/STRCONT"},
        {"... closed on the next line", "C", "two\"; int y;|STRCONT", "STRING:two\" TYPE:int -> INIT"},
        {"C function definition", "C", "static char *name (int n, char **v)",
            "KEYWORD:static TYPE:char FUNCTION:name PAREN:( TYPE:int PARAM:n TYPE:char PARAM:v PAREN:) -> INIT"},
        {"C type line", "C", "static unsigned long", "KEYWORD:static TYPE:unsigned TYPE:long -> AFTERTYPE"},
        {"C GNU name after it", "C", "count_all (int n,|AFTERTYPE", "FUNCTION:count_all PAREN:( TYPE:int PARAM:n -> PARAMS"},
        {"C parameters go on", "C", "           char **v)|PARAMS", "TYPE:char PARAM:v PAREN:) -> INIT"},
        {"C a call in column 1 is not a definition", "C", "FOO(x);", "CALL:FOO -> INIT"},
        {"C AFTERTYPE lasts one line", "C", "x = f(1);|AFTERTYPE", "CALL:f NUMBER:1 -> INIT"},
        {"C type lines in a row", "C", "unsigned int|AFTERTYPE", "TYPE:unsigned TYPE:int -> AFTERTYPE"},
        {"C function pointer parameter", "C", "int apply(int (*cb)(void), int x)",
            "TYPE:int FUNCTION:apply PAREN:( TYPE:int PARAM:cb PAREN:)( TYPE:void PAREN:) TYPE:int PARAM:x PAREN:) -> INIT"},
        {"C comment in the parameters", "C", "int f(int a, /* the",
            "TYPE:int FUNCTION:f PAREN:( TYPE:int PARAM:a COMMENT:/* the -> PARAMS/COMMENT"},
        {"... back to them", "C", "   count */ int b)|PARAMS/COMMENT", "COMMENT:   count */ TYPE:int PARAM:b PAREN:) -> INIT"},
        {"C a missing ) ends them at {", "C", "{ x = 1;|PARAMS", "NUMBER:1 -> INIT"},
        {"C definition only at the start of a line", "C", "  int g(void)", "TYPE:int CALL:g TYPE:void -> INIT"},
        {"C declaration without ( is not a definition", "C", "unsigned long count", "TYPE:unsigned TYPE:long -> INIT"},
        {"Icon tokens", "ICON", "every x := !l do write(&errout, 'cs', 16rFF) # c",
            "KEYWORD:every KEYWORD:do CALL:write BUILTIN:&errout STRING:'cs' NUMBER:16rFF COMMENT:# c -> INIT"},
        {"Icon preprocessor", "ICON", "$define X 1", "PREPROC:$define NUMBER:1 -> INIT"},
        {"Python tokens", "PYTHON", "def f(x): return None # c", "KEYWORD:def FUNCTION:f KEYWORD:return BUILTIN:None COMMENT:# c -> INIT"},
        // match and case: keywords only where they start a statement
        // that ends with ":" (soft keywords, by lookahead)
        {"Python match statement", "PYTHON", "match command.split():", "KEYWORD:match CALL:split -> INIT"},
        {"Python case with a comment", "PYTHON", "    case [x, y]:  # two", "KEYWORD:case COMMENT:# two -> INIT"},
        {"Python match as a name", "PYTHON", "match = re.match(p, s)", "CALL:match -> INIT"},
        {"Python case as a function", "PYTHON", "case(x)", "CALL:case -> INIT"},
        {"Python type statement", "PYTHON", "type Point = tuple[float, float]", "KEYWORD:type TYPE:Point BUILTIN:tuple -> INIT"},
        {"Python generic type statement", "PYTHON", "  type Vec[T] = list[T]", "KEYWORD:type TYPE:Vec BUILTIN:list -> INIT"},
        {"Python type as a name", "PYTHON", "if type(x) == int:", "KEYWORD:if CALL:type BUILTIN:int -> INIT"},
        {"Python type = is not the statement", "PYTHON", "type = 3", "NUMBER:3 -> INIT"},
        {"Python triple quote opened", "PYTHON", "s = r\"\"\"doc", "STRING:r\"\"\"doc -> TQ2"},
        {"Python triple quote closed", "PYTHON", "end\"\"\" + 'x'|TQ2", "STRING:end\"\"\" STRING:'x' -> INIT"},
        {"Python decorator", "PYTHON", "@functools.cache", "PREPROC:@functools.cache -> INIT"},
        {"sh tokens", "SH", "if [ \"$x\" ]; then echo ${HOME} $1 'q'; fi # c",
            "KEYWORD:if STRING:\"$x\" KEYWORD:then BUILTIN:${HOME} BUILTIN:$1 STRING:'q' KEYWORD:fi COMMENT:# c -> INIT"},
        {"REXX tokens (case folded)", "REXX", "Say 'it''s' x /* c */", "KEYWORD:Say STRING:'it''s' COMMENT:/* c */ -> INIT"},
        {"REXX nested comment", "REXX", "/* a /* b */ still", "COMMENT:/* a /* b */ still -> C1"},
        {"REXX label", "REXX", "loop: do i = 1 to 3", "LABEL:loop: KEYWORD:do NUMBER:1 KEYWORD:to NUMBER:3 -> INIT"},
        {"SNOBOL comment line", "SNOBOL", "* a comment", "COMMENT:* a comment -> INIT"},
        {"SNOBOL statement", "SNOBOL", "LOOP  LINE = INPUT  :F(END)", "LABEL:LOOP BUILTIN:INPUT KEYWORD::F( BUILTIN:END -> INIT"},
        {"SNOBOL pattern", "SNOBOL", "      S SPAN('abc') . X  :S(LOOP)", "BUILTIN:SPAN STRING:'abc' KEYWORD::S( -> INIT"},
        {"SNOBOL control line", "SNOBOL", "-INCLUDE 'x.inc'", "PREPROC:-INCLUDE 'x.inc' -> INIT"},
    } {
        // (a state to start from after a "|")
        text, st, _ := strings.Cut(c[2], "|")
        testkit.Check(t, c[0], toks(c[1], text, st), c[3])
    }
    // FOLD on a folded block shows every line of it again
    v := testkit.Aview(t, []string{"int f()", "{", "a;", "b;", "c;", "d;", "e;", "}", "x;"})
    v.Cur = 2
    commands.CmdFold(v, "")
    testkit.Check(t, "FOLD hides the block", joinedShown(v), "1 2 8 9")
    v.Cur = 2
    commands.CmdFold(v, "")
    testkit.Check(t, "FOLD again shows all of it", joinedShown(v), "1 2 3 4 5 6 7 8 9")
    // bracket matching after edits agrees with matching from scratch
    // (and, in C, with comments opened and closed)
    testkit.Check(t, "brackets: random edits", bracketFuzz(t, "", 300), "same")
    testkit.Check(t, "brackets: random edits with comments", bracketFuzz(t, "C", 200), "same")
    // the state stack
    testkit.Check(t, "stack push", syntax.Next("INIT", "+PARAMS"), "INIT/PARAMS")
    testkit.Check(t, "stack pop", syntax.Next("INIT/PARAMS", "-"), "INIT")
    testkit.Check(t, "stack pop the last", syntax.Next("PARAMS", "-"), "INIT")
    testkit.Check(t, "stack replace", syntax.Next("INIT/PARAMS", "COMMENT"), "COMMENT")
    testkit.Check(t, "stack top", syntax.Top("INIT/PARAMS/COMMENT"), "COMMENT")
    x := "INIT"
    for i := 0; i < 40; i++ {
        x = syntax.Next(x, "+P")
    }
    testkit.Check(t, "stack depth kept", len(x), len("INIT")+31*2)
    // through the line cache: a definition over three lines, then a call
    v = testkit.Aview(t, []string{"static int", "add (int a,", "     int b)", "FOO(1);"})
    syntax.Use(v, syntax.Named("C"))
    testkit.Check(t, "C over lines 1", vtoks(v, 1), "KEYWORD:static TYPE:int ")
    testkit.Check(t, "C over lines 2", vtoks(v, 2), "FUNCTION:add PAREN:( TYPE:int PARAM:a ")
    testkit.Check(t, "C over lines 3", vtoks(v, 3), "TYPE:int PARAM:b PAREN:) ")
    testkit.Check(t, "C over lines 4", vtoks(v, 4), "CALL:FOO NUMBER:1 ")
    // lines colored lazily, and put right after changes
    v = testkit.Aview(t, []string{"int a;", "/* x */ b;", "c = 1;", "d = 2;"})
    syntax.Use(v, syntax.Named("C"))
    testkit.Check(t, "synRuns line 3", vtoks(v, 3), "NUMBER:1 ")
    testkit.Check(t, "lines up to it worked out", fmt.Sprint(v.Fd.SynFrom, v.Fd.Lines[3].HlOK), "4 false")
    testkit.Step(v, func() { editor.ReplaceLine(v, 2, "/* x b;") })
    testkit.Check(t, "a comment opened above", vtoks(v, 3)+"| "+vtoks(v, 4), "COMMENT:c = 1; | COMMENT:d = 2; ")
    editor.ReplaceLine(v, 3, "c */ = 1;")
    testkit.Check(t, "and closed", vtoks(v, 3)+"| "+vtoks(v, 4), "COMMENT:c */ NUMBER:1 | NUMBER:2 ")
    commands.CmdUndo(v, "")
    testkit.Check(t, "UNDO recolors", vtoks(v, 2)+"| "+vtoks(v, 3), "COMMENT:/* x */ | NUMBER:1 ")
    editor.InsertLines(v, 3, []string{"/*"}, nil)
    testkit.Check(t, "inserted line opens a comment", vtoks(v, 5), "COMMENT:d = 2; ")
    editor.DeleteLines(v, 4, 1)
    testkit.Check(t, "deleted again", vtoks(v, 4), "NUMBER:2 ")
    // a line far past what has been worked out: colored from a guess
    var l []string
    for i := 1; i <= 25000; i++ {
        l = append(l, "x = "+utils.Itoa(i)+";")
    }
    v = testkit.Aview(t, l)
    syntax.Use(v, syntax.Named("C"))
    testkit.Check(t, "far line colored from a guess", vtoks(v, 25000)+utils.Itoa(v.Fd.SynFrom), "NUMBER:25000 1")
    testkit.Check(t, "near line brings all up to date", vtoks(v, 100)+utils.Itoa(v.Fd.SynFrom), "NUMBER:100 101")
    // SET SYNTAX and QUERY SYNTAX; AUTO by extension and #! line
    v = testkit.Aview(t, []string{"x"})
    v.Fname = "prog.py"
    commands.SetSyntax(v, "auto")
    testkit.Check(t, "Q SYNTAX", testkit.Q(v, "syntax"), "SYNTAX AUTO PYTHON")
    commands.SetSyntax(v, "sno")
    testkit.Check(t, "SET SYNTAX name", testkit.Q(v, "synt"), "SYNTAX SNOBOL")
    commands.SetSyntax(v, "off")
    runs, _ := syntax.Runs(v, 1)
    testkit.Check(t, "SET SYNTAX OFF", testkit.Q(v, "syntax")+" "+fmt.Sprint(runs == nil), "SYNTAX OFF true")
    _, ok := commands.SetSyntax(v, "cobol")
    testkit.Check(t, "SET SYNTAX bad", testkit.LastMsg(v, ok), "Invalid operand: cobol")
    name := func(s *syntax.Syntax) string {
        if s == nil {
            return "none"
        }
        return s.Name
    }
    testkit.Check(t, "AUTO by #! line", name(syntax.For("myscript", "#!/usr/bin/env python3", true)), "PYTHON")
    testkit.Check(t, "AUTO by #! sh", name(syntax.For("run", "#!/bin/bash -e", true)), "SH")
    testkit.Check(t, "AUTO by #! env with an option", name(syntax.For("x", "#! /usr/bin/env -S PYTHONX=1 python3 -u", true)), "PYTHON")
    testkit.Check(t, "AUTO: none", name(syntax.For("notes.txt", "hello", true)), "none")
    testkit.Check(t, "AUTO by extension, any case", name(syntax.For("X.C", "", true)), "C")
    commands.SetSyncolor(v, "keyword red")
    testkit.Check(t, "SYNCOLOR KEYWORD", editor.Syncolors["KEYWORD"].Name, "RED")
    commands.SetSyncolor(v, "keyword white high")
    _, ok = commands.SetColor(v, "keyword red")
    testkit.Check(t, "COLOR KEYWORD is not a screen area", testkit.LastMsg(v, ok), "Invalid operand: KEYWORD")
    commands.SetSyncolor(v, "static green none none")
    testkit.Check(t, "SYNCOLOR: a grammar's own class", testkit.Q(v, "syncolor static"), "SYNCOLOR STATIC   GREEN NONE NOHIGH")
    commands.SetSyncolor(v, "static off")
    testkit.Check(t, "SYNCOLOR class OFF", testkit.Q(v, "syncolor static"), "SYNCOLOR STATIC OFF")
    testkit.Check(t, "a class with no color: the area's", syntax.Attr(v, "STATIC", "FILEAREA"), editor.AreaAttr(v, "FILEAREA", false))
    commands.SetColor(v, "filearea green on blue")
    testkit.Check(t, "token color keeps the area's background", syntax.Attr(v, "STRING", "FILEAREA"), "33;44")
    commands.SetColor(v, "filearea default nohigh on default")
}
