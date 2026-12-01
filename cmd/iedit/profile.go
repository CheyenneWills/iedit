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

package main

import (
    "os"
    "path/filepath"
    "strings"
)

// profileName is the profile file.
func profileName(opt string) string {
    if opt != "" {
        if fileExists(opt) {
            return opt
        }
        if m, ok := macroFile(opt); ok {
            return m
        }
        return opt
    }
    for _, e := range []string{"IEDIT_PROFILE", "XEDIT_PROFILE"} {
        if f := os.Getenv(e); f != "" {
            return f
        }
    }
    for _, d := range configPath() {
        if f := confProfile(d); f != "" {
            return f
        }
    }
    if m, ok := macroFile("PROFILE"); ok {
        return m
    }
    return ""
}

func runProfile(v *View, name string) (string, bool) { return runProfileArgs(v, name, "") }

// runProfileArgs runs the profile for view v; returns "QUIT" or
// "CANCEL" if the profile gave one of those.
func runProfileArgs(v *View, name, args string) (string, bool) {
    if name == "" {
        return succeed()
    }
    data, err := os.ReadFile(name)
    if err != nil {
        msgUTF8(v, "Cannot open the profile "+name)
        return succeed()
    }
    rs, rp := ringSwitch, ringSwitchPos
    ringSwitch, ringSwitchPos = nil, nil
    res := ""
    lines := splitLines(string(data))
    // (a macro only by its name: NAME.iedit or NAME.xedit; one that looks
    // like a macro but is not named as one is not run at all)
    isMacro := macroLooks(lines) || macroBinary(data)
    if isMacro && !macroNamed(name) {
        msgUTF8(v, "Profile "+name+" not run: it is a macro, and a macro's name ends .iedit or .xedit")
        ringSwitch, ringSwitchPos = rs, rp
        return succeed()
    }
    if isMacro {
        a := args
        if a == "" {
            a = v.fname
        }
        r, _ := runMacro(v, name, name, a)
        if r == "QUIT" || r == "CANCEL" {
            res = r
        }
        ringSwitch, ringSwitchPos = rs, rp
        return res, true
    }
    // a list of commands, in sections: [startup]'s the first time a
    // profile runs (before the rest); then the others as they come --
    // [all] (and what is before any section), and [file ...] and [syntax
    // ...] for the files they match; INHERIT runs the next profile down
    // the search order there
    first := !profileStarted
    profileStarted = true
    stack := []string{canonical(name)}
    if first {
        res = profileLines(v, name, lines, 1, args, &stack)
    }
    if res == "" {
        res = profileLines(v, name, lines, 2, args, &stack)
    }
    ringSwitch, ringSwitchPos = rs, rp
    return res, true
}

// profileLines runs the lines of profile name: pass 1 its [startup]
// sections, pass 2 the others (those for view v's file); "QUIT" or
// "CANCEL" if a command gave it.  stack is the profiles being run, so
// INHERIT does not run one again.
func profileLines(v *View, name string, lines []string, pass int, args string, stack *[]string) string {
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
                    msgUTF8(v, name+" line "+itoa(n+1)+": unknown section ["+kind+"]: [startup], [all], [file pattern ...], [syntax name ...] or [dir path ...]")
                }
            }
            continue
        }
        cmd, ok := profileCommand(line)
        if !ok {
            continue
        }
        // (INHERIT: in pass 1 wherever it is, for the next profile's
        // [startup]; in pass 2 where its section applies)
        if upper(trimBoth(cmd)) == "INHERIT" {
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
        before := len(v.msgs)
        // (the profile is UTF-8; a command is in the file's characters,
        // as one typed or from a macro is)
        noImpMacro = true
        r, ok := command(v, fromUTF8Or(v, cmd), false, "")
        noImpMacro = false
        if ok {
            if r == "QUIT" || r == "CANCEL" {
                return r
            }
        } else if len(v.msgs) > before {
            v.msgs[len(v.msgs)-1] = name + " line " + itoa(n+1) + ": " + v.msgs[len(v.msgs)-1]
        }
    }
    return ""
}

// profileInherit: INHERIT on line n of profile name -- the profile after
// it in the search order run there (its pass), unless it is already being
// run.
func profileInherit(v *View, name string, n, pass int, args string, stack *[]string) string {
    next := profileNext(name)
    if next == "" {
        return ""
    }
    cn := canonical(next)
    for _, x := range *stack {
        if x == cn {
            if pass == 2 {
                msgUTF8(v, name+" line "+itoa(n)+": INHERIT: "+next+" is already being run")
            }
            return ""
        }
    }
    data, err := os.ReadFile(next)
    if err != nil {
        if pass == 2 {
            msgUTF8(v, name+" line "+itoa(n)+": INHERIT: cannot open "+next)
        }
        return ""
    }
    lines := splitLines(string(data))
    // (a macro inherited runs with the rest, in pass 2)
    isMacro := macroLooks(lines) || macroBinary(data)
    if isMacro && !macroNamed(next) {
        if pass == 2 {
            msgUTF8(v, name+" line "+itoa(n)+": INHERIT: "+next+" not run: it is a macro, and a macro's name ends .iedit or .xedit")
        }
        return ""
    }
    if isMacro {
        if pass == 1 {
            return ""
        }
        a := args
        if a == "" {
            a = v.fname
        }
        r, _ := runMacro(v, next, next, a)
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
        if f != "" && fileExists(f) && !seen[canonical(f)] {
            seen[canonical(f)] = true
            l = append(l, f)
        }
    }
    for _, e := range []string{"IEDIT_PROFILE", "XEDIT_PROFILE"} {
        add(os.Getenv(e))
    }
    for _, d := range configPath() {
        add(confProfile(d))
    }
    if m, ok := macroFile("PROFILE"); ok {
        add(m)
    }
    return l
}

// profileNext is the profile after name in the order they are looked for
// ("" if none): the one that would be used if name were not there.
func profileNext(name string) string {
    l := profiles()
    cn := canonical(name)
    for i, f := range l {
        if canonical(f) == cn {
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

// profileStarted: a profile has run (its [startup] is not run again).
var profileStarted bool

// profileSection is a profile line's section, "[kind word ...]": its kind
// in upper case and its words.
func profileSection(line string) (string, []string, bool) {
    t := trimCBoth(line, cs(" \t"))
    if len(t) < 2 || t[0] != '[' || t[len(t)-1] != ']' {
        return "", nil, false
    }
    w := strings.Fields(t[1 : len(t)-1])
    if len(w) == 0 {
        return "", nil, true
    }
    return upper(w[0]), w[1:], true
}

// profileFileMatch: does view v's file match [file] patterns ps (as PICK
// has them: *.c, src/*, !*.txt to leave out; with a /, the path from
// the current directory, or a whole path)?
func profileFileMatch(v *View, ps []string) bool {
    if v.fd.memory {
        return false
    }
    full := canonical(v.fname)
    path := full
    if wd, err := os.Getwd(); err == nil {
        if r, err := filepath.Rel(canonical(wd), full); err == nil && !strings.HasPrefix(r, "..") {
            path = r
        }
    }
    name := basePart(full)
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
        return globMatch(p, full)
    }
    return fuzzyPattern(p, path, name)
}

// profileDirMatch: is the editor's current directory one of the [dir]
// directories ds of profile name, or below one?  ~ is the home directory;
// a relative one (. too) is the profile's own directory's.
func profileDirMatch(name string, ds []string) bool {
    wd, err := os.Getwd()
    if err != nil {
        return false
    }
    wd = canonical(wd)
    base := filepath.Dir(name)
    if a, err := filepath.Abs(base); err == nil {
        base = a
    }
    for _, d := range ds {
        d = homePath(d)
        if !filepath.IsAbs(d) {
            d = filepath.Join(base, d)
        }
        d = canonical(d)
        if wd == d || strings.HasPrefix(wd, strings.TrimSuffix(d, "/")+"/") {
            return true
        }
    }
    return false
}

// profileSyntaxMatch: is view v's file colored by one of the [syntax]
// grammars ns?
func profileSyntaxMatch(v *View, ns []string) bool {
    syn := v.fd.syntax
    if syn == nil || syn.name == "" {
        return false
    }
    for _, n := range ns {
        if upper(n) == syn.name {
            return true
        }
    }
    return false
}

// profileCommand is the command on a profile line, or fails for a blank
// or comment line.
func profileCommand(line string) (string, bool) {
    line = trimCBoth(line, cs(" \t"))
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
        if t := trimC(line[:len(line)-1], cs(" \t")); quoted(t) || t == line[:len(line)-1] {
            line = t
        }
    }
    if quoted(line) {
        line = line[1 : len(line)-1]
    }
    return line, true
}

// noImpMacro: while a list-of-commands profile's command runs, a command
// that is not the editor's is not taken for a macro's name (nor, with
// SET MACRO ON, is a macro looked for first): only MACRO name runs one.
var noImpMacro bool

// confProfile is configuration directory d's profile: profile.iedit, or
// profile.xedit ("" if neither).
func confProfile(d string) string {
    for _, n := range []string{"profile.iedit", "profile.xedit"} {
        if f := d + "/" + n; fileExists(f) {
            return f
        }
    }
    return ""
}
