// The profile.
//
// A profile whose first line starts with #! is a macro.  Otherwise it is
// a plain file of commands, one per line.  Blank lines, and lines
// starting with #, * or /*, are ignored.  A line may also be written the
// way a Rexx profile writes commands -- 'SET CASE M I'; -- and the quotes
// and semicolon are removed.
//
// The profile is the file named by -p (or by the PROFILE option of the
// IEDIT command), else $IEDIT_PROFILE, else the first profile.iedit (or
// profile.xedit) in the configuration search path, else the macro
// PROFILE; -noprof skips it.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package macro

import (
    "os"
    "path/filepath"
    "strings"

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/fuzzy"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// ProfileName is the profile file.
func ProfileName(opt string) string {
    if opt != "" {
        if utils.FileExists(opt) {
            return opt
        }
        if m, ok := File(opt); ok {
            return m
        }
        return opt
    }
    for _, e := range []string{"IEDIT_PROFILE", "XEDIT_PROFILE"} {
        if f := os.Getenv(e); f != "" {
            return f
        }
    }
    for _, d := range config.ConfigPath() {
        if f := confProfile(d); f != "" {
            return f
        }
    }
    if m, ok := File("PROFILE"); ok {
        return m
    }
    return ""
}

func RunProfile(v *editor.View, name string) (string, bool) { return RunProfileArgs(v, name, "") }

// RunProfileArgs runs the profile for view v; returns "QUIT" or
// "CANCEL" if the profile gave one of those.
func RunProfileArgs(v *editor.View, name, args string) (string, bool) {
    if name == "" {
        return editor.Succeed()
    }
    data, err := os.ReadFile(name)
    if err != nil {
        editor.MsgUTF8(v, "Cannot open the profile "+name)
        return editor.Succeed()
    }
    rs, rp := screen.RingSwitch, screen.RingSwitchPos
    screen.RingSwitch, screen.RingSwitchPos = nil, nil
    res := ""
    lines := utils.SplitLines(string(data))
    // (a macro only by its name: NAME.iedit or NAME.xedit; one that looks
    // like a macro but is not named as one is not run at all)
    isMacro := macroLooks(lines) || Binary(data)
    if isMacro && !Named(name) {
        editor.MsgUTF8(v, "Profile "+name+" not run: it is a macro, and a macro's name ends .iedit or .xedit")
        screen.RingSwitch, screen.RingSwitchPos = rs, rp
        return editor.Succeed()
    }
    if isMacro {
        a := args
        if a == "" {
            a = v.Fname
        }
        r, _ := RunMacro(v, name, name, a)
        if r == "QUIT" || r == "CANCEL" {
            res = r
        }
        screen.RingSwitch, screen.RingSwitchPos = rs, rp
        return res, true
    }
    // a list of commands, in sections: [startup]'s the first time a
    // profile runs (before the rest); then the others as they come --
    // [all] (and what is before any section), and [file ...] and [syntax
    // ...] for the files they match; INHERIT runs the next profile down
    // the search order there
    first := !ProfileStarted
    ProfileStarted = true
    stack := []string{editor.Canonical(name)}
    if first {
        res = profileLines(v, name, lines, 1, args, &stack)
    }
    if res == "" {
        res = profileLines(v, name, lines, 2, args, &stack)
    }
    screen.RingSwitch, screen.RingSwitchPos = rs, rp
    return res, true
}

// profileLines runs the lines of profile name: pass 1 its [startup]
// sections, pass 2 the others (those for view v's file); "QUIT" or
// "CANCEL" if a command gave it.  stack is the profiles being run, so
// INHERIT does not run one again.
func profileLines(v *editor.View, name string, lines []string, pass int, args string, stack *[]string) string {
    on := pass == 2 // (what is before any section is [all]'s)
    for n, line := range lines {
        if kind, ws, ok := profileSection(line); ok {
            switch kind {
            case "STARTUP":
                on = pass == 1
            case "ALL":
                on = pass == 2
            case "FILE":
                on = pass == 2 && profileFileMatch(v, ws)
            case "SYNTAX":
                on = pass == 2 && profileSyntaxMatch(v, ws)
            case "DIR":
                on = pass == 2 && profileDirMatch(name, ws)
            default:
                on = false
                if pass == 2 {
                    editor.MsgUTF8(v, name+" line "+utils.Itoa(n+1)+": unknown section ["+kind+"]: [startup], [all], [file pattern ...], [syntax name ...] or [dir path ...]")
                }
            }
            continue
        }
        cmd, ok := ProfileCommand(line)
        if !ok {
            continue
        }
        // (INHERIT: in pass 1 wherever it is, for the next profile's
        // [startup]; in pass 2 where its section applies)
        if utils.Upper(utils.TrimBoth(cmd)) == "INHERIT" {
            if pass == 1 || on {
                if r := profileInherit(v, name, n+1, pass, args, stack); r != "" {
                    return r
                }
            }
            continue
        }
        if !on {
            continue
        }
        before := len(v.Msgs)
        // (the profile is UTF-8; a command is in the file's characters,
        // as one typed or from a macro is)
        editor.NoImpMacro = true
        r, ok := editor.Command(v, editor.FromUTF8Or(v, cmd), false, "")
        editor.NoImpMacro = false
        if ok {
            if r == "QUIT" || r == "CANCEL" {
                return r
            }
        } else if len(v.Msgs) > before {
            v.Msgs[len(v.Msgs)-1] = name + " line " + utils.Itoa(n+1) + ": " + v.Msgs[len(v.Msgs)-1]
        }
    }
    return ""
}

// profileInherit: INHERIT on line n of profile name -- the profile after
// it in the search order run there (its pass), unless it is already being
// run.
func profileInherit(v *editor.View, name string, n, pass int, args string, stack *[]string) string {
    next := ProfileNext(name)
    if next == "" {
        return ""
    }
    cn := editor.Canonical(next)
    for _, x := range *stack {
        if x == cn {
            if pass == 2 {
                editor.MsgUTF8(v, name+" line "+utils.Itoa(n)+": INHERIT: "+next+" is already being run")
            }
            return ""
        }
    }
    data, err := os.ReadFile(next)
    if err != nil {
        if pass == 2 {
            editor.MsgUTF8(v, name+" line "+utils.Itoa(n)+": INHERIT: cannot open "+next)
        }
        return ""
    }
    lines := utils.SplitLines(string(data))
    // (a macro inherited runs with the rest, in pass 2)
    isMacro := macroLooks(lines) || Binary(data)
    if isMacro && !Named(next) {
        if pass == 2 {
            editor.MsgUTF8(v, name+" line "+utils.Itoa(n)+": INHERIT: "+next+" not run: it is a macro, and a macro's name ends .iedit or .xedit")
        }
        return ""
    }
    if isMacro {
        if pass == 1 {
            return ""
        }
        a := args
        if a == "" {
            a = v.Fname
        }
        r, _ := RunMacro(v, next, next, a)
        if r == "QUIT" || r == "CANCEL" {
            return r
        }
        return ""
    }
    *stack = append(*stack, cn)
    defer func() { *stack = (*stack)[:len(*stack)-1] }()
    return profileLines(v, next, lines, pass, args, stack)
}

// profiles is every profile there is, in the order the profile is looked
// for (profileName takes the first): $IEDIT_PROFILE (or $XEDIT_PROFILE),
// profile.iedit in the configuration path, then the macro PROFILE.
func profiles() []string {
    var l []string
    seen := map[string]bool{}
    add := func(f string) {
        if f != "" && utils.FileExists(f) && !seen[editor.Canonical(f)] {
            seen[editor.Canonical(f)] = true
            l = append(l, f)
        }
    }
    for _, e := range []string{"IEDIT_PROFILE", "XEDIT_PROFILE"} {
        add(os.Getenv(e))
    }
    for _, d := range config.ConfigPath() {
        add(confProfile(d))
    }
    if m, ok := File("PROFILE"); ok {
        add(m)
    }
    return l
}

// ProfileNext is the profile after name in the order they are looked for
// ("" if none): the one that would be used if name were not there.
func ProfileNext(name string) string {
    l := profiles()
    cn := editor.Canonical(name)
    for i, f := range l {
        if editor.Canonical(f) == cn {
            if i+1 < len(l) {
                return l[i+1]
            }
            return ""
        }
    }
    // (a profile given with -p or (PROFILE is not in the order: the
    // first that is comes next)
    if len(l) > 0 {
        return l[0]
    }
    return ""
}

// ProfileStarted: a profile has run (its [startup] is not run again).
var ProfileStarted bool

// profileSection is a profile line's section, "[kind word ...]": its kind
// in upper case and its words.
func profileSection(line string) (string, []string, bool) {
    t := utils.TrimCBoth(line, utils.Cs(" \t"))
    if len(t) < 2 || t[0] != '[' || t[len(t)-1] != ']' {
        return "", nil, false
    }
    w := strings.Fields(t[1 : len(t)-1])
    if len(w) == 0 {
        return "", nil, true
    }
    return utils.Upper(w[0]), w[1:], true
}

// profileFileMatch: does view v's file match [file] patterns ps (as PICK
// has them: *.c, src/*, !*.txt to leave out; with a /, the path from
// the current directory, or a whole path)?
func profileFileMatch(v *editor.View, ps []string) bool {
    if v.Fd.Memory {
        return false
    }
    full := editor.Canonical(v.Fname)
    path := full
    if wd, err := os.Getwd(); err == nil {
        if r, err := filepath.Rel(editor.Canonical(wd), full); err == nil && !utils.RelOutside(r) {
            path = r
        }
    }
    name := editor.BasePart(full)
    in, any := false, false
    for _, p := range ps {
        if q, not := strings.CutPrefix(p, "!"); not {
            if profilePattern(q, path, full, name) {
                return false
            }
            continue
        }
        any = true
        in = in || profilePattern(p, path, full, name)
    }
    return in || !any
}

func profilePattern(p, path, full, name string) bool {
    if strings.HasPrefix(p, "/") {
        return fuzzy.GlobMatch(p, full)
    }
    return fuzzy.Pattern(p, path, name)
}

// profileDirMatch: is the editor's current directory one of the [dir]
// directories ds of profile name, or below one?  ~ is the home directory;
// a relative one (. too) is the profile's own directory's.
func profileDirMatch(name string, ds []string) bool {
    wd, err := os.Getwd()
    if err != nil {
        return false
    }
    wd = editor.Canonical(wd)
    base := filepath.Dir(name)
    if a, err := filepath.Abs(base); err == nil {
        base = a
    }
    for _, d := range ds {
        d = config.HomePath(d)
        if !filepath.IsAbs(d) {
            d = filepath.Join(base, d)
        }
        d = editor.Canonical(d)
        if wd == d || strings.HasPrefix(wd, strings.TrimSuffix(d, "/")+"/") {
            return true
        }
    }
    return false
}

// profileSyntaxMatch: is view v's file colored by one of the [syntax]
// grammars ns?
func profileSyntaxMatch(v *editor.View, ns []string) bool {
    syn := syntax.Of(v.Fd)
    if syn == nil || syn.Name == "" {
        return false
    }
    for _, n := range ns {
        if utils.Upper(n) == syn.Name {
            return true
        }
    }
    return false
}

// ProfileCommand is the command on a profile line, or fails for a blank
// or comment line.
func ProfileCommand(line string) (string, bool) {
    line = utils.TrimCBoth(line, utils.Cs(" \t"))
    if line == "" || line[0] == '#' || line[0] == '*' || strings.HasPrefix(line, "/*") {
        return "", false
    }
    // (a REXX-style line ends in ;)
    quoted := func(l string) bool {
        return len(l) >= 2 && (l[0] == '\'' || l[0] == '"') && l[len(l)-1] == l[0]
    }
    if line[len(line)-1] == ';' {
        // (against the command, or after a quoted one; after a blank it
        // is the command's: SET LINEND ON ;)
        if t := utils.TrimC(line[:len(line)-1], utils.Cs(" \t")); quoted(t) || t == line[:len(line)-1] {
            line = t
        }
    }
    // (REXX's strings, 'a' 'b'; else one quoted all round, quotes in it
    // kept: 'SET PF5 C/x/'y/')
    if s, ok := rexxStrings(line); ok {
        line = s
    } else if quoted(line) {
        line = line[1 : len(line)-1]
    }
    return line, true
}

// rexxStrings is line l as REXX reads a line of quoted strings: 'a' 'b'
// is "a b" (blanks between them one), 'it”s' is "it's"; false if l is
// not only quoted strings.
func rexxStrings(l string) (string, bool) {
    var b strings.Builder
    i := 0
    for n := 0; i < len(l); n++ {
        q := l[i]
        if q != '\'' && q != '"' {
            return "", false
        }
        if n > 0 {
            b.WriteByte(' ')
        }
        i++
        for {
            if i >= len(l) {
                return "", false // (not closed)
            }
            if l[i] == q {
                if i+1 < len(l) && l[i+1] == q {
                    b.WriteByte(q) // (doubled: the quote itself)
                    i += 2
                    continue
                }
                i++
                break
            }
            b.WriteByte(l[i])
            i++
        }
        for i < len(l) && (l[i] == ' ' || l[i] == '\t') {
            i++
        }
    }
    return b.String(), i > 0
}

// confProfile is configuration directory d's profile: profile.iedit, or
// profile.xedit ("" if neither).
func confProfile(d string) string {
    for _, n := range []string{"profile.iedit", "profile.xedit"} {
        if f := d + "/" + n; utils.FileExists(f) {
            return f
        }
    }
    return ""
}

func init() { commands.ProfileName = ProfileName }

func init() { commands.RunProfileArgs = RunProfileArgs }
