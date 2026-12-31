package screen_test

import (
    "fmt"
    "os"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/testkit"
    "iedit/internal/utils"
)

func TestKeyName(t *testing.T) {
    for _, k := range []string{"C-A", "A-S", "A-1", "F1", "S-F12", "ENTER", "PGDN", "C-]",
        "C-SPACE", "A-S,A-1", "C-X,C-S", "F5,UP", "A-L,A-H,A-X", "C-X,C-K,C-A,F1"} {
        if e := screen.KeyName(k); e != "" {
            t.Errorf("keyName(%q) = %q", k, e)
        }
    }
    for _, k := range []string{"", "Q", "C-1", "F13", "F0", "S-F", "A-", "CTRL-A", "A-S,A-1,Q",
        "A-S,ESC", "ESC,A-1", "A-L,ESC,A-X", "A-S,", "A-S,,A-1", "PF1"} {
        if screen.KeyName(k) == "" {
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
        if rc, ok := editor.QuitRC(c.s); rc != c.rc || ok != c.ok {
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
        "PF05": "F5", "F05": "F5", "F25": "F25", "PFX": "PFX", "A-S,PF2": "A-S,F2"} {
        testkit.Check(t, "canonKeyName "+in, screen.CanonKeyName(in), want)
    }
    testkit.Ut(t)
    v := testkit.Aview(t, testkit.RepeatLines(3, "a"))
    _, ok := commands.SetCommand(v, "KEYDEF PF5 ; top")
    testkit.Check(t, "KEYDEF PF5", qKeyText(v, "F5"), "F5 KEYDEF ; top")
    commands.SetCommand(v, "KEY F14 COMMAND bottom")
    testkit.Check(t, "KEY F14", qKeyText(v, "PF14"), "S-F2 COMMAND bottom")
    testkit.Check(t, "ok", ok, true)
    commands.SetCommand(v, "F7 next 3")
    testkit.Check(t, "SET F7", testkit.Pfshow(v, "PF7"), "BEFORE next 3")
    r, _ := commands.QueryGet(v, "F7")
    testkit.Check(t, "QUERY F7", r.Title+" "+strings.Join(r.Vals, " "), "F7 BEFORE next 3")
}

// SET KEY ... COMMAND and SET KEYDEF take SET Fn's modes (BEFORE, AFTER,
// ONLY, IGNORE; ONLY when none is given), QUERY KEY shows them and takes
// them back, and a key can be TABKEY, NULLKEY or COPYKEY.
func TestKeyModes(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, testkit.RepeatLines(3, "a"))
    for _, c := range []struct{ set, want string }{
        {"KEY C-T COMMAND BEFORE top", "C-T COMMAND BEFORE top"},
        {"KEY C-T COMMAND after top", "C-T COMMAND AFTER top"},
        {"KEY C-T COMMAND top", "C-T COMMAND top"},
        {"KEY C-T COMMAND ONLYX", "C-T COMMAND ONLYX"},
        {"KEYDEF C-T IGNORE ; top; next", "C-T KEYDEF IGNORE ; top; next"},
        {"KEYDEF C-T ; top", "C-T KEYDEF ; top"},
        {"KEY C-T COMMAND tabkey", "C-T COMMAND TABKEY"},
    } {
        _, ok := commands.SetCommand(v, c.set)
        testkit.Check(t, "SET "+c.set, fmt.Sprint(ok, " ", qKeyText(v, "C-T")), "true "+c.want)
    }
    commands.SetCommand(v, "KEY CMDLINE C-T COMMAND ONLY ?")
    testkit.Check(t, "a mode in a context", testkit.Q(v, "key cmdline c-t"), "KEY CMDLINE C-T COMMAND ONLY ?")
    // (what QUERY KEY shows, given back, is the same setting)
    commands.SetCommand(v, "KEY C-T")
    commands.SetCommand(v, "KEY C-T COMMAND AFTER top")
    commands.SetCommand(v, "KEY "+qKeyText(v, "C-T"))
    testkit.Check(t, "QUERY KEY given back", qKeyText(v, "C-T"), "C-T COMMAND AFTER top")
    km := screen.KeymapOf(v)
    testkit.Check(t, "the mode kept", km.CmdMode("C-T"), "AFTER")
    commands.SetCommand(v, "KEY C-T COMMAND top")
    testkit.Check(t, "no mode: ONLY", km.CmdMode("C-T"), "ONLY")
    _, ok := commands.SetCommand(v, "KEY C-T COMMAND BEFORE")
    testkit.Check(t, "a mode and no command", fmt.Sprint(ok, " ", testkit.MsgOf(v)), "false Missing operand(s)")
}

func qKeyText(v *editor.View, k string) string {
    r, _ := commands.QueryGet(v, "KEY "+k)
    return strings.Join(r.Vals, " ")
}

func TestKeyModified(t *testing.T) {
    for seq, want := range map[string]string{"[1;2A": "S-UP", "[1;5A": "C-UP", "[1;5H": "C-HOME",
        "[1;3F": "A-END", "[1;4D": "A-S-LEFT", "[3;6~": "C-S-DEL", "[6;5~": "C-PGDN", "[2;7~": "C-A-INS",
        "[15;5~": "C-F5", "[1;2P": "S-F1", "[24;2~": "S-F12", "[1;9A": "A-UP", "[1;1A": "UP",
        "[9;5~": "", "[1;5Z": "", "[2;5A": ""} {
        k, ok := screen.KeyModSeq(seq)
        if !ok {
            k = ""
        }
        testkit.Check(t, "keyModSeq "+seq, k, want)
    }
    for k, want := range map[string]string{"C-UP": "UP", "C-S-HOME": "HOME", "S-F5": "S-F5",
        "C-S-F5": "S-F5", "C-F5": "F5", "A-X": "A-X", "UP": "UP", "C-A": "C-A"} {
        testkit.Check(t, "keyPlain "+k, screen.KeyPlain(k), want)
    }
    for k, want := range map[string]string{"S-C-UP": "C-S-UP", "a-c-del": "C-A-DEL", "C-PGDN,UP": "C-PGDN,UP"} {
        testkit.Check(t, "canonKeyName "+k, screen.CanonKeyName(utils.Upper(k)), want)
    }
    for _, k := range []string{"C-UP", "C-A-S-PGDN", "A-F12", "S-INS"} {
        testkit.Check(t, "keyNamed "+k, screen.KeyNamed(k), true)
    }
    for _, k := range []string{"C-C-UP", "S-F13", "C-UPP"} {
        testkit.Check(t, "not keyNamed "+k, screen.KeyNamed(k), false)
    }
}

// The function keys are F1..F24 first, XEDIT's PF1..PF24 too: SET, QUERY,
// EXTRACT, SOS and HELP take either, and answer by the name asked for.
func TestFunctionKeyNames(t *testing.T) {
    testkit.Ut(t)
    v := testkit.Aview(t, []string{"a", "b"})
    testkit.Bc(v, "set f5 top")
    testkit.Check(t, "QUERY F5", testkit.Q(v, "f5"), "F5 BEFORE top")
    testkit.Check(t, "QUERY PF5", testkit.Q(v, "pf5"), "PF5 BEFORE top")
    testkit.Check(t, "QUERY PF lists them, as XEDIT's", strings.Contains(testkit.Q(v, "pf"), "PF PF05 BEFORE top"), true)
    testkit.Check(t, "QUERY F alone: no list", strings.HasPrefix(testkit.Q(v, "f"), "ERROR Invalid QUERY operand: F"), true)
    for _, x := range []string{"F5", "PF5"} {
        v.Msgs = nil
        editor.Command(v, "extract /"+x+"/", false, "")
        testkit.Check(t, "EXTRACT /"+x+"/", strings.Join(v.Msgs, " "), utils.Lower(x)+".0=2 "+utils.Lower(x)+".1=BEFORE "+utils.Lower(x)+".2=top")
    }
    _, ok := editor.Command(v, "sos f5", false, "")
    testkit.Check(t, "SOS F5", ok, true)
    v.Msgs = nil
    _, ok = editor.Command(v, "sos f20", false, "")
    testkit.Check(t, "SOS F20 (Shift-F8): as XEDIT's SOS PF20", ok, true)
    b, err := os.ReadFile("docs/iedit.help")
    if err != nil {
        t.Fatal(err)
    }
    lines := strings.Split(string(b), "\n")
    for _, h := range []string{"F5", "pf5", "F", "PF", "F24"} {
        e, ok := commands.HelpEntry(lines, commands.HelpEntryName(h), "SET")
        testkit.Check(t, "HELP SET "+h, ok && strings.Contains(strings.Join(e, " "), "What function key n does"), true)
    }
    testkit.Check(t, "HELP SET F25 is no key", commands.HelpEntryName("F25"), "F25")
    testkit.Check(t, "fName", editor.FName("PF13")+" "+editor.FName("PA1")+" "+editor.FName("ENTER"), "F13 PA1 ENTER")
}

// Shift-Tab is S-TAB, BTAB and SHIFT-TAB being other names for it; Tab
// and Shift-Tab go field by field everywhere, the text too.
func TestShiftTabNames(t *testing.T) {
    testkit.Ut(t)
    for _, k := range []string{"S-TAB", "BTAB", "SHIFT-TAB"} {
        testkit.Check(t, k+" is S-TAB", screen.CanonKeyName(k), "S-TAB")
    }
    v := testkit.Aview(t, []string{"a"})
    testkit.Check(t, "Tab in the text", testkit.Q(v, "key filearea tab"), "KEY FILEAREA TAB FIELDNEXT")
    testkit.Check(t, "BTAB in the text", testkit.Q(v, "key filearea btab"), "KEY FILEAREA S-TAB FIELDPREV")
    testkit.Bc(v, "set key btab command top")
    testkit.Check(t, "SET KEY BTAB sets S-TAB", testkit.Q(v, "key s-tab"), "KEY S-TAB COMMAND top")
}
