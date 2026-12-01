// Converting a grammar as read into an IEDIT grammar file.
//
// Each context reached from main becomes a state (main is INIT); a
// context that is only included has its rules copied where it is
// included, and the prototype's go before each context's own.  Each
// match becomes a rule: its regular expression a pattern, its scope and
// captures classes, push/set/pop "-> push", "-> set", "-> pop".  What
// cannot be converted is left in as a comment, with the reason.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "fmt"
    "regexp"
    "sort"
    "strings"
)

// Stats counts what a conversion did.
type Stats struct {
    Rules, Skipped, Approx, Keywords int
}

type converter struct {
    g        *Grammar
    state    map[string]string // context -> state name
    order    []string          // the contexts that are states
    keywords map[string]string // word -> class
    kwOrder  []string
    outer    map[string]map[int]bool // context -> groups of its pusher it uses (\1 ...)
    fold     bool                    // keywords match in any case
    stats    Stats
}

// wordList: is regular expression tree n only a list of words between
// \b's (\b(if|else)\b, ((?i)\b(APPLY|ARRAY)\b) ...)?  The words, and
// whether their case matters not.
func wordList(n *rnode) ([]string, bool, bool) {
    unwrap := func(n *rnode) *rnode {
        for {
            switch {
            case n.op == "group":
                n = n.kids[0]
            case n.op == "seq" && len(n.kids) == 1:
                n = n.kids[0]
            default:
                return n
            }
        }
    }
    n = unwrap(n)
    if n.op == "seq" {
        n = &rnode{op: "seq", kids: mergeLits(n.kids)}
    }
    if n.op != "seq" || len(n.kids) != 3 || n.kids[0].op != "wordb" || n.kids[2].op != "wordb" {
        return nil, false, false
    }
    body := unwrap(n.kids[1])
    alts := []*rnode{body}
    if body.op == "alt" {
        alts = body.kids
    }
    var words []string
    fold := false
    for _, a := range alts {
        a = unwrap(a)
        if a.op == "seq" {
            a = &rnode{op: "seq", kids: mergeLits(a.kids)}
            if len(a.kids) != 1 {
                return nil, false, false
            }
            a = a.kids[0]
        }
        if a.op != "lit" || len(a.lit) == 0 {
            return nil, false, false
        }
        for _, c := range a.lit {
            if !wordSet[c] {
                return nil, false, false
            }
        }
        fold = fold || a.fold
        words = append(words, string(a.lit))
    }
    return words, fold, true
}

// eolPop: a pop at the end of the line.
var eolPop = map[string]bool{`\n`: true, `$\n?`: true, `$`: true, `$\n`: true, `(?=\n)`: true, `(?=$)`: true, `\n?$`: true}

// convert writes grammar g as an IEDIT grammar named name.
func convert(g *Grammar, name, from string) (string, Stats) {
    g.withProtos()
    c := &converter{g: g, state: map[string]string{}, keywords: map[string]string{},
        outer: map[string]map[int]bool{}}
    c.findStates()
    c.findOuter()
    var body []string
    for _, ctx := range c.order {
        body = append(body, c.stateLines(g.Contexts[ctx])...)
    }
    body = c.unsetVars(body)
    var out []string
    out = append(out, "# "+g.Name+": converted from "+from+" by iedit-synconv")
    out = append(out, fmt.Sprintf("# %d rules converted; %d not (left as comments, # not converted),", c.stats.Rules, c.stats.Skipped))
    out = append(out, fmt.Sprintf("# %d only approximately (# approximately).", c.stats.Approx))
    for _, n := range g.Notes {
        out = append(out, "# "+n)
    }
    out = append(out, "syntax "+name)
    if len(g.Exts) > 0 {
        out = append(out, "extensions "+strings.Join(g.Exts, " "))
    }
    if in := interpreters(g.FirstLine); len(in) > 0 {
        out = append(out, "interpreters "+strings.Join(in, " "))
    }
    if c.fold {
        out = append(out, "fold")
    }
    out = append(out, c.keywordLines()...)
    out = append(out, "")
    out = append(out, body...)
    return strings.Join(out, "\n") + "\n", c.stats
}

func sublimeTarget(name string) string {
    if name == "$self" || name == "$base" {
        return "main"
    }
    return name
}

// findStates: the contexts reached from main, in the grammar's order.
func (c *converter) findStates() {
    reach := map[string]bool{}
    var walk func(name string)
    walk = func(name string) {
        name = sublimeTarget(name)
        if reach[name] || c.g.Contexts[name] == nil {
            return
        }
        reach[name] = true
        for _, it := range c.items(c.g.Contexts[name]) {
            for _, t := range append(append(append([]string{}, it.Push...), it.Set...), it.Branch...) {
                walk(t)
            }
        }
    }
    walk("main")
    used := map[string]bool{}
    for _, name := range c.g.Order {
        if !reach[name] {
            continue
        }
        s := "INIT"
        if name != "main" {
            s = strings.Map(func(r rune) rune {
                if r >= 'a' && r <= 'z' {
                    return r - 32
                }
                if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
                    return r
                }
                return '_'
            }, name)
            if s != "" && s[0] >= '0' && s[0] <= '9' {
                s = "_" + s
            }
            if s == "INIT" {
                s = "INIT_"
            }
        }
        for base, n := s, 2; used[s]; n++ {
            s = fmt.Sprintf("%s_%d", base, n)
        }
        used[s] = true
        c.state[name] = s
        c.order = append(c.order, name)
    }
}

// items is a context's items with its includes (and the prototype)
// put in their place.
func (c *converter) items(ctx *Context) []*Item {
    var out []*Item
    activeWP := map[string]bool{}
    var add func(x *Context, seen map[string]bool)
    add = func(x *Context, seen map[string]bool) {
        if seen[x.Name] {
            return
        }
        seen[x.Name] = true
        var addedWP []string
        if x != ctx {
            for i := len(x.WithProtos) - 1; i >= 0; i-- {
                wp := x.WithProtos[i]
                if activeWP[wp] {
                    continue
                }
                if p := c.g.Contexts[wp]; p != nil {
                    activeWP[wp] = true
                    addedWP = append(addedWP, wp)
                    add(p, map[string]bool{})
                }
            }
        }
        for _, it := range x.Items {
            if it.Include == "" {
                out = append(out, it)
                continue
            }
            inc := it.Include
            if inc == "$self" || inc == "$base" {
                inc = "main"
            }
            if y := c.g.Contexts[inc]; y != nil {
                add(y, seen)
                continue
            }
            out = append(out, &Item{Line: it.Line, Skip: "include " + it.Include + ": not in this grammar"})
        }
        for _, wp := range addedWP {
            delete(activeWP, wp)
        }
        delete(seen, x.Name)
    }
    proto := ctx.ProtoName
    if proto == "" {
        proto = "prototype"
    }
    // (with_prototype's patterns first, the innermost's last)
    for i := len(ctx.WithProtos) - 1; i >= 0; i-- {
        wp := ctx.WithProtos[i]
        if p := c.g.Contexts[wp]; p != nil {
            activeWP[wp] = true
            add(p, map[string]bool{})
        }
    }
    if p := c.g.Contexts[proto]; p != nil && ctx.Prototype && ctx.Name != proto {
        add(p, map[string]bool{})
    }
    add(ctx, map[string]bool{})
    return out
}

// findOuter: the back references in each context's rules to the groups
// of the match that pushed it (\1 in a rule with no group 1).
func (c *converter) findOuter() {
    for _, name := range c.order {
        need := map[int]bool{}
        for _, it := range c.items(c.g.Contexts[name]) {
            if it.Match == "" {
                continue
            }
            n, groups, err := parseRegex(it.Match)
            if err != nil {
                continue
            }
            for _, r := range backrefs(n) {
                if r > groups {
                    need[r] = true
                }
            }
        }
        c.outer[name] = need
    }
}

func backrefs(n *rnode) []int {
    var out []int
    if n.op == "backref" {
        out = append(out, n.ref)
    }
    for _, k := range n.kids {
        out = append(out, backrefs(k)...)
    }
    return out
}

// consumes: can a match of n take any characters at all?
func consumes(n *rnode) bool {
    switch n.op {
    case "lit":
        return len(n.lit) > 0
    case "class", "any", "backref":
        return true
    case "look", "bol", "eol", "wordb", "nwordb", "start", "end":
        return false
    }
    for _, k := range n.kids {
        if consumes(k) {
            return true
        }
    }
    return false
}

// metaClass is the class of what a context's rules do not color.
func metaClass(ctx *Context) string {
    if cl := classOf(ctx.MetaContent); cl != "" {
        return cl
    }
    return classOf(ctx.Meta)
}

// stateLines is the state for context ctx.
func (c *converter) stateLines(ctx *Context) []string {
    meta := metaClass(ctx)
    var rules []string
    eol, words, startWord := false, false, false
    for _, it := range c.items(ctx) {
        if it.Skip == "-" {
            continue // (left out, and said so elsewhere)
        }
        if it.Skip != "" {
            c.skip(&rules, it, it.Skip)
            continue
        }
        if it.Pop > 0 && len(it.Push) == 0 && len(it.Set) == 0 && eolPop[strings.TrimSpace(it.Match)] {
            eol = true
            continue
        }
        // a list of words: keywords (not in a comment or a string: the
        // one table of keywords is every state's -- TODO in a comment
        // stays a rule of the comment's)
        if tree, _, err := parseRegex(it.Match); err == nil && it.Pop == 0 && len(it.Push) == 0 &&
            len(it.Set) == 0 && len(it.Branch) == 0 && it.Fail == "" && meta != "COMMENT" && meta != "STRING" {
            if ws, fold, ok := wordList(tree); ok {
                cl := classOf(it.Scope)
                for g := 0; g <= 3; g++ {
                    if x := classOf(it.Captures[g]); x != "" {
                        cl = x
                    }
                }
                if cl != "" {
                    c.addKeywords(cl, ws)
                    c.fold = c.fold || fold
                    words = true
                    c.stats.Rules++
                    continue
                }
            }
        }
        line, sw, err := c.rule(ctx, it, meta)
        if err != nil {
            c.skip(&rules, it, err.Error())
            continue
        }
        startWord = startWord || sw
        rules = append(rules, line...)
    }
    // words taken whole (so that a rule is not matched inside one), and
    // looked up in the keywords
    if words || startWord {
        cl := meta
        // (not in a comment or a string: "if" there is not a keyword)
        if len(c.keywords) > 0 && meta != "COMMENT" && meta != "STRING" {
            cl = "keywords"
            if meta != "" {
                cl = "keywords/" + meta
            }
        }
        if cl == "" {
            cl = "none"
        }
        rules = append(rules, ruleLine(`any(letters "_") [span(letters digits "_")]`, cl, ""))
    }
    // what nothing else matches: the context's own class
    if meta != "" {
        rules = append(rules, ruleLine("len(1)", meta, ""))
    }
    head := "state " + c.state[ctx.Name]
    if eol {
        head += " eol"
    }
    out := []string{}
    if ctx.Name != "main" {
        out = append(out, "")
    }
    out = append(out, head)
    if len(rules) == 0 {
        rules = append(rules, "   # (no rules)")
    }
    return append(out, rules...)
}

var (
    setVar = regexp.MustCompile(`\$ g(\d+)`)
    useVar = regexp.MustCompile(`\*g(\d+)`)
)

// unsetVars: rules using a variable no rule gives a value (\1 to a
// group of a match that does not lead to them) are left as comments.
func (c *converter) unsetVars(body []string) []string {
    set := map[string]bool{}
    for _, l := range body {
        if !strings.HasPrefix(strings.TrimSpace(l), "#") {
            for _, m := range setVar.FindAllStringSubmatch(l, -1) {
                set[m[1]] = true
            }
        }
    }
    for i, l := range body {
        if strings.HasPrefix(strings.TrimSpace(l), "#") {
            continue
        }
        for _, m := range useVar.FindAllStringSubmatch(l, -1) {
            if !set[m[1]] {
                body[i] = "   # not converted (it refers to \\" + m[1] +
                    " of a match that does not lead here): " + strings.TrimSpace(l)
                c.stats.Rules--
                c.stats.Skipped++
                break
            }
        }
    }
    return body
}

// skip leaves item it in as a comment.
func (c *converter) skip(rules *[]string, it *Item, why string) {
    c.stats.Skipped++
    what := it.Match
    if what == "" && it.Include != "" {
        what = "include " + it.Include
    }
    *rules = append(*rules, fmt.Sprintf("   # not converted (line %d: %s): %s", it.Line, why, oneLine(what)))
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// rule is item it as a rule (with a comment line before it if it is
// only like the original); startWord: a \b before a word was left out.
func (c *converter) rule(ctx *Context, it *Item, meta string) ([]string, bool, error) {
    tree, groups, err := parseRegex(it.Match)
    if err != nil {
        return nil, false, err
    }
    // (a rule that matches nothing must change state: IEDIT then tries
    // the next state's rules at the same place, as Sublime Text does)
    if !consumes(tree) && len(it.Push) == 0 && len(it.Set) == 0 && it.Pop == 0 && len(it.Branch) == 0 &&
        it.Fail == "" {
        return nil, false, unsupported("it matches nothing and goes nowhere")
    }
    // the classes of the groups, and the groups that back references use
    classes := map[int]string{}
    for g, s := range it.Captures {
        if g > 0 && g <= groups {
            if cl := classOf(s); cl != "" {
                classes[g] = cl
            }
        }
    }
    vars := map[int]bool{}
    for _, r := range backrefs(tree) {
        if r <= groups {
            vars[r] = true
        }
    }
    // where it goes, and what it takes from here
    next := ""
    var target string
    names := func(l []string) (string, error) {
        var s []string
        for _, x := range l {
            x = sublimeTarget(x)
            if c.state[x] == "" {
                return "", unsupported("context %s is not in this grammar", x)
            }
            s = append(s, c.state[x])
        }
        return strings.Join(s, " "), nil
    }
    switch {
    case len(it.Push) > 0:
        target = sublimeTarget(it.Push[len(it.Push)-1])
        ns, err := names(it.Push)
        if err != nil {
            return nil, false, err
        }
        next = "-> push " + ns
    case len(it.Set) > 0:
        target = sublimeTarget(it.Set[len(it.Set)-1])
        ns, err := names(it.Set)
        if err != nil {
            return nil, false, err
        }
        next = "-> set " + ns
    case len(it.Branch) > 0:
        // (tried in turn: a fail in the line goes back to the next)
        target = sublimeTarget(it.Branch[0])
        ns, err := names(it.Branch)
        if err != nil {
            return nil, false, err
        }
        next = "-> branch " + pointName(it.Point, ctx.Name) + " " + ns
    case it.Fail != "":
        next = "-> fail " + pointName(it.Fail, "")
    case it.Pop > 1:
        next = fmt.Sprintf("-> pop %d", it.Pop)
    case it.Pop > 0:
        next = "-> pop"
    }
    if target != "" {
        for g := range c.outer[target] {
            if g <= groups {
                vars[g] = true
            }
        }
    }
    pre, pat, e, err := rulePattern(it.Match, classes, vars)
    if err != nil {
        return nil, false, err
    }
    // its class: its scope's, group 0's, or what it is in
    cl := classOf(it.Scope)
    if x := classOf(it.Captures[0]); x != "" {
        cl = x
    }
    // (what goes into a context or comes out of it takes the context's
    // own scope, not its content's: meta_content_scope, contentName)
    if cl == "" && target != "" {
        cl = classOf(c.g.Contexts[target].Meta)
    }
    if cl == "" && it.Pop > 0 {
        cl = classOf(ctx.Meta)
    }
    if cl == "" && target == "" && it.Pop == 0 {
        cl = meta
    }
    if cl == "" {
        cl = "none"
    }
    if pre != "" {
        if cl != "none" {
            pat = "(" + wrap(pat) + " : " + cl + ")"
            cl = "none"
        }
        pat = pre + " " + pat
    }
    notes := e.notes
    if it.Note != "" {
        notes = append(notes, it.Note)
    }
    var out []string
    if len(notes) > 0 {
        c.stats.Approx++
        where := ""
        if it.Line > 0 {
            where = " (line " + fmt.Sprint(it.Line) + ")"
        }
        out = append(out, "   # approximately: "+strings.Join(notes, "; ")+where)
    }
    c.stats.Rules++
    return append(out, ruleLine(pat, cl, next)), e.startWord, nil
}

func ruleLine(pat, cl, next string) string {
    s := fmt.Sprintf("   %-38s => %s", pat, cl)
    if next != "" {
        s += " " + next
    }
    return s
}

func (c *converter) addKeywords(cl string, words []string) {
    for _, w := range words {
        if _, ok := c.keywords[w]; !ok && w != "" {
            c.keywords[w] = cl
            c.stats.Keywords++
        }
    }
    for _, x := range c.kwOrder {
        if x == cl {
            return
        }
    }
    c.kwOrder = append(c.kwOrder, cl)
}

// keywordLines: the keywords, by class, in lines of 72 columns at most.
func (c *converter) keywordLines() []string {
    var out []string
    for _, cl := range c.kwOrder {
        var ws []string
        for w, x := range c.keywords {
            if x == cl {
                if c.fold {
                    w = strings.ToLower(w)
                }
                ws = append(ws, w)
            }
        }
        sort.Strings(ws)
        line := "keywords " + cl
        for _, w := range ws {
            if len(line)+1+len(w) > 72 && line != "keywords "+cl {
                out = append(out, line)
                line = "keywords " + cl
            }
            line += " " + w
        }
        out = append(out, line)
    }
    return out
}

// pointName is a branch point's name as an IEDIT grammar has it (one
// with none is named after its context).
func pointName(p, ctx string) string {
    if p == "" {
        p = ctx + "_branch"
    }
    s := strings.Map(func(r rune) rune {
        if r >= 'a' && r <= 'z' {
            return r - 'a' + 'A'
        }
        if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' {
            return r
        }
        return '_'
    }, p)
    if s != "" && s[0] >= '0' && s[0] <= '9' {
        s = "_" + s
    }
    return s
}
