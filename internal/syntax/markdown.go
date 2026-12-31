// Markdown for HELP: a help topic may be written in markdown (NAME.md)
// -- the user's guide is -- and is shown as text, reflowed to the width
// it is shown in.
//
// The markdown is the part that the editor's documents use: # headings
// (shown in capitals, as the help files' are), paragraphs, - * and 1.
// lists (nested by indenting), ``` and indented code (as it is), > quotes,
// | tables (in columns, or as they are if too wide), and inline `code`,
// **strong**, *emphasis* and [links](...) (their markers dropped; a link
// to a web page keeps its address).
//
// Author: Cheyenne Wills (AI assisted by Claude)

package syntax

import (
    "regexp"
    "strings"

    "iedit/internal/editor"
)

// MdHeading: is line l a heading?  Its level (1-6) and text.
func MdHeading(l string) (int, string, bool) {
    n := 0
    for n < len(l) && n < 7 && l[n] == '#' {
        n++
    }
    if n == 0 || n > 6 || n < len(l) && l[n] != ' ' {
        return 0, "", false
    }
    // (a closing run of #s after a blank goes: "## C#" is C#)
    t := strings.TrimSpace(l[n:])
    if u := strings.TrimRight(t, "#"); u == "" || u[len(u)-1] == ' ' {
        t = u
    }
    return n, strings.TrimSpace(t), true
}

// MdSection is the part of markdown text md under the first heading
// whose words start with words w (as given to HELP), up to the next
// heading of its level or above; ok false if there is none.
func MdSection(md string, w []string) (string, bool) {
    lines := strings.Split(md, "\n")
    want := strings.ToUpper(strings.Join(w, " "))
    match := func(h string) bool {
        h = strings.ToUpper(MdInline(h))
        return h == want || strings.HasPrefix(h, want+" ") || strings.HasPrefix(h, want+",") ||
            strings.HasPrefix(h, want+":")
    }
    for pass := 0; pass < 2; pass++ {
        fence := false
        for i, l := range lines {
            if strings.HasPrefix(strings.TrimSpace(l), "```") {
                fence = !fence
            }
            lv, h, ok := MdHeading(l)
            if fence || !ok {
                continue
            }
            // (first a heading that is the words, or starts with them;
            // then one that has them anywhere)
            if pass == 0 && !match(h) || pass == 1 && !strings.Contains(strings.ToUpper(MdInline(h)), want) {
                continue
            }
            out := []string{l}
            f2 := false
            for _, x := range lines[i+1:] {
                if strings.HasPrefix(strings.TrimSpace(x), "```") {
                    f2 = !f2
                }
                if l2, _, ok := MdHeading(x); ok && !f2 && l2 <= lv {
                    break
                }
                out = append(out, x)
            }
            return strings.Join(out, "\n"), true
        }
    }
    return "", false
}

var (
    mdLink = regexp.MustCompile(`\[([^\]]*)\]\(([^)]*)\)`)
    // (__a__ not inside a word: my__var__name is a name)
    mdStrong = regexp.MustCompile(`\*\*([^*]+)\*\*|(^|[^\w])__([^_]+)__($|[^\w])`)
    // (*a* or _a_, the markers a pair)
    mdEmph = regexp.MustCompile(`(^|[\s(])(?:\*([^*\s][^*]*)\*|_([^_\s][^_]*)_)([\s).,;:!?]|$)`)
    mdList = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])\s+(.*)$`)
)

// Marks mdRenderMarked leaves in its lines, for the help box to color
// (mdMarks turns them into runs): the start of strong text, emphasis,
// code or a heading, and the end of the last one started.
const (
    mdMarkStrong  = '\x01'
    mdMarkEmph    = '\x02'
    mdMarkCode    = '\x03'
    mdMarkEnd     = '\x04'
    mdMarkHeading = '\x05'
)

// MdVisLen is the length of s without the marks in it, in characters
// (the text is UTF-8: a character's other bytes not counted).
func MdVisLen(s string) int {
    n := len(s)
    for i := 0; i < len(s); i++ {
        if s[i] >= mdMarkStrong && s[i] <= mdMarkHeading || s[i]&0xC0 == 0x80 {
            n--
        }
    }
    return n
}

// MdInline is text t with its inline markers taken out.
func MdInline(t string) string { return mdInlineM(t, false) }

// mdInlineM is mdInline, the markup turned into marks if marks.
func mdInlineM(t string, marks bool) string {
    // code first: what is in it is as it is
    var b strings.Builder
    for {
        i := strings.IndexByte(t, '`')
        if i < 0 {
            b.WriteString(mdInlineText(t, marks))
            break
        }
        // (`` x `` is code that may hold a backtick: `` `a` `` is `a`)
        open := "`"
        if strings.HasPrefix(t[i:], "``") {
            open = "``"
        }
        j := strings.Index(t[i+len(open):], open)
        if j < 0 {
            b.WriteString(mdInlineText(t, marks))
            break
        }
        b.WriteString(mdInlineText(t[:i], marks))
        code := t[i+len(open) : i+len(open)+j]
        if open == "``" {
            code = strings.TrimPrefix(strings.TrimSuffix(code, " "), " ")
        }
        if marks && code != "" {
            b.WriteString(string(mdMarkCode) + code + string(mdMarkEnd))
        } else {
            b.WriteString(code)
        }
        t = t[i+2*len(open)+j:]
    }
    return b.String()
}

// mdInlineText is a Markdown line's inline markup as plain text: links as
// their text (and the URL), emphasis and code marks left out (or, if
// marks, made the marks for strong text and emphasis).
func mdInlineText(t string, marks bool) string {
    t = mdLink.ReplaceAllStringFunc(t, func(m string) string {
        p := mdLink.FindStringSubmatch(m)
        if strings.HasPrefix(p[2], "http") && p[1] != p[2] {
            return p[1] + " (" + p[2] + ")"
        }
        return p[1]
    })
    strong, emph := "${2}${1}${3}${4}", "$1$2$3$4"
    if marks {
        strong = "${2}" + string(mdMarkStrong) + "${1}${3}" + string(mdMarkEnd) + "${4}"
        emph = "$1" + string(mdMarkEmph) + "$2$3" + string(mdMarkEnd) + "$4"
    }
    t = mdStrong.ReplaceAllString(t, strong)
    // (again, until there are no more: a match takes the blank after it,
    // which the next one, *one* *two*, starts with)
    for i := 0; i < 20; i++ {
        u := mdEmph.ReplaceAllString(t, emph)
        if u == t {
            break
        }
        t = u
    }
    r := strings.NewReplacer(`\*`, "*", `\_`, "_", "\\`", "`", `\#`, "#", `\|`, "|", `\\`, `\`)
    return r.Replace(t)
}

// mdWrap is text t in lines of at most w characters, the first starting
// with first and the rest with rest.
func mdWrap(t string, w int, first, rest string) []string {
    var out []string
    line := first
    empty := true
    for _, word := range strings.Fields(t) {
        if !empty && MdVisLen(line)+1+MdVisLen(word) > w {
            out = append(out, line)
            line, empty = rest, true
        }
        if !empty {
            line += " "
        }
        line += word
        empty = false
    }
    if !empty || len(out) == 0 {
        out = append(out, line)
    }
    return out
}

// MdTable is the rows of a | table in columns, or nil if they would be
// wider than w.
func MdTable(rows []string, w int) []string {
    var cells [][]string
    for _, r := range rows {
        r = strings.TrimSpace(r)
        r = strings.TrimSuffix(strings.TrimPrefix(r, "|"), "|")
        // (cells split at | that have no \ before them)
        var c []string
        cell := ""
        for i := 0; i < len(r); i++ {
            switch {
            case r[i] == '\\' && i+1 < len(r) && r[i+1] == '|':
                cell += "|"
                i++
            case r[i] == '|':
                c = append(c, MdInline(strings.TrimSpace(cell)))
                cell = ""
            default:
                cell += r[i : i+1]
            }
        }
        c = append(c, MdInline(strings.TrimSpace(cell)))
        // (the row of dashes under the heading)
        if strings.Trim(strings.Join(c, ""), "-: ") == "" {
            continue
        }
        cells = append(cells, c)
    }
    // rows that go on below: an empty first cell carries on the row above
    var joined [][]string
    for _, c := range cells {
        if len(joined) > 0 && c[0] == "" && len(c) == len(joined[len(joined)-1]) {
            p := joined[len(joined)-1]
            for i := range c {
                if c[i] != "" {
                    p[i] = strings.TrimSpace(p[i] + " " + c[i])
                }
            }
            continue
        }
        joined = append(joined, c)
    }
    n := 0
    for _, c := range joined {
        n = max(n, len(c))
    }
    width := make([]int, n)
    for _, c := range joined {
        for i, x := range c {
            if i < n-1 {
                width[i] = max(width[i], MdVisLen(x))
            }
        }
    }
    left := 2
    for _, x := range width[:max(n-1, 0)] {
        left += x + 2
    }
    if left > w-20 {
        return nil
    }
    var out []string
    for _, c := range joined {
        pre := "  "
        for i := 0; i < n-1; i++ {
            x := ""
            if i < len(c) {
                x = c[i]
            }
            pre += x + strings.Repeat(" ", width[i]-MdVisLen(x)+2)
        }
        last := ""
        if len(c) == n {
            last = c[n-1]
        }
        out = append(out, mdWrap(last, w, pre, strings.Repeat(" ", left))...)
    }
    return out
}

// MdRender is markdown text md as lines of text at most w wide.
func MdRender(md string, w int) []string { return mdRenderM(md, w, false) }

// MdRenderMarked is mdRender with marks for strong text, emphasis, code
// and headings in its lines (for mdMarks).
func MdRenderMarked(md string, w int) []string { return mdRenderM(md, w, true) }

// mdRenderM is mdRender, with marks in the lines if marks.
func mdRenderM(md string, w int, marks bool) []string {
    r := &mdRenderer{lines: strings.Split(strings.ReplaceAll(md, "\t", "    "), "\n"), w: w, marks: marks}
    for ; r.i < len(r.lines); r.i++ {
        l := r.lines[r.i]
        t := strings.TrimSpace(l)
        switch {
        case t == "":
            r.flush()
            r.blank()
        case strings.HasPrefix(t, "```"):
            r.flush()
            r.code()
        case strings.HasPrefix(l, "    ") && len(r.para) == 0:
            r.out = append(r.out, l)
        case r.heading(l):
        case strings.HasPrefix(t, "|"):
            r.flush()
            r.table()
        case strings.HasPrefix(t, ">"):
            r.flush()
            r.quote()
        case r.listItem(l):
        default:
            r.para = append(r.para, t)
        }
    }
    r.flush()
    out := r.out
    for len(out) > 0 && out[len(out)-1] == "" {
        out = out[:len(out)-1]
    }
    return out
}

// mdRenderer is mdRenderM's work: the Markdown's lines, the one it is
// at, the lines made so far and the paragraph being gathered.
type mdRenderer struct {
    lines []string
    i     int
    out   []string
    para  []string
    w     int  // (the width to wrap to)
    marks bool // (marks for mdMarks in the lines)
}

// inline is text t with its inline Markdown (strong, emphasis, code,
// links) rendered.
func (r *mdRenderer) inline(t string) string { return mdInlineM(t, r.marks) }

// blank adds an empty line, if the last is not one.
func (r *mdRenderer) blank() {
    if len(r.out) > 0 && r.out[len(r.out)-1] != "" {
        r.out = append(r.out, "")
    }
}

// flush adds the paragraph gathered, wrapped.
func (r *mdRenderer) flush() {
    if len(r.para) > 0 {
        r.out = append(r.out, mdWrap(r.inline(strings.Join(r.para, " ")), r.w, "", "")...)
        r.para = r.para[:0]
    }
}

// mark is s in mark m, if there are marks.
func (r *mdRenderer) mark(m rune, s string) string {
    if !r.marks {
        return s
    }
    return string(m) + s + string(mdMarkEnd)
}

// code adds a fenced code block (from the line after its ```),
// indented, as it is.
func (r *mdRenderer) code() {
    for r.i++; r.i < len(r.lines) && !strings.HasPrefix(strings.TrimSpace(r.lines[r.i]), "```"); r.i++ {
        r.out = append(r.out, "    "+r.lines[r.i])
    }
}

// heading adds line l as a heading, if it is one: in capitals, a level
// 1 heading underlined, a blank line around it.
func (r *mdRenderer) heading(l string) bool {
    lv, h, ok := MdHeading(l)
    if !ok {
        return false
    }
    r.flush()
    r.blank()
    h = strings.ToUpper(r.inline(h))
    n := MdVisLen(h)
    r.out = append(r.out, r.mark(mdMarkHeading, h))
    if lv == 1 {
        r.out = append(r.out, r.mark(mdMarkHeading, strings.Repeat("=", n)))
    }
    r.blank()
    return true
}

// table adds the table whose rows start here (as they are, if it is not
// one mdTable can lay out).
func (r *mdRenderer) table() {
    var rows []string
    for ; r.i < len(r.lines) && strings.HasPrefix(strings.TrimSpace(r.lines[r.i]), "|"); r.i++ {
        rows = append(rows, r.lines[r.i])
    }
    r.i--
    if tb := MdTable(rows, r.w); tb != nil {
        r.out = append(r.out, tb...)
        return
    }
    for _, row := range rows {
        r.out = append(r.out, "  "+strings.TrimSpace(row))
    }
}

// quote adds the block quote whose lines start here, wrapped and
// indented.
func (r *mdRenderer) quote() {
    var q []string
    for ; r.i < len(r.lines) && strings.HasPrefix(strings.TrimSpace(r.lines[r.i]), ">"); r.i++ {
        q = append(q, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.lines[r.i]), ">")))
    }
    r.i--
    r.out = append(r.out, mdWrap(r.inline(strings.Join(q, " ")), r.w, "    ", "    ")...)
}

// listItem adds line l as a list item, if it starts one (and is not a
// paragraph's next line, unless it is at the margin): the item and the
// lines that carry it on (indented more than its mark, and not another
// item), wrapped under it; - for * and +.
func (r *mdRenderer) listItem(l string) bool {
    m := mdList.FindStringSubmatch(l)
    if m == nil || len(r.para) > 0 && len(m[1]) > 0 {
        return false
    }
    r.flush()
    ind := len(m[1])
    text := []string{m[3]}
    for r.i+1 < len(r.lines) {
        n := r.lines[r.i+1]
        nt := strings.TrimSpace(n)
        if nt == "" || mdList.MatchString(n) || len(n)-len(strings.TrimLeft(n, " ")) <= ind {
            break
        }
        text = append(text, nt)
        r.i++
    }
    mark := m[2]
    if mark == "*" || mark == "+" {
        mark = "-"
    }
    pre := strings.Repeat(" ", 2+ind) + mark + " "
    r.out = append(r.out, mdWrap(r.inline(strings.Join(text, " ")), r.w, pre, strings.Repeat(" ", len(pre)))...)
    return true
}

// MdMarks is lines made by mdRenderMarked without their marks, and the
// runs the marks were: strong text and emphasis HELPEMPH, code
// HELPENTRY, headings HELPTITLE.  A run that goes on past a line's end
// (wrapped) goes on on the next.
func MdMarks(lines []string) ([]string, [][]editor.Run) {
    area := map[byte]string{mdMarkStrong: "HELPEMPH", mdMarkEmph: "HELPEMPH",
        mdMarkCode: "HELPENTRY", mdMarkHeading: "HELPTITLE"}
    var stack []string
    out := make([]string, len(lines))
    runs := make([][]editor.Run, len(lines))
    for k, l := range lines {
        var b strings.Builder
        var rs []editor.Run
        for i := 0; i < len(l); i++ {
            c := l[i]
            switch {
            case c == mdMarkEnd:
                if len(stack) > 0 {
                    stack = stack[:len(stack)-1]
                }
            case area[c] != "":
                stack = append(stack, area[c])
            default:
                b.WriteByte(c)
                if len(stack) > 0 {
                    a := stack[len(stack)-1]
                    col := b.Len()
                    if n := len(rs); n > 0 && rs[n-1].Attr == a && rs[n-1].Off+rs[n-1].N == col {
                        rs[n-1].N++
                    } else {
                        rs = append(rs, editor.Run{Off: col, N: 1, Attr: a})
                    }
                }
            }
        }
        out[k], runs[k] = b.String(), rs
    }
    return out, runs
}
