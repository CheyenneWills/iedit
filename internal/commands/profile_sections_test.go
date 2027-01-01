package commands_test

import (
    "fmt"
    "os"
    "strings"
    "testing"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/macro"
    "iedit/internal/testkit"
)

// A profile in sections: [startup] once (first, whatever its place), so
// a ring-wide setting changed meanwhile is not set back for the next
// file; [file] by name (! leaves out; a / matches the path) and [syntax]
// by grammar; [all] (and what is before any section) for every file; no
// sections at all: every line for every file, as before; an unknown
// section said, with its line.
func TestProfileSections(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Chdir(d)
    os.MkdirAll("src", 0o755)
    for _, f := range []string{"a.c", "test_a.c", "src/b.c", "c.txt", "script"} {
        testkit.WriteFile(t, f, "x\n")
    }
    testkit.WriteFile(t, "script", "#!/usr/bin/env python3\nx\n")
    testkit.WriteFile(t, "prof", `SET CASE MIXED IGNORE
[file *.c !test_*.c]
SET TABSIN ON 4
[startup]
SET NONDISP #
[file src/*]
SET WRAP ON
[syntax PYTHON]
SET SPAN ON
[all]
SET STAY ON
[nonsense]
SET STAY OFF
`)
    tabs := func(v *editor.View) string { return fmt.Sprint(v.Fd.Tabsin) }
    open := func(n string) *editor.View {
        v := editor.LoadFile(n, false)
        v.Msgs = nil
        macro.RunProfile(v, "prof")
        return v
    }
    a := open("a.c")
    testkit.Check(t, "before any section: every file", a.CaseIgnore, true)
    testkit.Check(t, "[file *.c]", tabs(a), "4")
    testkit.Check(t, "[startup] ran (first, for the first file)", editor.NondispChar, "#")
    testkit.Check(t, "[all] again after the sections", a.Stay, true)
    testkit.Check(t, "an unknown section: said, its lines not run", testkit.MsgOf(a), "prof line 12: unknown section [NONSENSE]: [startup], [all], [file pattern ...], [syntax name ...] or [dir path ...]")

    editor.Command(a, "set nondisp ?", false, "") // (changed in the session)
    ta := open("test_a.c")
    testkit.Check(t, "[file ... !test_*.c] leaves it out", tabs(ta), "8")
    testkit.Check(t, "[startup] not run again: NONDISP as changed", editor.NondispChar, "?")
    b := open("src/b.c")
    testkit.Check(t, "[file src/*]: the path", fmt.Sprint(tabs(b), " ", b.Wrap), "4 true")
    testkit.Check(t, "... not a file elsewhere", a.Wrap, false)
    sc := open("script")
    testkit.Check(t, "[syntax PYTHON] by the #! line, whatever the name", fmt.Sprint(sc.SpanOn, " ", tabs(sc)), "true 8")
    c := open("c.txt")
    testkit.Check(t, "no section matched: only [all]'s", fmt.Sprint(c.SpanOn, " ", tabs(c), " ", c.Stay, " ", c.CaseIgnore), "false 8 true true")

    testkit.WriteFile(t, "plain", "SET STAY ON\nSET NONDISP %\n")
    p := editor.LoadFile("c.txt", false)
    macro.RunProfile(p, "plain")
    testkit.Check(t, "no sections: every line, for every file", fmt.Sprint(p.Stay, " ", editor.NondispChar), "true %")
}

// INHERIT: the next profile down the search order run there -- here the
// user's profile.iedit inheriting the next directory's; its [startup]
// with the first run's; a later line wins over one inherited; INHERIT
// in a [file] section only for those files; none after the last.
func TestProfileInherit(t *testing.T) {
    testkit.Ut(t)
    home := t.TempDir()
    t.Setenv("HOME", home)
    t.Setenv("XDG_CONFIG_HOME", home+"/cfg")
    t.Setenv("IEDIT_CONFIG_PATH", home+"/cfg/iedit:"+home+"/next")
    os.MkdirAll(home+"/next", 0o755)
    t.Setenv("IEDIT_PROFILE", "")
    t.Setenv("XEDIT_PROFILE", "")
    os.MkdirAll(home+"/cfg/iedit", 0o755)
    t.Chdir(t.TempDir())
    config.ConfigTrust = nil
    next := home + "/next/profile.iedit"
    testkit.WriteFile(t, next, `SET STAY ON
SET SPAN ON
[startup]
SET NONDISP #
[file *.c]
SET TABSIN ON 4
`)
    testkit.WriteFile(t, home+"/cfg/iedit/profile.iedit", `[startup]
SET SCREEN 1
[all]
INHERIT
SET SPAN OFF
[file *.txt]
INHERIT
`)
    cfg := home + "/cfg/iedit/profile.iedit"
    testkit.Check(t, "the profile used: the user's", macro.ProfileName(""), cfg)
    testkit.Check(t, "... what INHERIT runs: the next", macro.ProfileNext(cfg), next)
    testkit.Check(t, "... after that, none", macro.ProfileNext(next), "")
    testkit.WriteFile(t, "a.c", "x\n")
    testkit.WriteFile(t, "b.txt", "x\n")

    editor.NondispChar = "\""
    a := editor.LoadFile("a.c", false)
    macro.RunProfile(a, cfg)
    testkit.Check(t, "inherited: STAY, and [file *.c] for a C file", fmt.Sprint(a.Stay, " ", a.Fd.Tabsin), "true 4")
    testkit.Check(t, "a later line wins over one inherited", a.SpanOn, false)
    testkit.Check(t, "the inherited [startup] ran, the first time", editor.NondispChar, "#")
    editor.NondispChar = "?"
    b := editor.LoadFile("b.txt", false)
    b.Msgs = nil
    macro.RunProfile(b, cfg)
    testkit.Check(t, "[startup] (inherited too) not again", editor.NondispChar, "?")
    testkit.Check(t, "INHERIT in [file *.txt]: inherited again there, after SPAN OFF", b.SpanOn, true)
    testkit.Check(t, "... no message", fmt.Sprint(b.Msgs), "[]")
}

// A list-of-commands profile runs a macro only through MACRO: a word that
// is not a command is not taken for a macro's name, nor (SET MACRO ON) is
// a macro looked for first.  A macro it runs may still use its own
// macros' names.
func TestProfileNoImpliedMacro(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Chdir(d)
    os.MkdirAll("m", 0o755)
    t.Setenv("IEDIT_PATH", d+"/m")
    mk := func(n, body string) {
        os.WriteFile("m/"+n+".iedit", []byte("#!/bin/sh\n"+body), 0o755)
    }
    mk("hello", "echo 'MSG hello ran'\nread r\n")
    mk("outer", "echo 'CMD hello'\nread r\n")
    mk("top", "echo 'MSG top macro'\nread r\n")
    testkit.WriteFile(t, "f.txt", "a\nb\nc\n")
    testkit.WriteFile(t, "prof", "hello\nMACRO hello\nMACRO outer\nSET MACRO ON\ntop\n")
    v := editor.LoadFile("f.txt", false)
    v.Msgs = nil
    macro.RunProfile(v, "prof")
    testkit.Check(t, "messages", strings.Join(v.Msgs, " | "),
        "prof line 1: Unknown command: hello | hello ran | hello ran")
    testkit.Check(t, "SET MACRO ON: TOP is the command", v.Cur, 0)
    // (typed, the same words run the macros)
    v.Msgs = nil
    editor.Command(v, "hello", false, "")
    editor.Command(v, "top", false, "")
    testkit.Check(t, "typed", strings.Join(v.Msgs, " | "), "hello ran | top macro")
    v.Msgs = nil
    editor.Command(v, "outer", false, "")
    testkit.Check(t, "outer typed", strings.Join(v.Msgs, " | "), "hello ran")
}

// Only a file named NAME.iedit or NAME.xedit is run as a macro: a profile
// that is a macro (#!, or a program) under another name is not run.
func TestMacroNamedOnly(t *testing.T) {
    testkit.Ut(t)
    d := t.TempDir()
    t.Chdir(d)
    for _, c := range []struct {
        name string
        ok   bool
    }{{"a.iedit", true}, {"B.XEDIT", true}, {"dir/c.xedit", true}, {".iedit", false},
        {"profile", false}, {"x.iedit.bak", false}} {
        testkit.Check(t, "macroNamed "+c.name, macro.Named(c.name), c.ok)
    }
    testkit.Check(t, "ELF is a program", macro.Binary([]byte("\x7fELF\x02\x01")), true)
    testkit.Check(t, "NUL is a program", macro.Binary([]byte("ab\x00c")), true)
    testkit.Check(t, "text is not", macro.Binary([]byte("set stay on\n")), false)
    testkit.WriteFile(t, "f.txt", "a\n")
    sh := "#!/bin/sh\necho 'MSG the macro ran'\nread r\n"
    os.WriteFile("prof", []byte(sh), 0o755)
    os.WriteFile("prof.iedit", []byte(sh), 0o755)
    v := editor.LoadFile("f.txt", false)
    v.Msgs = nil
    macro.RunProfile(v, "prof")
    testkit.Check(t, "not named as a macro", strings.Join(v.Msgs, " | "),
        "Profile prof not run: it is a macro, and a macro's name ends .iedit or .xedit")
    v.Msgs = nil
    macro.RunProfile(v, "prof.iedit")
    testkit.Check(t, "named as a macro", strings.Join(v.Msgs, " | "), "the macro ran")
    // (a list of commands may have any name)
    testkit.WriteFile(t, "cmds", "msg a list of commands\n")
    v.Msgs = nil
    macro.RunProfile(v, "cmds")
    testkit.Check(t, "a list of commands", strings.Join(v.Msgs, " | "), "a list of commands")
}
