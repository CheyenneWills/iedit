// Writing a parsed regular expression as an IEDIT grammar pattern.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "fmt"
    "strings"
)

// emitter writes one rule's regular expression.
type emitter struct {
    groupClass map[int]string // capture groups' classes (: CLASS)
    groupVar   map[int]bool   // groups a back reference uses ($ gN)
    startWord  bool           // a \b before a word was left out
    notes      []string       // where the pattern is only like the regex
}

func (e *emitter) note(f string, a ...any) {
    s := fmt.Sprintf(f, a...)
    for _, n := range e.notes {
        if n == s {
            return
        }
    }
    e.notes = append(e.notes, s)
}

// first is the bytes a match of n can start with, and whether it can
// match nothing.
func first(n *rnode) (*cset, bool) {
    switch n.op {
    case "lit":
        if len(n.lit) == 0 {
            return &cset{}, true
        }
        var c cset
        c[n.lit[0]] = true
        if n.fold {
            b := n.lit[0]
            if b >= 'a' && b <= 'z' {
                c[b-32] = true
            } else if b >= 'A' && b <= 'Z' {
                c[b+32] = true
            }
        }
        return &c, false
    case "class":
        return n.set, false
    case "any":
        return allSet, false
    case "seq":
        var c cset
        for _, k := range n.kids {
            f, null := first(k)
            c.union(f)
            if !null {
                return &c, false
            }
        }
        return &c, true
    case "alt":
        var c cset
        null := false
        for _, k := range n.kids {
            f, nl := first(k)
            c.union(f)
            null = null || nl
        }
        return &c, null
    case "group":
        return first(n.kids[0])
    case "rep":
        f, null := first(n.kids[0])
        return f, null || n.min == 0
    case "backref":
        return allSet, true
    }
    return &cset{}, true // anchors, lookaround: nothing
}

// followOf is what can come after kid i of seq kids, given what can
// come after the seq (nil: nothing, the end of the pattern).
func followOf(kids []*rnode, i int, after *cset) *cset {
    var c cset
    for _, k := range kids[i+1:] {
        // (a lookahead: what it looks for must come next)
        if k.op == "look" && k.ahead && !k.neg && len(k.kids) > 0 {
            f, _ := first(k.kids[0])
            c.union(f)
            return &c
        }
        f, null := first(k)
        c.union(f)
        if !null {
            return &c
        }
    }
    if after == nil {
        if c.count() == 0 {
            return nil
        }
        return &c
    }
    c.union(after)
    return &c
}

// quote is s as an IEDIT grammar string.
func quote(s []byte) string {
    var b strings.Builder
    b.WriteByte('"')
    for _, c := range s {
        switch {
        case c == '"' || c == '\\':
            b.WriteByte('\\')
            b.WriteByte(c)
        case c == '\t':
            b.WriteString(`\t`)
        case c < 32 || c >= 127:
            fmt.Fprintf(&b, `\x%02x`, c)
        default:
            b.WriteByte(c)
        }
    }
    b.WriteByte('"')
    return b.String()
}

// setExpr is set c as an IEDIT set: built-in set names where they fit,
// the rest in a string; ~ its complement if that is shorter.
func setExpr(c *cset) string {
    d := *c
    // (a tab is followed by fillers to its width in the editor's text)
    d[0xFF] = d['\t']
    if d.count() > 128 {
        // (~ takes one item: the complement is written as one string,
        // not as named sets and a string, which ~ would not all take)
        var rest []byte
        for i, in := range d.not() {
            if in {
                rest = append(rest, byte(i))
            }
        }
        if len(rest) == 0 {
            return "all"
        }
        return "~" + quote(rest)
    }
    return setExpr0(&d)
}

func setExpr0(c *cset) string {
    d := *c
    var parts []string
    // white space: blank (a blank and a tab, and a tab's fillers) -- a
    // line never has a new line in it
    if d[' '] && d['\t'] {
        parts = append(parts, "blank")
        for _, x := range []byte(" \t\n\r\f\v\xff") {
            d[x] = false
        }
    }
    has := func(lo, hi byte) bool {
        for i := int(lo); i <= int(hi); i++ {
            if !d[i] {
                return false
            }
        }
        return true
    }
    clear := func(lo, hi byte) {
        for i := int(lo); i <= int(hi); i++ {
            d[i] = false
        }
    }
    if has('a', 'z') && has('A', 'Z') {
        parts = append(parts, "letters")
        clear('a', 'z')
        clear('A', 'Z')
    }
    if has('a', 'z') {
        parts = append(parts, "lcase")
        clear('a', 'z')
    }
    if has('A', 'Z') {
        parts = append(parts, "ucase")
        clear('A', 'Z')
    }
    if has('0', '9') {
        parts = append(parts, "digits")
        clear('0', '9')
    }
    var rest []byte
    for i := 0; i < 256; i++ {
        if d[i] {
            rest = append(rest, byte(i))
        }
    }
    if len(rest) > 0 || len(parts) == 0 {
        parts = append(parts, quote(rest))
    }
    return strings.Join(parts, " ")
}

// litExpr is literal bytes s, case folded or not.
func litExpr(s []byte, fold bool) string {
    if !fold {
        return quote(s)
    }
    var out []string
    run := []byte{}
    flush := func() {
        if len(run) > 0 {
            out = append(out, quote(run))
            run = []byte{}
        }
    }
    for _, c := range s {
        lc, uc := c, c
        if c >= 'a' && c <= 'z' {
            uc = c - 32
        } else if c >= 'A' && c <= 'Z' {
            lc = c + 32
        }
        if lc == uc {
            run = append(run, c)
            continue
        }
        flush()
        out = append(out, "any("+quote([]byte{uc, lc})+")")
    }
    flush()
    return strings.Join(out, " ")
}

// emit writes node n; after is what can follow it (nil: the end).
func (e *emitter) emit(n *rnode, after *cset) (string, error) {
    switch n.op {
    case "lit":
        return litExpr(n.lit, n.fold), nil
    case "class":
        return "any(" + setExpr(n.set) + ")", nil
    case "any":
        return "len(1)", nil
    case "seq":
        kids := mergeLits(n.kids)
        if len(kids) == 0 {
            return `""`, nil
        }
        var out []string
        for i, k := range kids {
            s, err := e.emit(k, followOf(kids, i, after))
            if err != nil {
                return "", err
            }
            if s != "" {
                out = append(out, s)
            }
        }
        if len(out) == 0 {
            return `""`, nil
        }
        return strings.Join(out, " "), nil
    case "alt":
        var out []string
        for _, k := range n.kids {
            s, err := e.emit(k, after)
            if err != nil {
                return "", err
            }
            if s == "" {
                s = `""`
            }
            out = append(out, s)
        }
        return "(" + strings.Join(out, " | ") + ")", nil
    case "group":
        s, err := e.emit(n.kids[0], after)
        if err != nil {
            return "", err
        }
        if s == "" {
            s = `""`
        }
        if n.group == 0 || e.groupClass[n.group] == "" && !e.groupVar[n.group] {
            return s, nil
        }
        g := wrap(s)
        if c := e.groupClass[n.group]; c != "" {
            g = "(" + g + " : " + c + ")"
        }
        if e.groupVar[n.group] {
            g += fmt.Sprintf(" $ g%d", n.group)
        }
        return g, nil
    case "rep":
        return e.emitRep(n, after)
    case "bol", "start":
        return "pos(1)", nil
    case "eol", "end":
        return "rpos(0)", nil
    case "wordb":
        // before a word: the character before must not be a word's,
        // which a pattern cannot look at; the word-skipping rule makes
        // that so.  After one: no word character may follow.
        if after != nil && after.count() > 0 && !after.meets(wordSet.not()) {
            e.startWord = true
            return "", nil
        }
        if after == nil || !after.meets(wordSet) {
            return "~(any(" + setExpr(wordSet) + "))", nil
        }
        e.note("\\b left out")
        return "", nil
    case "nwordb":
        e.note("\\B left out")
        return "", nil
    case "look":
        s, err := e.emit(n.kids[0], nil)
        if err != nil {
            return "", err
        }
        if !n.ahead {
            return "", unsupported("lookbehind not at the start")
        }
        if n.neg {
            return "~(" + s + ")", nil
        }
        return "&(" + s + ")", nil
    case "backref":
        return fmt.Sprintf("*g%d", n.ref), nil
    }
    return "", unsupported("%s", n.op)
}

// wrap is s in brackets, unless it is one item already: a word, or
// what one pair of brackets holds ((...), [...], any(...), "...").
func wrap(s string) string {
    if isItem(s) {
        return s
    }
    return "(" + s + ")"
}

// isItem: is pattern s one item (no blanks outside brackets and quotes,
// no | at the top)?
func isItem(s string) bool {
    depth, q := 0, byte(0)
    for i := 0; i < len(s); i++ {
        c := s[i]
        switch {
        case q != 0:
            if c == '\\' {
                i++
            } else if c == q {
                q = 0
            }
        case c == '"' || c == '\'':
            q = c
        case c == '(' || c == '[':
            depth++
        case c == ')' || c == ']':
            depth--
        case depth == 0 && (c == ' ' || c == '|'):
            return false
        }
    }
    return s != ""
}

// mergeLits joins literals next to each other (case folded alike).
func mergeLits(kids []*rnode) []*rnode {
    var out []*rnode
    for _, k := range kids {
        if k.op == "lit" && len(out) > 0 {
            if p := out[len(out)-1]; p.op == "lit" && p.fold == k.fold {
                out[len(out)-1] = &rnode{op: "lit", lit: append(append([]byte{}, p.lit...), k.lit...), fold: k.fold}
                continue
            }
        }
        out = append(out, k)
    }
    return out
}

// single is the set node n matches one character of, if it is one.
func single(n *rnode) (*cset, bool) {
    switch n.op {
    case "class":
        return n.set, true
    case "any":
        return allSet, true
    case "lit":
        if len(n.lit) == 1 {
            c, _ := first(n)
            return c, true
        }
    case "group":
        if n.group == 0 {
            return single(n.kids[0])
        }
    }
    return nil, false
}

const maxRepeat = 16

func (e *emitter) emitRep(n *rnode, after *cset) (string, error) {
    k := n.kids[0]
    if n.min > maxRepeat {
        return "", unsupported("a repeat of more than %d", maxRepeat)
    }
    if n.max > maxRepeat {
        // (up to a great many: any number)
        e.note("{,%d} taken as any number", n.max)
        n = &rnode{op: "rep", kids: n.kids, min: n.min, max: -1, lazy: n.lazy}
    }
    // a literal character a fixed number of times: the string
    if k.op == "lit" && len(k.lit) == 1 && !k.fold && n.min == n.max && n.min > 0 {
        return quote([]byte(strings.Repeat(string(k.lit), n.min))), nil
    }
    if set, ok := single(k); ok {
        item := "any(" + setExpr(set) + ")"
        if k.op == "any" {
            item = "len(1)"
        }
        if n.max < 0 {
            pre := strings.TrimSpace(strings.Repeat(item+" ", max(n.min-1, 0)))
            join := func(a, b string) string {
                if a == "" {
                    return b
                }
                return a + " " + b
            }
            var rest string
            switch {
            case k.op == "any" && after == nil && !n.lazy:
                rest = "rem"
            case k.op == "any":
                rest = "arb"
            case !n.lazy && (after == nil || !set.meets(after)):
                // nothing after it can start with what it takes: as
                // many as there are, as the regex would take
                if n.min == 0 {
                    return "[span(" + setExpr(set) + ")]", nil
                }
                return join(pre, "span("+setExpr(set)+")"), nil
            default:
                rest = "arbno(" + item + ")"
            }
            if n.min == 0 {
                return rest, nil
            }
            return join(join(pre, item), rest), nil
        }
        return bounded(item, n.min, n.max), nil
    }
    repAfter := after
    if n.max < 0 || n.max > 1 {
        if kf, _ := first(k); kf != nil {
            var u cset
            u.union(kf)
            if after != nil {
                u.union(after)
            }
            repAfter = &u
        }
    }
    s, err := e.emit(k, repAfter)
    if err != nil {
        return "", err
    }
    // (x+ is x arbno(x): nested repeats double each time)
    if len(s)*max(1, n.min, n.max) > 100000 {
        return "", unsupported("the pattern would be too big")
    }
    if n.min == 0 && n.max == 1 {
        return "[" + s + "]", nil
    }
    s = wrap(s)
    if n.max < 0 {
        r := "arbno" + arbArg(s)
        // (arbno takes the fewest; a greedy repeat at the end of the
        // pattern, with nothing after it to say where it ends, takes all
        // there are: so many that one more does not match)
        if _, null := first(k); !n.lazy && !null && after == nil {
            r += " ~" + arbArg(s)
        }
        if n.min == 0 {
            return r, nil
        }
        return strings.Repeat(s+" ", n.min) + r, nil
    }
    return bounded(s, n.min, n.max), nil
}

// arbArg is item s as arbno's argument: in its brackets.
func arbArg(s string) string {
    if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") && isItem(s) {
        return s
    }
    return "(" + s + ")"
}

// bounded is item at least lo times, at most hi.
func bounded(item string, lo, hi int) string {
    var out []string
    for i := 0; i < lo; i++ {
        out = append(out, item)
    }
    opt := ""
    for i := lo; i < hi; i++ {
        if opt == "" {
            opt = "[" + item + "]"
        } else {
            opt = "[" + item + " " + opt + "]"
        }
    }
    if opt != "" {
        out = append(out, opt)
    }
    if len(out) == 0 {
        return `""`
    }
    return strings.Join(out, " ")
}

// rulePattern is regular expression re as a pattern: the part before
// what is colored (a lookbehind at the start, matched as text), and
// the rest.  classes are the capture groups' classes; vars the groups
// back references use.
func rulePattern(re string, classes map[int]string, vars map[int]bool) (pre, pat string, e *emitter, err error) {
    n, _, err := parseRegex(re)
    if err != nil {
        return "", "", nil, err
    }
    e = &emitter{groupClass: classes, groupVar: vars}
    // a lookbehind first: matched, uncolored, before the rest
    if n.op == "seq" && len(n.kids) > 0 && n.kids[0].op == "look" && !n.kids[0].ahead {
        lb := n.kids[0]
        n = &rnode{op: "seq", kids: n.kids[1:]}
        if lb.neg {
            e.note("(?<!...) left out")
        } else {
            pre, err = e.emit(lb.kids[0], nil)
            if err != nil {
                return "", "", nil, err
            }
        }
    }
    if n.op == "alt" {
        for _, k := range n.kids {
            if k.op == "seq" && len(k.kids) > 0 && k.kids[0].op == "look" && !k.kids[0].ahead {
                return "", "", nil, unsupported("lookbehind in an alternative")
            }
        }
    }
    pat, err = e.emit(n, nil)
    if err != nil {
        return "", "", nil, err
    }
    if pat == "" {
        pat = `""`
    }
    return pre, pat, e, nil
}
