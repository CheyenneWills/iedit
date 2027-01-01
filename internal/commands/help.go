// HELP: finding topics and entries in the help files, and showing them.

package commands

import (
    "os"
    "regexp"
    "sort"
    "strings"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// CmdHelp: HELP [[SET|QUERY|PREFIX] name].
func CmdHelp(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) > 0 && utils.Upper(w[0]) == "MENU" {
        w = w[1:]
    }
    if len(w) == 1 && utils.Upper(w[0]) == "TOPICS" {
        editor.Msg(v, "HELP topic shows one of these; HELP alone, the reference:")
        for _, t := range helpTopics() {
            editor.Msg(v, "  "+t)
        }
        for len(v.Msgs) <= v.Msgline {
            editor.Msg(v, "")
        }
        return editor.Succeed()
    }
    var lines []string
    // (where the lines come from, for their colors: a topic's file, and
    // the section of it; else the reference)
    src, part := "", []string(nil)
    if t, ok := helpTopic(firstWord(w), true); len(w) == 1 && ok {
        lines, _ = helpRead(t)
        src = t
    } else if t, ok := helpTopic(firstWord(w), false); len(w) > 1 && ok && helpHasPart(t, w[1:]) {
        // HELP topic words: the topic's section headed by them
        lines, _ = helpPart(t, w[1:])
        src, part = t, w[1:]
    } else {
        var ok bool
        lines, ok = helpRead("iedit")
        if !ok {
            return editor.Emsg(v, "No help file (docs/iedit.help)")
        }
        if t, ok := HelpSection(lines, w); ok {
            lines = t
        } else if len(w) > 0 {
            w[len(w)-1] = strings.ReplaceAll(utils.Upper(w[len(w)-1]), "COLOUR", "COLOR")
            sect := ""
            if u := utils.Upper(w[0]); (u == "SET" || u == "QUERY" || u == "PREFIX") && len(w) > 1 {
                sect = u
                w = w[1:]
            }
            w[0] = HelpEntryName(w[0])
            if e, ok := HelpEntry(lines, w[0], sect); ok {
                lines = e
            } else {
                found := false
                if len(w) == 1 && sect == "" {
                    if t, ok := helpTopic(w[0], false); ok {
                        if l, ok := helpRead(t); ok {
                            lines = l
                            src = t
                            found = true
                        }
                    }
                }
                if !found {
                    return editor.Emsg(v, "No help for "+s)
                }
            }
        }
    }
    runs := helpColors(lines, src, part)
    helpShown = map[string][]editor.Run{}
    for i, l := range lines {
        editor.MsgUTF8(v, l)
        if i < len(runs) && runs[i] != nil {
            helpShown[v.Msgs[len(v.Msgs)-1]] = helpRunsIn(v, l, runs[i])
        }
    }
    for len(v.Msgs) <= v.Msgline {
        editor.Msg(v, "")
    }
    return editor.Succeed()
}

// helpShown is the colors of the lines the last HELP gave, by their text
// (as messages, in the view's character set): what the help box colors
// them with (scr.overlayRuns).  Other lines it shows are not in it.
var helpShown = map[string][]editor.Run{}

// HelpLineRuns is the colors of help line s in the box, none if it is not
// a line of help.
func HelpLineRuns(s string) []editor.Run { return helpShown[s] }

// helpColors is the colored runs of help lines (from topic src's file,
// section part of it, or the reference if src is ""): a markdown file's
// headings, code and emphasis (mdMarks), else as the text's layout has
// them (helpLayoutRuns).
func helpColors(lines []string, src string, part []string) [][]editor.Run {
    if src != "" {
        if s, md, ok := helpSource(src); ok && md {
            if part != nil {
                if s, ok = syntax.MdSection(s, part); !ok {
                    return nil
                }
            }
            clean, runs := syntax.MdMarks(syntax.MdRenderMarked(s, helpWidth()))
            if len(clean) != len(lines) {
                return nil
            }
            for i := range clean {
                if clean[i] != lines[i] {
                    return nil
                }
            }
            return runs
        }
    }
    return helpLayoutRuns(lines)
}

// helpLayoutRuns is the colors of lines of a .help file by where their
// text starts: a section's title (capitals at the left) HELPTITLE, an
// entry's first line HELPENTRY -- indented two, the next line with text
// indented six or more, and after a blank line, a title or another
// entry's description (not a paragraph's line before a table).
func helpLayoutRuns(lines []string) [][]editor.Run {
    indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " ")) }
    runs := make([][]editor.Run, len(lines))
    for i, l := range lines {
        t := strings.TrimRight(l, " ")
        switch {
        case t == "":
        case utils.CsUcase.Has(t[0]):
            runs[i] = []editor.Run{{Off: 1, N: len(t), Attr: "HELPTITLE"}}
        case indent(t) == 2:
            next := ""
            for _, n := range lines[i+1:] {
                if strings.TrimSpace(n) != "" {
                    next = n
                    break
                }
            }
            prev := ""
            if i > 0 {
                prev = strings.TrimRight(lines[i-1], " ")
            }
            if next != "" && indent(next) >= 6 &&
                (prev == "" || utils.CsUcase.Has(prev[0]) || indent(prev) >= 6) {
                runs[i] = []editor.Run{{Off: 3, N: len(t) - 2, Attr: "HELPENTRY"}}
            }
        }
    }
    return runs
}

// helpRunsIn is runs rs of UTF-8 help line l as they fall in the line as a
// message in view v's character set.
func helpRunsIn(v *editor.View, l string, rs []editor.Run) []editor.Run {
    if v.Codec == nil || v.Codec.Kind == "UTF8" {
        return rs
    }
    out := make([]editor.Run, len(rs))
    for i, r := range rs {
        a := len(editor.FromUTF8Or(v, l[:utils.Imin(r.Off-1, len(l))]))
        b := len(editor.FromUTF8Or(v, l[:utils.Imin(r.Off-1+r.N, len(l))]))
        out[i] = editor.Run{Off: a + 1, N: b - a, Attr: r.Attr}
    }
    return out
}

// OverlayHelp is the lines HELP s shows (for : in a box of messages),
// or the message saying why there are none.
func OverlayHelp(s string) ([]string, string) {
    v := screen.CurView()
    // (the help is not a message: LASTMSG is as it was)
    saved, last, lastSet := v.Msgs, v.Lastmsg, v.LastmsgSet
    v.Msgs = nil
    _, ok := CmdHelp(v, s)
    out := v.Msgs
    v.Msgs, v.Lastmsg, v.LastmsgSet = saved, last, lastSet
    if !ok {
        if len(out) > 0 {
            return nil, out[len(out)-1]
        }
        return nil, "No help for " + s
    }
    return out, ""
}

func firstWord(w []string) string {
    if len(w) == 0 {
        return ""
    }
    return w[0]
}

// HelpSection is the section of help file lines whose title is the
// words w.
func HelpSection(lines []string, w []string) ([]string, bool) {
    if len(w) == 0 {
        return nil, false
    }
    title := utils.Upper(strings.Join(w, " "))
    for i, l := range lines {
        if l == title {
            out := []string{l}
            for _, x := range lines[i+1:] {
                if x != "" && utils.CsUcase.Has(x[0]) {
                    break
                }
                out = append(out, x)
            }
            return out, true
        }
    }
    return nil, false
}

// helpRead is the lines of help file NAME.help.
func helpRead(name string) ([]string, bool) {
    if s, md, ok := helpSource(name); ok {
        if md {
            return syntax.MdRender(s, helpWidth()), true
        }
        return utils.SplitLines(s), true
    }
    return nil, false
}

// helpSource is help topic name's text, and whether it is markdown
// (NAME.md) rather than text (NAME.help).
func helpSource(name string) (string, bool, bool) {
    dirs := append(append([]string(nil), config.ConfigPath()...), config.EdDir()+"/docs")
    for _, d := range dirs {
        for _, x := range []string{".help", ".md"} {
            if b, err := os.ReadFile(d + "/" + name + x); err == nil {
                return string(b), x == ".md", true
            }
        }
    }
    return "", false, false
}

// helpWidth is how wide markdown help is made: what the message box
// shows inside its borders, at most 76.
func helpWidth() int {
    if editor.Scr.Cols == 0 {
        return 72
    }
    return max(40, min(76, editor.Scr.Cols-6))
}

// helpPart is the section of help topic t headed by words w: for
// markdown, the heading that starts with them (else has them); for
// text, the line in capitals that is them.
func helpPart(t string, w []string) ([]string, bool) {
    s, md, ok := helpSource(t)
    if !ok {
        return nil, false
    }
    if md {
        if p, ok := syntax.MdSection(s, w); ok {
            return syntax.MdRender(p, helpWidth()), true
        }
        return nil, false
    }
    return HelpSection(utils.SplitLines(s), w)
}

func helpHasPart(t string, w []string) bool {
    _, ok := helpPart(t, w)
    return ok
}

// helpFKey is a function key's name with its number, F5 or XEDIT's PF5.
var helpFKey = regexp.MustCompile(`^P?F([1-9]|1[0-9]|2[0-4])$`)

// HelpEntryName is the entry name HELP looks for, for name: F or PF for
// a function key's (HELP SET F5, HELP SET PF5: the Fn / PFn entry).
func HelpEntryName(name string) string {
    if u := utils.Upper(name); helpFKey.MatchString(u) {
        return strings.TrimRight(u, "0123456789")
    }
    return name
}

// helpTopics is the topics there are help files for, in upper case.
func helpTopics() []string {
    t := map[string]bool{}
    dirs := append(append([]string(nil), config.ConfigPath()...), config.EdDir()+"/docs")
    for _, d := range dirs {
        if d == config.EdDir() {
            continue // (its docs are the help, not its README and the like)
        }
        for _, n := range utils.DirFiles(d) {
            if strings.HasSuffix(n, ".help") && n != "iedit.help" {
                t[utils.Upper(n[:len(n)-5])] = true
            } else if strings.HasSuffix(n, ".md") && n != "README.md" {
                t[utils.Upper(n[:len(n)-3])] = true
            }
        }
    }
    var r []string
    for k := range t {
        r = append(r, k)
    }
    // (the user's guide first)
    sort.Slice(r, func(i, j int) bool {
        if (r[i] == "GUIDE") != (r[j] == "GUIDE") {
            return r[i] == "GUIDE"
        }
        return r[i] < r[j]
    })
    return r
}

// helpTopic is the topic name names.
func helpTopic(name string, full bool) (string, bool) {
    name = utils.Upper(name)
    for _, t := range helpTopics() {
        if t == name {
            return utils.Lower(t), true
        }
    }
    if !full && len(name) >= 4 {
        for _, t := range helpTopics() {
            if strings.HasPrefix(t, name) {
                return utils.Lower(t), true
            }
        }
    }
    return "", false
}

// HelpEntry is the lines of the help file's entry for name.
func HelpEntry(lines []string, name, sect string) ([]string, bool) {
    var secs []string
    switch {
    case sect == "QUERY":
        secs = []string{"QUERY", "SET"}
    case sect != "":
        secs = []string{sect}
    default:
        secs = []string{"COMMANDS", "SET", "QUERY", "PREFIX"}
    }
    for _, k := range secs {
        t := ""
        hasT := false
        for i, l := range lines {
            if l != "" && utils.CsUcase.Has(l[0]) {
                t = l
                hasT = true
            } else if hasT && strings.HasPrefix(t, k) && strings.HasPrefix(l, "  ") &&
                len(l) >= 3 && l[2] != ' ' && helpNamesMatch(l, name) {
                out := []string{l}
                for _, e := range lines[i+1:] {
                    if (e != "" && e[0] != ' ') || (strings.HasPrefix(e, "  ") && len(e) >= 3 && e[2] != ' ') {
                        break
                    }
                    out = append(out, e)
                }
                return out, true
            }
        }
    }
    return nil, false
}

// helpNamesMatch: does name match one of the names on help entry line l?
func helpNamesMatch(l, name string) bool {
    name = utils.Upper(name)
    nameCs := utils.CsUcase.Union(utils.CsDigits).Union(utils.Cs("=?!\"<>/.&"))
    for _, alt := range helpAlternatives(l) {
        sc := utils.Scan(alt)
        sc.Many(utils.Cs(" []"))
        w := sc.UptoOrEnd(utils.Cs(" []"))
        n := 0
        if m := utils.Many(nameCs, w, 1); m > 0 {
            n = m - 1
        }
        if n == 0 {
            n = len(w)
        }
        if len(name) >= n && len(name) <= len(w) && utils.Upper(w[:len(name)]) == name {
            return true
        }
    }
    return false
}

// helpAlternatives is the parts of help entry line l that each begin
// with a name.
func helpAlternatives(l string) []string {
    r := []string{l}
    sc := utils.Scan(l)
    sc.Blanks()
    for {
        i := utils.Find(" / ", sc.S, sc.Pos)
        j := utils.Find("  ", sc.S, sc.Pos)
        if i == 0 && j == 0 {
            break
        }
        if i == 0 || (j != 0 && j < i) {
            i = j
        }
        sc.Tab(i)
        sc.Many(utils.Cs(" /"))
        r = append(r, sc.Rest())
    }
    return r
}
