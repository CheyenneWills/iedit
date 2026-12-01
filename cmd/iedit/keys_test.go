package main

import (
    "os"
    "strings"
    "testing"
)

func TestKeyName(t *testing.T) {
    for _, k := range []string{"C-A", "A-S", "A-1", "F1", "S-F12", "ENTER", "PGDN", "C-]",
        "C-SPACE", "A-S,A-1", "C-X,C-S", "F5,UP"} {
        if e := keyName(k); e != "" {
            t.Errorf("keyName(%q) = %q", k, e)
        }
    }
    for _, k := range []string{"", "Q", "C-1", "F13", "F0", "S-F", "A-", "CTRL-A", "A-S,A-1,A-2",
        "A-S,ESC", "ESC,A-1", "A-S,", "PF1"} {
        if keyName(k) == "" {
            t.Errorf("keyName(%q) accepted", k)
        }
    }
}

func TestQuitRC(t *testing.T) {
    for _, c := range []struct {
        s   string
        rc  int
        ok  bool
    }{{"", 0, true}, {" 7 ", 7, true}, {"-1", -1, true}, {"five", 0, false}, {"1 2", 0, false}} {
        if rc, ok := quitRC(c.s); rc != c.rc || ok != c.ok {
            t.Errorf("quitRC(%q) = %d, %v", c.s, rc, ok)
        }
    }
    if -1&255 != 255 {
        t.Error("-1 is not 255")
    }
}

func TestFKeyCanon(t *testing.T) {
    for in, want := range map[string]string{"PF1": "F1", "PF12": "F12", "PF13": "S-F1", "PF24": "S-F12",
        "F13": "S-F1", "F24": "S-F12", "F5": "F5", "S-F5": "S-F5", "PF25": "PF25", "PF0": "PF0",
        "PF05": "PF05", "F25": "F25", "PFX": "PFX", "A-S,PF2": "A-S,F2"} {
        check(t, "canonKeyName "+in, canonKeyName(in), want)
    }
    ut(t)
    v := aview(t, repeatLines(3, "a"))
    _, ok := setCommand(v, "KEYDEF PF5 ; top")
    check(t, "KEYDEF PF5", qKeyText(v, "F5"), "F5 KEYDEF ; top")
    setCommand(v, "KEY F14 COMMAND bottom")
    check(t, "KEY F14", qKeyText(v, "PF14"), "S-F2 COMMAND bottom")
    check(t, "ok", ok, true)
    setCommand(v, "F7 next 3")
    check(t, "SET F7", pfshow(v, "PF7"), "BEFORE next 3")
    r, _ := queryGet(v, "F7")
    check(t, "QUERY F7", r.title+" "+strings.Join(r.vals, " "), "F7 BEFORE next 3")
}

func qKeyText(v *View, k string) string {
    r, _ := queryGet(v, "KEY "+k)
    return strings.Join(r.vals, " ")
}

func TestKeyModified(t *testing.T) {
    for seq, want := range map[string]string{"[1;2A": "S-UP", "[1;5A": "C-UP", "[1;5H": "C-HOME",
        "[1;3F": "A-END", "[1;4D": "A-S-LEFT", "[3;6~": "C-S-DEL", "[6;5~": "C-PGDN", "[2;7~": "C-A-INS",
        "[15;5~": "C-F5", "[1;2P": "S-F1", "[24;2~": "S-F12", "[1;9A": "A-UP", "[1;1A": "UP",
        "[9;5~": "", "[1;5Z": "", "[2;5A": ""} {
        k, ok := keyModSeq(seq)
        if !ok {
            k = ""
        }
        check(t, "keyModSeq "+seq, k, want)
    }
    for k, want := range map[string]string{"C-UP": "UP", "C-S-HOME": "HOME", "S-F5": "S-F5",
        "C-S-F5": "S-F5", "C-F5": "F5", "A-X": "A-X", "UP": "UP", "C-A": "C-A"} {
        check(t, "keyPlain "+k, keyPlain(k), want)
    }
    for k, want := range map[string]string{"S-C-UP": "C-S-UP", "a-c-del": "C-A-DEL", "C-PGDN,UP": "C-PGDN,UP"} {
        check(t, "canonKeyName "+k, canonKeyName(upper(k)), want)
    }
    for _, k := range []string{"C-UP", "C-A-S-PGDN", "A-F12", "S-INS"} {
        check(t, "keyNamed "+k, keyNamed(k), true)
    }
    for _, k := range []string{"C-C-UP", "S-F13", "C-UPP"} {
        check(t, "not keyNamed "+k, keyNamed(k), false)
    }
}

// The function keys are F1..F24 first, XEDIT's PF1..PF24 too: SET, QUERY,
// EXTRACT, SOS and HELP take either, and answer by the name asked for.
func TestFunctionKeyNames(t *testing.T) {
    ut(t)
    v := aview(t, []string{"a", "b"})
    bc(v, "set f5 top")
    check(t, "QUERY F5", q(v, "f5"), "F5 BEFORE top")
    check(t, "QUERY PF5", q(v, "pf5"), "PF5 BEFORE top")
    check(t, "QUERY PF lists them, as XEDIT's", strings.Contains(q(v, "pf"), "PF PF05 BEFORE top"), true)
    check(t, "QUERY F alone: no list", strings.HasPrefix(q(v, "f"), "ERROR Invalid QUERY operand: F"), true)
    for _, x := range []string{"F5", "PF5"} {
        v.msgs = nil
        command(v, "extract /"+x+"/", false, "")
        check(t, "EXTRACT /"+x+"/", strings.Join(v.msgs, " "), lower(x)+".0=2 "+lower(x)+".1=BEFORE "+lower(x)+".2=top")
    }
    _, ok := command(v, "sos f5", false, "")
    check(t, "SOS F5", ok, true)
    v.msgs = nil
    _, ok = command(v, "sos f20", false, "")
    check(t, "SOS F20 (Shift-F8): as XEDIT's SOS PF20", ok, true)
    b, err := os.ReadFile("docs/iedit.help")
    if err != nil {
        t.Fatal(err)
    }
    lines := strings.Split(string(b), "\n")
    for _, h := range []string{"F5", "pf5", "F", "PF", "F24"} {
        e, ok := helpEntry(lines, helpEntryName(h), "SET")
        check(t, "HELP SET "+h, ok && strings.Contains(strings.Join(e, " "), "What function key n does"), true)
    }
    check(t, "HELP SET F25 is no key", helpEntryName("F25"), "F25")
    check(t, "fName", fName("PF13")+" "+fName("PA1")+" "+fName("ENTER"), "F13 PA1 ENTER")
}
