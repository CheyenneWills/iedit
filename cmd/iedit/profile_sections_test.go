package main

import (
    "fmt"
    "os"
    "strings"
    "testing"
)

// A profile in sections: [startup] once (first, whatever its place), so
// a ring-wide setting changed meanwhile is not set back for the next
// file; [file] by name (! leaves out; a / matches the path) and [syntax]
// by grammar; [all] (and what is before any section) for every file; no
// sections at all: every line for every file, as before; an unknown
// section said, with its line.
func TestProfileSections(t *testing.T) {
    ut(t)
    d := t.TempDir()
    t.Chdir(d)
    os.MkdirAll("src", 0o755)
    for _, f := range []string{"a.c", "test_a.c", "src/b.c", "c.txt", "script"} {
        writeFile(t, f, "x\n")
    }
    writeFile(t, "script", "#!/usr/bin/env python3\nx\n")
    writeFile(t, "prof", `SET CASE MIXED IGNORE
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
    tabs := func(v *View) string { return fmt.Sprint(v.fd.tabsin) }
    open := func(n string) *View {
        v := loadFile(n, false)
        v.msgs = nil
        runProfile(v, "prof")
        return v
    }
    a := open("a.c")
    check(t, "before any section: every file", a.caseIgnore, true)
    check(t, "[file *.c]", tabs(a), "4")
    check(t, "[startup] ran (first, for the first file)", nondispChar, "#")
    check(t, "[all] again after the sections", a.stay, true)
    check(t, "an unknown section: said, its lines not run", msgOf(a), "prof line 12: unknown section [NONSENSE]: [startup], [all], [file pattern ...], [syntax name ...] or [dir path ...]")

    command(a, "set nondisp ?", false, "") // (changed in the session)
    ta := open("test_a.c")
    check(t, "[file ... !test_*.c] leaves it out", tabs(ta), "8")
    check(t, "[startup] not run again: NONDISP as changed", nondispChar, "?")
    b := open("src/b.c")
    check(t, "[file src/*]: the path", fmt.Sprint(tabs(b), " ", b.wrap), "4 true")
    check(t, "... not a file elsewhere", a.wrap, false)
    sc := open("script")
    check(t, "[syntax PYTHON] by the #! line, whatever the name", fmt.Sprint(sc.spanOn, " ", tabs(sc)), "true 8")
    c := open("c.txt")
    check(t, "no section matched: only [all]'s", fmt.Sprint(c.spanOn, " ", tabs(c), " ", c.stay, " ", c.caseIgnore), "false 8 true true")

    writeFile(t, "plain", "SET STAY ON\nSET NONDISP %\n")
    p := loadFile("c.txt", false)
    runProfile(p, "plain")
    check(t, "no sections: every line, for every file", fmt.Sprint(p.stay, " ", nondispChar), "true %")
}

// INHERIT: the next profile down the search order run there -- here the
// user's profile.iedit inheriting the next directory's; its [startup]
// with the first run's; a later line wins over one inherited; INHERIT
// in a [file] section only for those files; none after the last.
func TestProfileInherit(t *testing.T) {
    ut(t)
    home := t.TempDir()
    t.Setenv("HOME", home)
    t.Setenv("XDG_CONFIG_HOME", home+"/cfg")
    t.Setenv("IEDIT_CONFIG_PATH", home+"/cfg/iedit:"+home+"/next")
    os.MkdirAll(home+"/next", 0o755)
    t.Setenv("IEDIT_PROFILE", "")
    t.Setenv("XEDIT_PROFILE", "")
    os.MkdirAll(home+"/cfg/iedit", 0o755)
    t.Chdir(t.TempDir())
    configTrust = nil
    next := home + "/next/profile.iedit"
    writeFile(t, next, `SET STAY ON
SET SPAN ON
[startup]
SET NONDISP #
[file *.c]
SET TABSIN ON 4
`)
    writeFile(t, home+"/cfg/iedit/profile.iedit", `[startup]
SET SCREEN 1
[all]
INHERIT
SET SPAN OFF
[file *.txt]
INHERIT
`)
    cfg := home + "/cfg/iedit/profile.iedit"
    check(t, "the profile used: the user's", profileName(""), cfg)
    check(t, "... what INHERIT runs: the next", profileNext(cfg), next)
    check(t, "... after that, none", profileNext(next), "")
    writeFile(t, "a.c", "x\n")
    writeFile(t, "b.txt", "x\n")

    nondispChar = "\""
    a := loadFile("a.c", false)
    runProfile(a, cfg)
    check(t, "inherited: STAY, and [file *.c] for a C file", fmt.Sprint(a.stay, " ", a.fd.tabsin), "true 4")
    check(t, "a later line wins over one inherited", a.spanOn, false)
    check(t, "the inherited [startup] ran, the first time", nondispChar, "#")
    nondispChar = "?"
    b := loadFile("b.txt", false)
    b.msgs = nil
    runProfile(b, cfg)
    check(t, "[startup] (inherited too) not again", nondispChar, "?")
    check(t, "INHERIT in [file *.txt]: inherited again there, after SPAN OFF", b.spanOn, true)
    check(t, "... no message", fmt.Sprint(b.msgs), "[]")
}

// A list-of-commands profile runs a macro only through MACRO: a word that
// is not a command is not taken for a macro's name, nor (SET MACRO ON) is
// a macro looked for first.  A macro it runs may still use its own
// macros' names.
func TestProfileNoImpliedMacro(t *testing.T) {
    ut(t)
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
    writeFile(t, "f.txt", "a\nb\nc\n")
    writeFile(t, "prof", "hello\nMACRO hello\nMACRO outer\nSET MACRO ON\ntop\n")
    v := loadFile("f.txt", false)
    v.msgs = nil
    runProfile(v, "prof")
    check(t, "messages", strings.Join(v.msgs, " | "),
        "prof line 1: Unknown command: hello | hello ran | hello ran")
    check(t, "SET MACRO ON: TOP is the command", v.cur, 0)
    // (typed, the same words run the macros)
    v.msgs = nil
    command(v, "hello", false, "")
    command(v, "top", false, "")
    check(t, "typed", strings.Join(v.msgs, " | "), "hello ran | top macro")
    v.msgs = nil
    command(v, "outer", false, "")
    check(t, "outer typed", strings.Join(v.msgs, " | "), "hello ran")
}

// Only a file named NAME.iedit or NAME.xedit is run as a macro: a profile
// that is a macro (#!, or a program) under another name is not run.
func TestMacroNamedOnly(t *testing.T) {
    ut(t)
    d := t.TempDir()
    t.Chdir(d)
    for _, c := range []struct {
        name string
        ok   bool
    }{{"a.iedit", true}, {"B.XEDIT", true}, {"dir/c.xedit", true}, {".iedit", false},
        {"profile", false}, {"x.iedit.bak", false}} {
        check(t, "macroNamed "+c.name, macroNamed(c.name), c.ok)
    }
    check(t, "ELF is a program", macroBinary([]byte("\x7fELF\x02\x01")), true)
    check(t, "NUL is a program", macroBinary([]byte("ab\x00c")), true)
    check(t, "text is not", macroBinary([]byte("set stay on\n")), false)
    writeFile(t, "f.txt", "a\n")
    sh := "#!/bin/sh\necho 'MSG the macro ran'\nread r\n"
    os.WriteFile("prof", []byte(sh), 0o755)
    os.WriteFile("prof.iedit", []byte(sh), 0o755)
    v := loadFile("f.txt", false)
    v.msgs = nil
    runProfile(v, "prof")
    check(t, "not named as a macro", strings.Join(v.msgs, " | "),
        "Profile prof not run: it is a macro, and a macro's name ends .iedit or .xedit")
    v.msgs = nil
    runProfile(v, "prof.iedit")
    check(t, "named as a macro", strings.Join(v.msgs, " | "), "the macro ran")
    // (a list of commands may have any name)
    writeFile(t, "cmds", "msg a list of commands\n")
    v.msgs = nil
    runProfile(v, "cmds")
    check(t, "a list of commands", strings.Join(v.msgs, " | "), "a list of commands")
}
