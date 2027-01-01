package commands_test

// Fuzz tests: what the editor reads from people and files -- commands and
// their operands, targets, JSON, grammar files, journals, text in other
// character sets -- must never make it crash, nor leave a view broken.
// go test runs the seeds; go test -fuzz=FuzzName -fuzztime=1m runs one
// on made-up input (what it finds goes in testdata/fuzz).

import (
    "os"
    "path/filepath"
    "regexp"
    "strings"
    "testing"
    "time"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/tables"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

var bigNumber = regexp.MustCompile(`[0-9]{5}`)

// fuzzHere runs fuzz test f in the package's directory, where Go keeps
// its corpus (testdata/fuzz: TestMain went to the top of the tree), with
// the shipped grammars, and the state directory, of the test's own.
func fuzzHere(f *testing.F) {
    root, _ := os.Getwd()
    f.Chdir(filepath.Join(root, "cmd", "iedit"))
    f.Setenv("IEDIT_SYNTAX", filepath.Join(root, "syntax"))
    f.Setenv("XDG_STATE_HOME", f.TempDir())
    f.Setenv("XDG_CONFIG_HOME", f.TempDir())
    f.Setenv("IEDIT_PATH", f.TempDir())
    f.Setenv("HOME", f.TempDir()) // (~ is the test's, whatever a command writes)
    tables.Init()
    editor.Scr.Rows = 24
}

// fuzzSandbox makes a fuzz input run in a directory of the test's own:
// a command that writes a file by a relative name (one let through by
// mistake) writes it there.
func fuzzSandbox(t *testing.T, dir string) {
    t.Chdir(dir)
}

// fuzzView is a view of a few lines (a tab in one), its file only in
// memory.
func fuzzView(t *testing.T) *editor.View {
    t.Helper()
    v := editor.LoadFile("fuzz.txt", true)
    v.Fd.Lines = testkit.MakeLines([]string{"The quick brown fox", "\tjumps over", "", "the lazy dog 123", "caf\xC3\xA9 end"})
    for i := range v.Fd.Lines {
        v.Fd.Lines[i].Text = editor.TabExpand(v, v.Fd.Lines[i].Text)
    }
    v.Cur = 1
    return v
}

// viewOK: is view v still sound (the current line in the file, its lines
// there)?
func viewOK(t *testing.T, v *editor.View, what string) {
    t.Helper()
    if v.Fd == nil || v.Cur < 0 || v.Cur > v.Nl()+1 {
        t.Fatalf("%q: current line %d of %d", what, v.Cur, v.Nl())
    }
    for i, l := range v.Fd.Lines {
        if l == nil {
            t.Fatalf("%q: line %d is nil", what, i+1)
        }
    }
}

// fuzzCommandOK: is command s one to fuzz -- built in, and touching
// neither files, nor the screen, nor other programs?
func fuzzCommandOK(s string) bool {
    s = strings.TrimLeft(s, " ")
    if editor.TgtStarts(s) {
        // (LOCATE target subcommand: the subcommand is checked too)
        sc := utils.Scan(s)
        if _, ok := editor.TgtScan(sc); !ok {
            return true
        }
        rest := strings.TrimLeft(sc.TabEnd(), " ")
        return rest == "" || fuzzCommandOK(rest)
    }
    sc := utils.Scan(s)
    verb, _ := sc.Many(utils.CsLetters)
    if verb == "" {
        return false
    }
    c := editor.CmdLookup(verb)
    if c == nil {
        return false
    }
    if c.Name == "LOCATE" {
        // (its operand is a target and a subcommand, as without LOCATE)
        rest := strings.TrimLeft(sc.TabEnd(), " ")
        return rest == "" || editor.TgtStarts(rest) && fuzzCommandOK(rest)
    }
    switch c.Name {
    case "SHELL", "CMS", "SAVE", "SSAVE", "FILE", "FFILE", "PUT", "PUTD", "GET", "XEDIT", "IEDIT",
        "EDIT", "QUIT", "QQUIT", "CANCEL", "MACRO", "LSP", "IGIT", "HELP", "FUZZY", "JOURNAL",
        "COMMAND", "REPEAT", "PROJECT", "PGREP", "SCREEN", "CLIPBOARD", "READ", "STATUS",
        "AUTOSAVE", "SET", "DOS", "EXECUTE", "SHOWKEY", "PRESERVE", "RESTORE", "PICK", "SORT",
        "SUPERSET", "MODIFY", "INPUT", "POWERINP", "REPLACE", "CMSG", "EMSG", "MSG":
        // (SET and the like run below, on their own: SET's options that
        // touch files or the screen are left out there)
        return c.Name == "SORT" || c.Name == "INPUT" || c.Name == "REPLACE" || c.Name == "MSG" ||
            c.Name == "EMSG" || c.Name == "CMSG" || c.Name == "PRESERVE" || c.Name == "RESTORE"
    }
    return true
}

func FuzzCommand(f *testing.F) {
    for _, s := range []string{
        "c/fox/cat/ * *", "/the/ & ~/dog/", "-/quick/", ":3", "all /o/", "delete 2", "add 3", "join",
        "split 4", "copy 2 :4", "move 1 *", "dup 2 3", "upper *", "shift r 3 2", "sort * 1 5",
        "cinsert x", "cdelete :3", "clocate /o/", "overlay a b", "alter $ - 1 *", "merge 2 :3 2",
        "count /o/ *", "find the", "nfind x", "tag /o/", "mark box 1 2 3 4", "fillbox *",
        "undo", "redo", "recover", "input hello", "replace new text", "type * 1 5", "`[a-z]+`",
        "c/x'66'/y/", "expand *", "compress 2", "spltjoin", "top", "bottom", "forward 2",
        "backward", "left 3", "right 0", "up 2", "next", "cursor file 2 3", "x/(o)/",
    } {
        f.Add(s)
    }
    fuzzHere(f)
    box := f.TempDir()
    f.Fuzz(func(t *testing.T, s string) {
        // (huge counts only take long: the editor caps them anyway)
        if !fuzzCommandOK(s) || len(s) > 200 || bigNumber.MatchString(s) {
            return
        }
        fuzzSandbox(t, box)
        v := fuzzView(t)
        t0 := time.Now()
        testkit.Step(v, func() { editor.Command(v, s, false, "1") })
        if d := time.Since(t0); d > 3*time.Second {
            t.Fatalf("%q took %v", s, d)
        }
        viewOK(t, v, s)
        commands.CmdUndo(v, "*")
        viewOK(t, v, s+" (undone)")
    })
}

// SET options that neither touch files nor the screen.
func FuzzSet(f *testing.F) {
    for _, s := range []string{
        "zone 2 *", "case m i", "arbchar on $", "verify on 1 10 h 20 *", "tabs 1 5 10",
        "trunc 10", "spill word", "wrap on", "span on noblank 3", "varblank on", "display 1 2",
        "scope all", "point .a", "pending on A3", "prefix synonym L <", "reserved 3 red x",
        "color id red on blue", "linend on #", "regex on !", "tabsin on 4", "mask immed ..",
        "select 3 2", "range :2 :4", "hex on", "curline on 3", "msgline on 2 5 overlay",
        "number on", "synonym up2 2 up", "title on %n%a", "nondisp ?", "alt 3 4",
    } {
        f.Add(s)
    }
    fuzzHere(f)
    box := f.TempDir()
    f.Fuzz(func(t *testing.T, s string) {
        fuzzSandbox(t, box)
        if len(s) > 200 || bigNumber.MatchString(s) {
            return
        }
        w := utils.Upper(strings.TrimSpace(s))
        for _, x := range []string{"BACK", "AUTOS", "JOU", "SCR", "MOU", "CLIP", "LSP", "IGIT", "SYNT",
            "REXX", "KEY", "CUR", "SEM", "OCC", "MACRO", "TIM", "FUZ"} {
            if strings.HasPrefix(w, x) {
                return
            }
        }
        v := fuzzView(t)
        commands.SetCommand(v, s)
        viewOK(t, v, s)
        // and the view still works
        editor.Command(v, "c/o/0/ * *", false, "1")
        testkit.Q(v, "verify")
        screen.Layout(v, 1, 1, 20, 60, "draw")
        viewOK(t, v, s+", then a change")
    })
}

func FuzzTarget(f *testing.F) {
    for _, s := range []string{
        ":3", "-2", "*", "-*", ".a", "/fox/", "-/fox/ & ~/dog/ | /end/", "`^t.*e$`", "~`x`",
        "/a/ &", "\xC2\xAC/x/", "!x!", "sxyzzys", "+99", "/x'41'/",
    } {
        f.Add(s)
    }
    fuzzHere(f)
    f.Fuzz(func(t *testing.T, s string) {
        v := fuzzView(t)
        v.Points["A"] = 2
        sc := utils.Scan(s)
        tg, ok := editor.TgtScan(sc)
        if !ok {
            return
        }
        r := editor.FindTarget(v, tg)
        if r.Line < -1 || r.Line > v.Nl()+1 {
            t.Fatalf("%q: line %d", s, r.Line)
        }
        if rg, ok := editor.TargetRange(v, tg); ok && (rg.First < 0 || rg.Last > v.Nl()+1) {
            t.Fatalf("%q: range %d-%d", s, rg.First, rg.Last)
        }
    })
}

func FuzzJSON(f *testing.F) {
    for _, s := range []string{
        `{"a": [1, -2.5e3, true, false, null], "b": {"c": "xé😀\n"}}`,
        `// c` + "\n" + `{"a": [1, 2,], /* x */ "b": 3,}`, `"\ud800"`, `[[[[1]]]]`, `{"a" 1}`, `-`, `1e999`,
    } {
        f.Add(s)
    }
    fuzzHere(f)
    f.Fuzz(func(t *testing.T, s string) {
        x, ok := utils.JsonDecode(s)
        if !ok {
            return
        }
        e := utils.JsonEncode(x)
        y, ok := utils.JsonDecode(e)
        if !ok {
            t.Fatalf("%q: its encoding %q does not decode", s, e)
        }
        if e2 := utils.JsonEncode(y); e2 != e {
            t.Fatalf("%q: encoded twice differs: %q, %q", s, e, e2)
        }
    })
}

// A grammar file: loaded, or refused with messages -- never a crash --
// and a line lexed with it stays in the line.
func FuzzGrammar(f *testing.F) {
    for _, s := range []string{
        "syntax T\nstate INIT\n   \"x\" => KEYWORD\n",
        "syntax T\nset id = letters\nstate INIT\n   span(id) $ w *w => STRING -> push A\nstate A eol\n   rem => COMMENT -> pop\n",
        "syntax T\nbal ::= \"(\" arbno(span(~\"()\") | bal) \")\"\nstate INIT\n   bal => STRING\n",
        "syntax T\nstate INIT\n   &(\"(\") => none -> branch P A B\nstate A\n   \")\" => none -> fail P\nstate B\n   \")\" => STRING -> pop\n",
        "syntax T\nkeywords KEYWORD if\ncolor X red\nstate INIT\n   len(1) ~(any(digits)) => keywords/X\n",
    } {
        f.Add(s, "if (a(b)c) x 12")
    }
    fuzzHere(f)
    dir := f.TempDir()
    f.Fuzz(func(t *testing.T, g, line string) {
        if len(g) > 2000 || len(line) > 300 {
            return
        }
        p := filepath.Join(dir, "f.syn")
        os.WriteFile(p, []byte(g), 0o644)
        syntax.Errors = nil
        syn, ok := syntax.Load(p, nil)
        if !ok || syn == nil {
            return
        }
        runs, _, _ := syntax.Line(syn, line, "INIT")
        for _, r := range runs {
            if r.Off < 1 || r.N < 0 || r.Off-1+r.N > len(line) {
                t.Fatalf("run %v outside %q", r, line)
            }
        }
    })
}

// Any line, lexed with each shipped grammar from any of its states.
func FuzzShippedGrammars(f *testing.F) {
    for _, s := range []string{"int x = 42; /* c */ s = \"a\\\"b\";", "def f(x): return '''doc", "<a href=\"x\">",
        "if [ \"$x\" ]; then echo ${HOME}; fi", "      S SPAN('abc') . X  :S(LOOP)", "r#\"a\"#", "\xFF\x00\t"} {
        f.Add(s)
    }
    fuzzHere(f)
    f.Fuzz(func(t *testing.T, line string) {
        if len(line) > 300 {
            return
        }
        for _, syn := range syntax.Syntaxes {
            for st := range syn.Erules {
                runs, _, _ := syntax.Line(syn, line, "INIT/"+st)
                for _, r := range runs {
                    if r.Off < 1 || r.N < 0 || r.Off-1+r.N > len(line) {
                        t.Fatalf("%s %s: run %v outside %q", syn.Name, st, r, line)
                    }
                }
            }
        }
    })
}

// A journal, made up: JOURNAL RECOVER does what it can of it.
func FuzzJournal(f *testing.F) {
    f.Add("R 2\nnew two\nI 1 2\na\nb\nD 3 1\nZ 1\nonly\n")
    f.Add("I 0 1\ntop\nD 1 99\nR 1\n")
    f.Add("I 99999999999999999999 1\nx\nD -5 3\nR 0\nZ -1\n")
    fuzzHere(f)
    dir := f.TempDir()
    f.Fuzz(func(t *testing.T, body string) {
        if len(body) > 4000 {
            return
        }
        p := filepath.Join(dir, "j")
        os.WriteFile(p, []byte("IEDIT JOURNAL 1\nFILE x\nBASE 1 1\nPID 1\n"+body), 0o644)
        v := fuzzView(t)
        editor.JournalRecover(v, &editor.JInfo{Recover: p, Path: filepath.Join(dir, "jnew")})
        viewOK(t, v, body)
    })
}

// Any bytes: read as a file's lines and written back, they are what they
// were (whatever the character set), tabs too.
func FuzzCharset(f *testing.F) {
    for _, s := range []string{"caf\xC3\xA9 \xE2\x9C\x93", "caf\xE9", "a\tb\t\tc", "\xFF\xFE\x00", "\xC0\xAF", "x\xF0\x9F\x98\x80"} {
        f.Add(s)
    }
    fuzzHere(f)
    f.Fuzz(func(t *testing.T, s string) {
        if strings.ContainsAny(s, "\n") || len(s) > 500 {
            return
        }
        v := editor.LoadFile("x", true)
        v.Codec = editor.CodecFor([]string{s})
        if v.Codec.Kind != "UTF8" && strings.Contains(s, editor.TAB_FILL) {
            v.Fd.Tabsin = 0
        }
        d := editor.TabExpand(v, editor.DecodeOr(v.Codec, s))
        if v.Fd.Tabsin != 0 { // (as writeLines does)
            d = editor.TabCompress(d)
        }
        if back := editor.EncodeLine(v.Codec, d); back != s {
            t.Fatalf("%q (%s): back as %q", s, v.Codec.Kind, back)
        }
    })
}
