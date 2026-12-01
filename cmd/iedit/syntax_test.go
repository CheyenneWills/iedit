package main

import (
    "fmt"
    "os"
    "path/filepath"
    "strings"
    "sync"
    "testing"
    "time"
)

// A pattern that backtracks without end on a long line stops when the
// line's steps are used up, leaving the rest uncolored, and says so.
func TestSynStepLimit(t *testing.T) {
    edInit()
    g := filepath.Join(t.TempDir(), "slow.syn")
    os.WriteFile(g, []byte(`syntax SLOW
state INIT
   arbno(arbno("a") | "a") "b"     => KEYWORD
   "x"                             => STRING
`), 0644)
    syn, ok := synLoad(g, nil)
    if !ok {
        t.Fatalf("grammar not loaded: %v", synErrors)
    }
    line := strings.Repeat("a", 40) + " x"
    t0 := time.Now()
    runs, _, notes := synLine(syn, line, "INIT")
    if d := time.Since(t0); d > 2*time.Second {
        t.Errorf("took %v", d)
    }
    if len(notes) == 0 || !strings.Contains(notes[len(notes)-1], "too many steps") {
        t.Errorf("no note: %v", notes)
    }
    _ = runs
    // an ordinary line is colored, and has no note
    runs, _, notes = synLine(syn, "x ab", "INIT")
    if len(notes) != 0 || len(runs) == 0 {
        t.Errorf("ordinary line: runs %v notes %v", runs, notes)
    }
}

// synTestLoad loads grammar text g.
func synTestLoad(t *testing.T, g string) *Syntax {
    t.Helper()
    f := filepath.Join(t.TempDir(), "t.syn")
    os.WriteFile(f, []byte(g), 0644)
    synErrors = nil
    syn, ok := synLoad(f, nil)
    if !ok || len(synErrors) > 0 {
        t.Fatalf("grammar not loaded: %v", synErrors)
    }
    return syn
}

// synTestRuns is line's runs as "text=CLASS ...".
func synTestRuns(syn *Syntax, line, state string) (string, string) {
    runs, st, _ := synLine(syn, line, state)
    var l []string
    for _, r := range runs {
        l = append(l, line[r.off-1:r.off-1+r.n]+"="+r.attr)
    }
    return strings.Join(l, " "), st
}

// SNOBOL's: len(1) $ delim breakx(*delim) . sub *delim rem . res
func TestSynVariables(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
state INIT
   "s" len(1) $ delim (breakx(*delim) . sub : STRING) *delim  => KEYWORD
   "<" (span(letters) . w) ">" *w                              => COMMENT
   "[" ((span("=") $ eq) | "") "[" arb "]" *eq "]"             => NUMBER
   any("'\"`+"`"+`") $ q breakx(*q) *q                            => BUILTIN
   "q" ((any("ab") $ c) "x" | len(1) "y") *c                   => LABEL
`)
    for _, c := range [][2]string{
        // $ is seen by the rest of the match; breakx(*delim) and *delim
        {"s/a b/ s|x/y|", "s/a b/=KEYWORD a b=STRING s|x/y|=KEYWORD x/y=STRING"},
        // . is not: *w is w's value before the match ("")
        {"<ab>ab", "<ab>=COMMENT"},
        // a [==[ ... ]==] long bracket
        {"[==[ x ]] ]==] z", "[==[ x ]] ]==]=NUMBER"},
        {"[[ x ]]", "[[ x ]]=NUMBER"},
        // the help's example: a string in whatever quote it starts with
        {"'a\"b' x", "'a\"b'=BUILTIN"},
        // backtracking undoes $: c is "" again in the second way
        {"qayb", "qay=LABEL"},
    } {
        if got, _ := synTestRuns(syn, c[0], "INIT"); got != c[1] {
            t.Errorf("%q: %s, want %s", c[0], got, c[1])
        }
    }
}

// Variables go with the state a rule moves to, from line to line, and are
// dropped when it is left.
func TestSynVariablesInState(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
state INIT
   "<<" span(letters) . tag       => STRING -> push DOC
   "x" $ y                        => KEYWORD
state DOC
   pos(1) *tag rpos(0)            => STRING -> pop
   rem                            => STRING
`)
    _, st := synTestRuns(syn, "cat <<EOF", "INIT")
    if st != "INIT/DOC{tag=EOF}" {
        t.Fatalf("state %q", st)
    }
    got, st2 := synTestRuns(syn, "EOFX", st)
    if got != "EOFX=STRING" || st2 != st {
        t.Errorf("not the end: %s %q", got, st2)
    }
    if _, st3 := synTestRuns(syn, "EOF", st); st3 != "INIT" {
        t.Errorf("after the end: %q", st3)
    }
    // a rule that stays: the line only
    if _, st4 := synTestRuns(syn, "x x", "INIT"); st4 != "INIT" {
        t.Errorf("stayed: %q", st4)
    }
    // values with the characters that separate are kept whole
    b := [][2]string{{"a", "x/{y}=,%z\t"}, {"b", "B"}}
    s := synAttach("INIT/DOC", b)
    if synTop(s) != "DOC" || strings.Count(s, "/") != 1 {
        t.Errorf("synAttach = %q", s)
    }
    if m := synStateVars(s); m["a"] != b[0][1] || m["b"] != "B" {
        t.Errorf("synStateVars(%q) = %q", s, m)
    }
}

func TestSynVariableUnknown(t *testing.T) {
    edInit()
    f := filepath.Join(t.TempDir(), "t.syn")
    os.WriteFile(f, []byte("syntax T\nstate INIT\n   \"a\" *nope => KEYWORD\n"), 0644)
    synErrors = nil
    synLoad(f, nil)
    if len(synErrors) == 0 || !strings.Contains(fmt.Sprint(synErrors), "nope") {
        t.Errorf("no error: %v", synErrors)
    }
}

// The grammars that come with the editor load without error.
func TestSynShipped(t *testing.T) {
    edInit()
    l, _ := filepath.Glob("syntax/*.syn")
    for _, f := range l {
        synErrors = nil
        if _, ok := synLoad(f, nil); !ok || len(synErrors) > 0 {
            t.Errorf("%s: %v", f, synErrors)
        }
    }
}

// The shipped grammars' uses of variables: here-documents, Lua's long
// brackets, Rust's raw strings.
func TestSynShippedVariables(t *testing.T) {
    edInit()
    load := func(f string) *Syntax {
        synErrors = nil
        s, ok := synLoad(f, nil)
        if !ok || len(synErrors) > 0 {
            t.Fatalf("%s: %v", f, synErrors)
        }
        return s
    }
    lex := func(syn *Syntax, lines []string) []string {
        var out []string
        st := "INIT"
        for _, l := range lines {
            var r string
            r, st = synTestRuns(syn, l, st)
            out = append(out, r+" | "+synTop(st))
        }
        return out
    }
    sh := load("syntax/sh.syn")
    got := lex(sh, []string{"cat <<'END' >f", "if $x", "ENDX", "END", "if"})
    for i, w := range []string{"HEREDOC", "HEREDOC", "HEREDOC", "INIT", "INIT"} {
        if !strings.HasSuffix(got[i], "| "+w) {
            t.Errorf("sh line %d: %q, want state %s", i+1, got[i], w)
        }
    }
    if !strings.Contains(got[0], "<<'END'=STRING") || !strings.HasPrefix(got[1], "if $x=STRING") ||
        !strings.Contains(got[4], "if=KEYWORD") {
        t.Errorf("sh: %q", got)
    }
    if got := lex(sh, []string{"x=$((1<<2))"}); !strings.HasSuffix(got[0], "| INIT") {
        t.Errorf("sh shift: %q", got)
    }
    got = lex(sh, []string{"\tcat <<-EOF", "\t\tbody", "\tEOF", "x"})
    if !strings.HasSuffix(got[1], "| HEREDOCT") || !strings.HasSuffix(got[2], "| INIT") {
        t.Errorf("sh <<-: %q", got)
    }

    lua := load("syntax/lua.syn")
    got = lex(lua, []string{"s = [==[ a ]] b", "c ]=] d ]==] e = 1"})
    if !strings.HasSuffix(got[0], "| LSTRING") || !strings.HasPrefix(got[1], "c ]=] d ]==]=STRING") ||
        !strings.HasSuffix(got[1], "| INIT") {
        t.Errorf("lua: %q", got)
    }
    got = lex(lua, []string{"--[=[ x ]] ]=] y"})
    if !strings.HasPrefix(got[0], "--[=[ x ]] ]=]=COMMENT") {
        t.Errorf("lua comment: %q", got)
    }

    rs := load("syntax/rust.syn")
    got = lex(rs, []string{`let s = r##"a "# b`, `c"## ; let t = r"x";`})
    if !strings.HasSuffix(got[0], "| RAW") || !strings.HasPrefix(got[1], `c"##=STRING`) ||
        !strings.Contains(got[1], `r"x"=STRING`) || !strings.HasSuffix(got[1], "| INIT") {
        t.Errorf("rust: %q", got)
    }
}

// synTestFile is the runs of each of lines, lexed in turn with grammar
// file g, as synTestRuns gives them.
func synTestFile(t *testing.T, g string, lines []string) []string {
    t.Helper()
    synErrors = nil
    syn, ok := synLoad(g, nil)
    if !ok || len(synErrors) > 0 {
        t.Fatalf("%s: %v", g, synErrors)
    }
    var out []string
    st := "INIT"
    for _, l := range lines {
        var r string
        r, st = synTestRuns(syn, l, st)
        out = append(out, r)
    }
    return out
}

func TestSynAssemblers(t *testing.T) {
    edInit()
    for _, c := range []struct {
        g     string
        lines []string
        want  []string
    }{
        {"syntax/nasm.syn", []string{
            "      %define cfp_b 8",
            "start:  mov   rax, qword [rbx+8]  ; load",
            "msg     db    'hi', 0x0a",
            "        times 4 resb 1",
        }, []string{
            "%define=PREPROC 8=NUMBER",
            "start:=LABEL mov=KEYWORD rax=BUILTIN qword=TYPE rbx=BUILTIN 8=NUMBER ; load=COMMENT",
            "msg=LABEL db=TYPE 'hi'=STRING 0x0a=NUMBER",
            "times=PREPROC 4=NUMBER resb=TYPE 1=NUMBER",
        }},
        {"syntax/gas.syn", []string{
            "#include \"defs.h\"",
            "        .globl  main",
            "main:   movl    $0x10, %eax     # ten",
            "1:      jnz     1b",
            "        .asciz  \"hi\" /* a",
            "        comment */",
        }, []string{
            "#include \"defs.h\"=PREPROC",
            ".globl=PREPROC",
            "main:=LABEL movl=KEYWORD $0x10=NUMBER %eax=BUILTIN # ten=COMMENT",
            "1:=LABEL jnz=KEYWORD 1b=LABEL",
            ".asciz=TYPE \"hi\"=STRING /* a=COMMENT",
            "        comment */=COMMENT",
        }},
        {"syntax/hlasm.syn", []string{
            "* A COMMENT",
            "&NAME    STM   &REG,12,12(13)           SAVE",
            "         AIF   ('&R' EQ '').NO",
            "         LA    R1,L'FIELD",
            "TEST     CSECT",
            fmt.Sprintf("%-71sXSEQ00010", "         DC    C'CONTINUED',"), // (X in column 72)
            "               X'C1'                    MORE",
        }, []string{
            "* A COMMENT=COMMENT",
            "&NAME=LABEL STM=KEYWORD &REG=BUILTIN 12=NUMBER 12=NUMBER 13=NUMBER            SAVE=COMMENT",
            "AIF=PREPROC '&R'=STRING ''=STRING",
            "LA=KEYWORD R1=BUILTIN",
            "TEST=LABEL CSECT=TYPE",
            "DC=TYPE 'CONTINUED'=STRING" + strings.Repeat(" ", 44) + "=COMMENT SEQ00010=COMMENT",
            "'C1'=STRING                     MORE=COMMENT",
        }},
        // no blank before column 72: operands up to 71, and a constant
        // open at 71 that goes on from column 16, twice
        {"syntax/hlasm.syn", []string{
            flush71("         LA    R1,ABCDEFGH", "X") + "X",
            "               R2                       NEXT",
            flush71("MSG      DC    C'FIRST PART", "Y") + "X",
            flush71("               AND ON", "Z") + "X",
            "               HERE',C'B'              DONE",
            "         BR    R14",
        }, []string{
            "LA=KEYWORD R1=BUILTIN",
            "R2=BUILTIN                        NEXT=COMMENT",
            "MSG=LABEL DC=TYPE 'FIRST PART" + strings.Repeat("Y", 44) + "=STRING",
            "AND ON" + strings.Repeat("Z", 50) + "=STRING",
            "HERE'=STRING 'B'=STRING               DONE=COMMENT",
            "BR=KEYWORD R14=BUILTIN",
        }},
    } {
        got := synTestFile(t, c.g, c.lines)
        for i := range c.want {
            if got[i] != c.want[i] {
                t.Errorf("%s %q:\n got %s\nwant %s", c.g, c.lines[i], got[i], c.want[i])
            }
        }
    }
}

// flush71 is s filled out with c to 71 characters: to column 71.
func flush71(s, c string) string { return s + strings.Repeat(c, 71-len(s)) }

// -> set replaces the state on top; an eol state ends with its line.
func TestSynSetEol(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
state INIT
   "#" => COMMENT -> push LC
   "(" => none -> push A
state A
   "b" => KEYWORD -> set B
state B
   ")" => none -> pop
state LC eol
   len(1) => COMMENT
`)
    for _, c := range [][3]string{
        {"(b", "INIT", "INIT/B"},
        {")", "INIT/B", "INIT"},
        {"x # comment", "INIT", "INIT"},
        {"(b # c", "INIT", "INIT/B"},
    } {
        if got, st := synTestRuns(syn, c[0], c[1]); st != c[2] {
            t.Errorf("%q from %s: %q, state %q, want %q", c[0], c[1], got, st, c[2])
        }
    }
    if got, _ := synTestRuns(syn, "x # a b", "INIT"); got != "# a b=COMMENT" {
        t.Errorf("eol colors: %q", got)
    }
}

// A rule that matches nothing but changes state (as Sublime Text's
// match: ” and (?=...) with push, set or pop); push and set of several.
func TestSynEmptyAndMulti(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
state INIT
   ""                    => none -> push STMT LINE1
state STMT
   "#" rem               => COMMENT
   &(any(digits))        => none -> push NUM
   any(letters) [span(letters)] => KEYWORD
state NUM
   span(digits)          => NUMBER
   ""                    => none -> pop
state LINE1
   "#!" rem              => PREPROC -> pop
   ""                    => none -> pop
`)
    for _, c := range [][3]string{
        {"#!/bin/sh", "INIT", "#!/bin/sh=PREPROC|INIT/STMT"},
        {"ab 12 cd # c", "INIT/STMT", "ab=KEYWORD 12=NUMBER cd=KEYWORD # c=COMMENT|INIT/STMT"},
    } {
        got, st := synTestRuns(syn, c[0], c[1])
        if got+"|"+st != c[2] {
            t.Errorf("%q from %s: %s|%s, want %s", c[0], c[1], got, st, c[2])
        }
    }
    // a rule that matches nothing and goes round in states is stopped
    syn = synTestLoad(t, `syntax T
state INIT
   "" => none -> push A
state A
   "" => none -> pop
`)
    if _, st := synTestRuns(syn, "xyz", "INIT"); st == "" {
        t.Error("no state")
    }
    if synNext("INIT", "=A+B") != "A/B" || synNext("INIT/X", "+A+B") != "INIT/X/A/B" {
        t.Errorf("synNext: %s %s", synNext("INIT", "=A+B"), synNext("INIT/X", "+A+B"))
    }
}

func TestSynPopN(t *testing.T) {
    if synNext("INIT/A/B/C", "--") != "INIT/A" || synNext("INIT/A", "---") != "INIT" || synNext("INIT/A", "-") != "INIT" {
        t.Errorf("%s %s", synNext("INIT/A/B/C", "--"), synNext("INIT/A", "---"))
    }
    edInit()
    syn := synTestLoad(t, "syntax T\nstate INIT\n   \"(\" => none -> push A B\nstate A\n   \"x\" => none\nstate B\n   \")\" => none -> pop 2\n")
    if _, st := synTestRuns(syn, "()", "INIT"); st != "INIT" {
        t.Errorf("pop 2: %s", st)
    }
}

// State changes that match nothing are tried at the end of the line
// too: a pop at the end of a statement.
func TestSynEndOfLine(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
state INIT
   "set" => KEYWORD -> push ARGS
state ARGS
   &(rpos(0) | ";") => none -> pop
   any(letters) [span(letters)] => STRING
`)
    for _, c := range [][3]string{
        {"set a b", "INIT", "set=KEYWORD a=STRING b=STRING|INIT"},
        {"set a; b", "INIT", "set=KEYWORD a=STRING|INIT"},
    } {
        got, st := synTestRuns(syn, c[0], c[1])
        if got+"|"+st != c[2] {
            t.Errorf("%q: %s|%s, want %s", c[0], got, st, c[2])
        }
    }
}

// What the grammar converter makes of its test grammar loads, and
// colors as the original would.
func TestConvertedSample(t *testing.T) {
    edInit()
    got := synTestFile(t, "cmd/iedit-synconv/testdata/sample.syn", []string{
        "def main # a comment",
        `if x.size "a\"b" 12.5`,
        "cat <<END",
        "if x",
        "END",
        "while (1) return",
        `<? x "a ?> 1`,
        "[a, b] -> c",
        "[a, b] + 1",
    })
    for i, want := range []string{
        "def=TYPE main=FUNCTION # a comment=COMMENT",
        `if=KEYWORD size=CALL "a\"b"=STRING 12.5=NUMBER`,
        "<<END=STRING",
        "if x=STRING",
        "END=STRING",
        "while=KEYWORD 1=NUMBER return=KEYWORD",
        // with_prototype: ?> ends the string and the block it is in
        `<?=PREPROC x=TYPE "a =STRING ?>=PREPROC 1=NUMBER`,
        // branch: parameters, or (a fail at the "]") a list
        "a=PARAM b=PARAM",
        "a=NUMBER b=NUMBER 1=NUMBER",
    } {
        if got[i] != want {
            t.Errorf("line %d: %s, want %s", i+1, got[i], want)
        }
    }
}

// The converter's TextMate test grammar, converted, colors as the
// original would: begin/end with \1, while, contentName.
func TestConvertedTextMate(t *testing.T) {
    edInit()
    got := synTestFile(t, "cmd/iedit-synconv/testdata/sample-tm.syn", []string{
        "fn main // c",
        `if "a\"b" 12`,
        "x <<END",
        "if y",
        "END",
        "> quoted",
        "> more",
        "return (1)",
    })
    for i, want := range []string{
        "fn=TYPE main=FUNCTION // c=COMMENT",
        `if=KEYWORD "a\"b"=STRING 12=NUMBER`,
        "",
        "if y=STRING",
        "",
        "> quoted=COMMENT",
        "> more=COMMENT",
        "return=KEYWORD 1=NUMBER",
    } {
        if got[i] != want {
            t.Errorf("line %d: %q, want %q", i+1, got[i], want)
        }
    }
}

// -> branch P A B tries state A; a rule -> fail P goes back to where the
// branch was taken and tries B (in the line: a branch point is kept to
// the end of its line).
func TestSynBranch(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
state INIT
   "<"                           => PAREN
   &("(")                        => none -> branch P ARROW EXPR
   span(letters)                 => KEYWORD
state ARROW
   "("                           => PAREN
   span(letters)                 => PARAM
   ")" &([span(" ")] "=>")       => PAREN -> pop
   ")"                           => none -> fail P
   ", "                          => none
state EXPR
   "("                           => PAREN
   span(letters)                 => NUMBER
   ")"                           => PAREN -> pop
   ", "                          => none
`)
    for _, c := range [][3]string{
        {"arrow: the first state", "(a, b) => x", "(=PAREN a=PARAM b=PARAM )=PAREN x=KEYWORD -> INIT"},
        {"a fail: the second, from the branch", "(a, b) + c", "(=PAREN a=NUMBER b=NUMBER )=PAREN c=KEYWORD -> INIT"},
        {"what was colored before it kept, as it was", "<(a) c", "<(=PAREN a=NUMBER )=PAREN c=KEYWORD -> INIT"},
        {"twice in a line", "(a) => (b) c", "(=PAREN a=PARAM )=PAREN (=PAREN b=NUMBER )=PAREN c=KEYWORD -> INIT"},
        {"not ended in the line: the state tried", "(a, b", "(=PAREN a=PARAM b=PARAM -> INIT/ARROW"},
    } {
        runs, st := synTestRuns(syn, c[1], "INIT")
        check(t, c[0], runs+" -> "+st, c[2])
    }
    // on the next line the branch point is gone: a fail does nothing
    runs, st := synTestRuns(syn, "c) d", "INIT/ARROW")
    check(t, "a fail with no branch point", runs+" -> "+st, "c=PARAM d=PARAM -> INIT/ARROW")
    // (a state called BRANCH or FAIL is still one)
    syn = synTestLoad(t, "syntax T\nstate INIT\n   \"x\" => none -> fail\nstate FAIL\n   \"y\" => KEYWORD\n")
    _, st = synTestRuns(syn, "x", "INIT")
    check(t, "-> FAIL alone is a state", st, "FAIL")
}

// A grammar's color line may be spelled colour too (as a British-spelled
// grammar has it): both give the class its color.
func TestGrammarColourSpelling(t *testing.T) {
    ut(t)
    d := t.TempDir()
    writeFile(t, d+"/both.syn", "syntax BOTH\nextensions both\ncolour ONE RED\ncolor TWO BLUE ON YELLOW\nstate INIT\n   \"a\" => ONE\n   \"b\" => TWO\n")
    t.Setenv("IEDIT_SYNTAX", d)
    synErrors = nil
    syntaxInit()
    t.Cleanup(func() { os.Setenv("IEDIT_SYNTAX", "syntax"); synErrors = nil; syntaxInit() })
    check(t, "no mistakes", len(synErrors), 0)
    check(t, "colour ONE RED", synDefcolors["ONE"].name, "RED")
    check(t, "color TWO BLUE ON YELLOW", synDefcolors["TWO"].name+" "+synDefcolors["TWO"].bg, "BLUE YELLOW")
}

// bal, as SNOBOL's BAL: a string not empty, balanced in its brackets --
// ( and ) by default, or the pairs given, openers then closers in mirror
// order: bal("([{}])"); shortest first, longer as the match needs.
func TestSynBal(t *testing.T) {
    edInit()
    syn := synTestLoad(t, `syntax T
state INIT
   "f(" bal ")"                 => KEYWORD
   "g" bal("([{}])") ";"        => STRING
   "h" bal() "."                => NUMBER
`)
    for _, c := range [][2]string{
        {"f(a(b)c) x", "f(a(b)c)=KEYWORD"}, // (longer until ")" can follow)
        {"f(a)b)", "f(a)=KEYWORD"},         // (shortest first)
        {"f()", ""},                        // (not empty)
        {"f(a(b) x", ""},                   // (a group not closed)
        {"g[x{y}](z);", "g[x{y}](z);=STRING"},
        {"g[x)];", ""}, // (closed by the wrong kind)
        {"h(x).", "h(x).=NUMBER"},
    } {
        if got, _ := synTestRuns(syn, c[0], "INIT"); got != c[1] {
            t.Errorf("%q: %s, want %s", c[0], got, c[1])
        }
    }
    for _, bad := range []string{`bal("(")`, `bal("(()")`, `bal("((")`} {
        f := filepath.Join(t.TempDir(), "b.syn")
        os.WriteFile(f, []byte("syntax B\nstate INIT\n   \"x\" "+bad+" => KEYWORD\n"), 0o644)
        synErrors = nil
        synLoad(f, nil)
        check(t, bad+": a mistake", len(synErrors) == 1 && strings.Contains(synErrors[0], ":3: bal: "), true)
    }
}

// TestSynReentrant: lexing keeps its state to itself (synMatch), so
// lines lexed at once with the same grammar color as they do one at a
// time.  (Run with -race to see that nothing is shared.)
func TestSynReentrant(t *testing.T) {
    synErrors = nil
    syn, ok := synLoad("syntax/go.syn", nil)
    if !ok {
        t.Fatal(synErrors)
    }
    b, err := os.ReadFile("cmd/iedit/syntax.go")
    if err != nil {
        t.Fatal(err)
    }
    lines := strings.Split(string(b), "\n")
    lex := func() string {
        var out []string
        st := "INIT"
        for _, l := range lines {
            var rs []Run
            rs, st, _ = synLine(syn, l, st)
            out = append(out, st+":"+itoa(len(rs)))
        }
        return strings.Join(out, ",")
    }
    want := lex()
    var wg sync.WaitGroup
    for g := 0; g < 4; g++ {
        wg.Add(1)
        go func() {
            defer wg.Done()
            if lex() != want {
                t.Error("lexed differently alongside other lexing")
            }
        }()
    }
    wg.Wait()
}
