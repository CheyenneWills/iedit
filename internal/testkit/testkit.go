// What the unit tests share: setting the editor up, views, commands,
// queries and comparisons.

package testkit

// Unit tests of blocks (MARK and the commands on them), the clipboard,
// TAG and SET HIGHLIGHT, some shared helpers, and JSON -- ported from the
// Icon version's unit tests.

import (
    "fmt"
    "os"
    "os/exec"
    "path/filepath"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/syntax"
    "iedit/internal/tables"
    "iedit/internal/utils"
)

// Bc runs command c in v with the cursor at at (nil: on the command
// line), as one step: the lines joined, or "ERROR message".
func Bc(v *editor.View, c string, at ...int) string {
    v.Aidpos = at
    if len(at) == 0 {
        v.Aidpos = nil
    }
    v.Msgs = nil
    editor.BeginStep(v)
    _, ok := editor.Command(v, c, false, "")
    editor.EndStep(v)
    if !ok {
        return "ERROR " + MsgOf(v)
    }
    return Joined(v)
}

// InternalClip keeps the clipboard the editor's own during the test.
func InternalClip(t *testing.T) {
    mode := commands.ClipMode
    commands.ClipMode = "INTERNAL"
    t.Cleanup(func() { commands.ClipMode, commands.Clipboard = mode, nil; commands.ResetBlock() })
}

// MarkEnds marks a block of kind from line l1 column c1 to l2 c2.
func MarkEnds(v *editor.View, kind string, l1, c1, l2, c2 int) {
    commands.SetBlock(v, kind, l1, c1, l2, c2)
}

// CursorCol is the column of the file the cursor is in, or -1.
func CursorCol(v *editor.View) int {
    if v.Cursor == nil || v.Cursor.Kind != "FIELD" {
        return -1
    }
    return v.Cursor.Off
}

func RepeatLines(n int, s string) []string {
    l := make([]string, n)
    for i := range l {
        l[i] = s
    }
    return l
}

// Step runs f as one step for UNDO.
func Step(v *editor.View, f func()) {
    editor.BeginStep(v)
    f()
    editor.EndStep(v)
}

// Pfshow is attention key k's definition in view v's file.
func Pfshow(v *editor.View, k string) string {
    d := editor.KeysOf(v)[k]
    if d == nil {
        return "undefined"
    }
    return d.Mode + " " + d.Str
}

// Press presses attention key key with cmd on the command line:
// "line|command line".
func Press(v *editor.View, key, cmd string) string {
    v.Cmdtext = cmd
    commands.HandleAid(v, &editor.Aid{Key: key, Row: 1, Col: 1})
    return utils.Itoa(v.Cur) + "|" + v.Cmdtext
}

// HasMsg: is there a message in ms with s in it?
func HasMsg(ms []string, s string) bool {
    for _, m := range ms {
        if strings.Contains(m, s) {
            return true
        }
    }
    return false
}

func WriteFile(t *testing.T, name, s string) {
    t.Helper()
    if err := os.WriteFile(name, []byte(s), 0o644); err != nil {
        t.Fatal(err)
    }
}

// HelpHere makes the help read the source tree's docs (not an installed
// copy's).
func HelpHere(t *testing.T) {
    d, _ := os.Getwd()
    old := config.ProgDirCache
    config.ProgDirCache = d
    t.Setenv("IEDIT_CONFIG_PATH", t.TempDir())
    t.Cleanup(func() { config.ProgDirCache = old })
}

// CmdOK runs command c: what view v then is (as f says), or the message.
func CmdOK(v *editor.View, c string, f func() string) string {
    if _, ok := editor.Command(v, c, false, ""); !ok {
        return MsgOf(v)
    }
    return f()
}

func CmdName(e *editor.CmdEntry) string {
    if e == nil {
        return "(none)"
    }
    return e.Name
}

func Jdec(t *testing.T, s string) interface{} {
    t.Helper()
    x, ok := utils.JsonDecode(s)
    if !ok {
        t.Fatalf("bad JSON: %s", s)
    }
    return x
}

// GitSandbox runs git commands in a new repository of its own, with no
// configuration of the user's.
func GitSandbox(t *testing.T) (string, func(args ...string)) {
    t.Helper()
    if _, err := exec.LookPath("git"); err != nil {
        t.Skip("no git")
    }
    d := t.TempDir()
    t.Setenv("HOME", d)
    t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
    t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
    for _, k := range []string{"AUTHOR", "COMMITTER"} {
        t.Setenv("GIT_"+k+"_NAME", "T")
        t.Setenv("GIT_"+k+"_EMAIL", "t@example.invalid")
    }
    run := func(args ...string) {
        c := exec.Command("git", append([]string{"-C", d}, args...)...)
        if out, err := c.CombinedOutput(); err != nil {
            t.Fatalf("git %v: %v %s", args, err, out)
        }
    }
    run("init", "-q", "-b", "main")
    return d, run
}

func FileText(name string) string {
    b, err := os.ReadFile(name)
    if err != nil {
        return "(missing)"
    }
    return string(b)
}

// SynTestLoad loads grammar text g.
func SynTestLoad(t *testing.T, g string) *syntax.Syntax {
    t.Helper()
    f := filepath.Join(t.TempDir(), "t.syn")
    os.WriteFile(f, []byte(g), 0644)
    syntax.Errors = nil
    syn, ok := syntax.Load(f, nil)
    if !ok || len(syntax.Errors) > 0 {
        t.Fatalf("grammar not loaded: %v", syntax.Errors)
    }
    return syn
}

// SynTestRuns is line's runs as "text=CLASS ...".
func SynTestRuns(syn *syntax.Syntax, line, state string) (string, string) {
    runs, st, _ := syntax.Line(syn, line, state)
    var l []string
    for _, r := range runs {
        l = append(l, line[r.Off-1:r.Off-1+r.N]+"="+r.Attr)
    }
    return strings.Join(l, " "), st
}

// Ut starts a test: the editor's state as it begins, journals in a
// directory of the test's own, the grammars in the source tree.
func Ut(t *testing.T) {
    t.Helper()
    t.Setenv("IEDIT_SYNTAX", "syntax")
    t.Setenv("XDG_STATE_HOME", t.TempDir())
    tables.Init()
    editor.Scr.Rows, editor.Scr.Cols = 24, 80        // (page sizes need a screen size)
    editor.RecoverBuf, commands.PutBuffer = nil, nil // (left by other tests)
    editor.CanonCache = map[string]string{}          // (relative names, from other directories)
}

// Check compares got with want (as they print).
func Check(t *testing.T, desc string, got, want any) {
    t.Helper()
    if fmt.Sprint(got) != fmt.Sprint(want) {
        t.Errorf("%s: got %q, want %q", desc, fmt.Sprint(got), fmt.Sprint(want))
    }
}

// LastMsg is a command's result: "ok" if it succeeded, else its last
// message.
func LastMsg(v *editor.View, ok bool) string {
    if ok {
        return "ok"
    }
    if len(v.Msgs) == 0 {
        return "(no message)"
    }
    return v.Msgs[len(v.Msgs)-1]
}

// MsgOf is the last message (after a command that gives one).
func MsgOf(v *editor.View) string {
    if len(v.Msgs) == 0 {
        return ""
    }
    return v.Msgs[len(v.Msgs)-1]
}

// Aview is a view of lines, its current line the first.
func Aview(t *testing.T, lines []string) *editor.View {
    t.Helper()
    v := editor.LoadFile("/nonexistent/target_test", false)
    if v == nil {
        t.Fatal("no view")
    }
    v.Fd.Lines = MakeLines(lines)
    v.Msgs = nil
    v.Cur = 1
    return v
}

// Findt is target s found from line cur: "line rc" ("- 2" if not).
func Findt(v *editor.View, s string, cur int) string {
    v.Cur = cur
    t, ok := editor.TgtScan(utils.Scan(s))
    if !ok {
        return "ERROR " + editor.TgtError
    }
    r := editor.FindTarget(v, t)
    if r.Line < 0 {
        return "- " + utils.Itoa(r.Rc)
    }
    return utils.Itoa(r.Line) + " " + utils.Itoa(r.Rc)
}

// Joined is a view's lines joined with |.
func Joined(v *editor.View) string {
    var l []string
    for _, x := range v.Fd.Lines {
        l = append(l, x.Text)
    }
    return strings.Join(l, "|")
}

// Chg is CHANGE s's result: the lines joined, or "ERROR message".
func Chg(v *editor.View, s string) string {
    if _, ok := commands.CmdChange(v, s); !ok {
        return "ERROR " + MsgOf(v)
    }
    return Joined(v)
}

// MakeLines is line records for the strings in texts, at selection level 0.
func MakeLines(texts []string) []*editor.Line {
    l := make([]*editor.Line, len(texts))
    for i, t := range texts {
        l[i] = &editor.Line{Text: t}
    }
    return l
}

// TestMain sets the tests up as they start, and runs them.
func TestMain(m *testing.M) int {
    if err := os.Chdir("../.."); err != nil {
        panic(err)
    }
    // (not what this machine has in /etc/iedit: TestSysConfDir sets
    // its own)
    config.SysConfDirX = "/nonexistent/iedit-test-sysconf"
    // (as -nosys: not what this machine has in /etc/iedit;
    // TestSysConfDir turns it off for itself)
    config.Nosys = true
    return m.Run()
}

// Q is QUERY s's messages joined with " | ", or "ERROR message".
func Q(v *editor.View, s string) string {
    v.Msgs = nil
    if _, ok := commands.CmdQuery(v, s); !ok {
        return "ERROR " + MsgOf(v)
    }
    return strings.Join(v.Msgs, " | ")
}

// CursorLine is the line of the file the cursor is in (a field's), or
// -1.
func CursorLine(v *editor.View) int {
    if v.Cursor == nil || v.Cursor.Kind != "FIELD" {
        return -1
    }
    return v.Cursor.Id.L
}

// pfx types prefix commands (line, text, on a shadow line) as one
// attention: the lines joined.
type Pin struct {
    L      int
    Text   string
    Shadow bool
}

func Pfx(v *editor.View, inputs ...Pin) string {
    var l []editor.PrefixIn
    for _, x := range inputs {
        l = append(l, editor.PrefixIn{L: x.L, Text: strings.ToUpper(x.Text), Shadow: x.Shadow, Row: 5})
    }
    v.Msgs = nil
    commands.PrefixInput(v, l, true)
    return Joined(v)
}
