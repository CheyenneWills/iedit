// Syntax coloring from grammar files.
//
// A syntax is read from a grammar file (HELP GRAMMARS) and made into
// matchers.  It has states (INIT, and others for things that go on past
// the end of a line, like a C comment); each state has a list of rules,
// tried in order at each place a token may start.  A rule is a matcher,
// the token class of what it matches, and the state to go to after it,
// if it changes.  The class can be the keywords: the matched word is
// looked up in them, and is not colored if it is not there.
//
// The lexer's state is a stack of state names, kept as a string with /
// between them ("INIT/PARAMS/COMMENT"), the last the state in effect.  A
// rule's -> STATE replaces the whole stack, -> push STATE adds one, and
// -> pop takes the last off (INIT when none is left).  A state may
// inherit another's rules, and may last only one line (oneline).
//
// Coloring is worked out a line at a time, when a line is displayed, and
// kept with it: the color runs, the state it starts in and the state it
// ends in.  A line starts in the state the line before it ends in, so to
// color line l every line before it must be right: fd.synFrom is the
// first line that may not be.  Bringing lines up to date relexes a line
// only if it changed or starts in a different state than it did.  A line
// far past synFrom is colored from SYNC_BACK lines before it, starting
// in INIT -- usually right, and put right when the lines before it are
// brought up to date.
//
// Patterns are SNOBOL-like (HELP GRAMMARS).  A pattern is parsed into a
// tree, and the tree made into a matcher: a function that tries each way
// the pattern can match, in the order SNOBOL tries them (alternatives
// left to right, the shortest arb and arbno first, breakx on past each
// break character), calling on to what follows with each; the first way
// that lets the whole rule match is the one taken.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package syntax

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

const (
    SYNC_MAX    = 20000 // lines brought up to date for one display
    SYNC_BACK   = 300   // lines before a far line to start coloring
    SYN_DEPTH   = 32    // the most states on the stack
    SYN_EMPTIES = 16    // the most state changes in a row that match nothing
)

// KwSet is a grammar's keywords.
type KwSet struct {
    Words map[string]string // word -> class
    fold  bool              // look words up in lower case
}

// ClsSpec is a rule's class: a class name, the keywords, or the keywords
// with a class for other words.  A nil *ClsSpec is "none".
type ClsSpec struct {
    name string // a class (kind 1), the class for non-keywords (kind 3)
    kw   *KwSet
    kind int // 1 a class, 2 keywords, 3 keywords/CLASS
}

// SynRule is a rule of a state.
type SynRule struct {
    src  string // where it is written: file:line
    text string // as written
    m    mfun
    cls  *ClsSpec
    nxt  string // the state after it, "": the same (+NAME push, =NAME set, "-" pop, "--" pop 2 ...,
    // ?P=A+B branch point P trying A, then B; !P fail: back to branch point P)
    caps  bool        // it captures (: CLASS)
    first *utils.Cset // the characters a match can start with (nil: any)
    pos   int         // the pos(n) a match must start at (0: any)
}

// SynChk is a check rule.
type SynChk struct {
    m     mfun
    cls   *ClsSpec
    nots  map[string]bool // classes it is not tried in, or nil
    msg   string
    first *utils.Cset
    pos   int
}

// Syntax is a syntax, read from a grammar file.
type Syntax struct {
    Name    string
    Exts    []string
    interps []string
    rules   map[string][]*SynRule
    Starts  map[string]utils.Cset
    prods   map[string]*synProdT
    names   []string
    checks  []*SynChk
    sets    map[string]utils.Cset
    Kw      *KwSet
    extends string
    parents map[string]string
    oneline map[string]bool
    eol     map[string]bool // states that end with the line they are in
    Erules  map[string][]*SynRule
    estarts map[string]utils.Cset
    Spell   []string // the classes SET SPELL ON checks (TEXT: what no rule colors); nil: COMMENT STRING
}

// SynRun is a color run: column, length, class.
type SynRun struct {
    Col, N int
    Cls    string
}

// sTree is a pattern tree.
type sTree struct {
    op  string // S SEQ ALT OPT ARBNO CAP LOOK REF REM ARB ANY NOTANY SPAN
    // BREAK BREAKX LEN POS RPOS TAB RTAB SET VAR BAL
    s    string // S: the string; REF: the name; SET VAR: the variable
    a, b *sTree
    cs   utils.Cset
    n    int      // LEN POS RPOS TAB RTAB; REF: the line it is used on
    cls  *ClsSpec // CAP
    neg  bool     // LOOK: ~( )
    imm  bool     // SET: $ (else .)
    v    string   // ANY ... RTAB: the variable whose value is the argument (*v)
    bare bool     // BAL: written without an argument (a production of
    // the grammar's own called bal is that instead)
}

// synBalRefs: where the grammar has a production of its own called bal,
// a bare bal is it, not the built-in one (as before bal was built in).
func (ld *synLoader) synBalRefs(t *sTree) {
    if t == nil {
        return
    }
    if t.op == "BAL" && t.bare {
        if _, ok := ld.prods["bal"]; ok {
            t.op, t.s = "REF", "bal"
        }
    }
    ld.synBalRefs(t.a)
    ld.synBalRefs(t.b)
}

type synProdT struct {
    t    *sTree
    line int
}

// pinfo is what a match of a tree can start with.
type pinfo struct {
    first utils.Cset
    null  bool // it can match the empty string
    pos   int  // the pos(n) it must start at, 0: none
}

type synTok struct {
    k   byte // S string, N name, I integer, P punctuation
    s   string
    n   int
}

var (
    Syntaxes     []*Syntax
    Errors       []string
    synAllChecks []*SynChk
    synPlain     *Syntax
)

// Named is the syntax called name (an abbreviation allowed).
func Named(name string) *Syntax {
    name = utils.Upper(name)
    for _, s := range Syntaxes {
        if s.Name == name {
            return s
        }
    }
    for _, s := range Syntaxes {
        if len(name) >= 1 && strings.HasPrefix(s.Name, name) {
            return s
        }
    }
    return nil
}

// For is the syntax AUTO picks for a file: by its whole name, else
// its extension, else the interpreter on its #! line.
func For(fname, first string, hasFirst bool) *Syntax {
    base := fname[strings.LastIndex(fname, "/")+1:]
    for _, s := range Syntaxes {
        for _, n := range s.names {
            if base == n {
                return s
            }
        }
    }
    if i := strings.LastIndex(fname, "."); i >= 0 && !strings.Contains(fname[i:], "/") {
        ext := utils.Lower(fname[i+1:])
        for _, s := range Syntaxes {
            for _, e := range s.Exts {
                if ext == e {
                    return s
                }
            }
        }
    }
    if hasFirst && strings.HasPrefix(first, "#!") {
        // the program's base name; after env, the first word that is
        // not an option or a setting (#!/usr/bin/env -S python3 -u)
        interp := ""
        w := strings.Fields(first[2:])
        if len(w) > 0 {
            interp = w[0][strings.LastIndex(w[0], "/")+1:]
        }
        if interp == "env" {
            interp = ""
            for _, x := range w[1:] {
                if !strings.HasPrefix(x, "-") && !strings.Contains(x, "=") {
                    interp = x[strings.LastIndex(x, "/")+1:]
                    break
                }
            }
        }
        for _, s := range Syntaxes {
            for _, i := range s.interps {
                if strings.HasPrefix(interp, i) {
                    return s
                }
            }
        }
    }
    return nil
}

// Use colors the lines of view v's file from scratch with syntax
// s (or none).
func Use(v *editor.View, s *Syntax) {
    synSet(v.Fd, s)
    v.Fd.Brackets = nil
    for _, r := range v.Fd.Lines {
        r.Hl = nil
        r.HlOK = false
        r.Start = ""
        r.State = ""
    }
    v.Fd.SynFrom = 1
}

// Runs is the color runs of line l of view v, or fails if the file is
// not colored.
func Runs(v *editor.View, l int) ([]SynRun, bool) {
    fd := v.Fd
    syn := Of(fd)
    if syn == nil && fd.SynAuto {
        syn = synPlainSpec()
    }
    if syn == nil || l < 1 || l > v.Nl() {
        return nil, false
    }
    if fd.SynFrom == 0 {
        fd.SynFrom = v.Nl() + 1
    }
    if l >= fd.SynFrom {
        if l-fd.SynFrom > SYNC_MAX {
            // too far to bring everything up to date: start a little
            // before it, in INIT, and go on from there line by line as
            // usual -- one place to start from for the lines shown (each
            // starting a little before itself lexed them all again, every
            // time), a new one when they are above it or far past it
            g := &fd.SynGuess
            if g[0] == 0 || l < g[0] || l > g[1]+SYNC_MAX || g[0] < fd.SynFrom {
                g[0] = utils.Imax(fd.SynFrom, l-SYNC_BACK)
                g[1] = g[0] - 1
            }
            s0 := "INIT"
            for k := g[0]; k <= l; k++ {
                r := v.Ln(k)
                if k > g[0] {
                    s0 = v.Ln(k - 1).State
                }
                if !r.HlOK || r.Start != s0 {
                    synLex(syn, r, s0)
                }
            }
            g[1] = utils.Imax(g[1], l)
            return toSynRuns(v.Ln(l).Hl), true
        }
        for k := fd.SynFrom; k <= l; k++ {
            r := v.Ln(k)
            s0 := "INIT"
            if k > 1 {
                s0 = v.Ln(k - 1).State
            }
            if !r.HlOK || r.Start != s0 {
                synLex(syn, r, s0)
            }
        }
        fd.SynFrom = l + 1
    }
    r := v.Ln(l)
    if !r.HlOK {
        s0 := "INIT"
        if l > 1 {
            s0 = v.Ln(l - 1).State
        }
        synLex(syn, r, s0)
    }
    return toSynRuns(r.Hl), true
}

func toSynRuns(hl []editor.Run) []SynRun {
    out := make([]SynRun, len(hl))
    for i, x := range hl {
        out[i] = SynRun{x.Off, x.N, x.Attr}
    }
    return out
}

// synLex lexes line record r with syntax syn, starting in state s0.
func synLex(syn *Syntax, r *editor.Line, s0 string) {
    runs, st, notes := Line(syn, r.Text, s0)
    r.Hl = runs
    r.HlOK = true
    r.Notes = notes
    r.Start = s0
    r.State = st
}

// synClsOf is the class of token s for class spec c, or "" if it is not
// colored.
func synClsOf(c *ClsSpec, s string) string {
    if c == nil {
        return ""
    }
    switch c.kind {
    case 1:
        return c.name
    case 2, 3:
        w := s
        if c.kw.fold {
            w = utils.Lower(s)
        }
        if x, ok := c.kw.Words[w]; ok {
            return x
        }
        if c.kind == 3 {
            return c.name
        }
    }
    return ""
}

// capNode is a list of captures, newest first.
type capNode struct {
    col, n int
    cls    *ClsSpec
    next   *capNode
    name   string // a variable given the text ($ or .), not a color
    imm    bool   // ($: seen by the rest of the match)
}

// mfun is a matcher: it tries each way to match at position p of s
// (1-based) in turn, calling k with where each ends and the captures so
// far, until k returns true.
type mfun func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool

// synMatch is what one line's lexing keeps as it matches (each synLine
// its own, so a compiled grammar is not changed by matching): the
// variables' values, the steps it has left, the places each recursive
// production is being matched at (to stop left recursion), the matchers
// made for variables' values, and (QUERY SYNRULE) who is told of each
// rule that matches.
type synMatch struct {
    vals     map[string]string
    budget   int
    active   map[*byte][]int
    deferred map[*byte]map[string]mfun
    trace    func(p0, end int, r *SynRule, caps *capNode, state string)
}

// matchFirst is the end of the first way m matches at p, and its
// captures.
func matchFirst(mc *synMatch, m mfun, s string, p int) (int, *capNode, bool) {
    end := 0
    var got *capNode
    ok := m(mc, s, p, nil, func(q int, c *capNode) bool {
        end = q
        got = c
        return true
    })
    return end, got, ok
}

// Line lexes text from state: the runs, the end state and the check
// rules' messages.
func Line(syn *Syntax, text, state string) ([]editor.Run, string, []string) {
    return synLineTrace(syn, text, state, nil)
}

// synLineTrace is synLine, trace (if not nil) told of each rule that
// matches: where, the rule, its captures, the state it matched in (QUERY
// SYNRULE).
func synLineTrace(syn *Syntax, text, state string,
    trace func(p0, end int, r *SynRule, caps *capNode, state string)) ([]editor.Run, string, []string) {
    // (active and deferred made when first wanted: most grammars want
    // neither)
    mc := &synMatch{budget: synMaxSteps, trace: trace}
    runs := []editor.Run{}
    top := Top(state)
    if _, ok := syn.Erules[top]; !ok {
        state, top = "INIT", "INIT"
    }
    rules := syn.Erules[top]
    starts, hasStarts := syn.estarts[top]
    moved := false
    empties := 0                   // state changes in a row that matched nothing
    var lineVars map[string]string // (set by rules that stay in their state)
    var branches []*synBranch      // the branch points on this line
    vals := func() {
        mc.vals = StateVars(state)
        if len(lineVars) > 0 {
            if mc.vals == nil {
                mc.vals = map[string]string{}
            }
            for k, x := range lineVars {
                mc.vals[k] = x
            }
        }
    }
    vals()
    p := 1
    n := len(text)
    endTried := false
    // fail: back to branch point name, to try its next state; false if
    // there is none (one left on an earlier line is gone)
    fail := func(name string) bool {
        k := synBranchFind(branches, name)
        if k < 0 || branches[k].idx+1 >= len(branches[k].alts) {
            return false
        }
        bp := branches[k]
        branches = branches[:k+1]
        bp.idx++
        runs = runs[:bp.nruns]
        if bp.nruns > 0 {
            runs[bp.nruns-1] = bp.last // (it may have grown since)
        }
        state, lineVars = bp.state, synCopyVars(bp.vars)
        top = Top(state)
        rules = syn.Erules[top]
        starts, hasStarts = syn.estarts[top]
        vals()
        p, empties = bp.p, 0
        endTried = false
        return true
    }
    for {
        if mc.budget <= 0 {
            break // (out of steps: the rest of the line is left as it is)
        }
        if p > n {
            // (at the end of the line, a fail rule that matches there --
            // rpos(0) -> fail P -- goes back, once)
            if endTried || len(branches) == 0 {
                break
            }
            endTried = true
            back := false
            for _, r := range rules {
                if r.nxt == "" || r.nxt[0] != '!' || r.pos != 0 && r.pos != n+1 {
                    continue
                }
                if _, _, ok := matchFirst(mc, r.m, text, n+1); ok && fail(r.nxt[1:]) {
                    back = true
                    break
                }
            }
            if !back {
                break
            }
            continue
        }
        if p > 1 && hasStarts {
            for p <= n && !starts.Has(text[p-1]) {
                p++
            }
        }
        if p > n {
            break
        }
        p0 := p
        var m *SynRule
        var end int
        var caps *capNode
        for _, r := range rules {
            if r.first != nil && !r.first.Has(text[p0-1]) {
                continue
            }
            if r.pos != 0 && p0 != r.pos {
                continue
            }
            e, c, ok := matchFirst(mc, r.m, text, p0)
            // (a match of nothing counts only if the rule changes state:
            // the next state's rules are tried at the same place -- but
            // not without end)
            if ok && (e > p0 || r.nxt != "" && empties < SYN_EMPTIES) {
                m, end, caps = r, e, c
                break
            }
        }
        if m == nil {
            p++
            empties = 0
            continue
        }
        if end == p0 {
            empties++
        } else {
            empties = 0
        }
        nxt := m.nxt
        if nxt != "" && nxt[0] == '!' {
            // (with no branch point to go back to, the fail is a plain
            // match)
            if fail(nxt[1:]) {
                continue
            }
            nxt = ""
        }
        if nxt != "" && nxt[0] == '?' {
            // branch: the first of its states, or the one a fail left
            name, alts, _ := strings.Cut(nxt[1:], "=")
            k := synBranchFind(branches, name)
            if k < 0 || branches[k].p != p0 || branches[k].state != state {
                bp := &synBranch{name: name, alts: strings.Split(alts, "+"), p: p0,
                    state: state, nruns: len(runs), vars: synCopyVars(lineVars)}
                if len(runs) > 0 {
                    bp.last = runs[len(runs)-1]
                }
                branches = append(branches, bp)
                k = len(branches) - 1
            }
            nxt = "+" + branches[k].alts[branches[k].idx]
        }
        if mc.trace != nil {
            mc.trace(p0, end, m, caps, state)
        }
        if c := synClsOf(m.cls, text[p0-1:end-1]); c != "" && end > p0 {
            if k := len(runs) - 1; k >= 0 && runs[k].Attr == c && runs[k].Off+runs[k].N == p0 {
                runs[k].N += end - p0
            } else {
                runs = append(runs, editor.Run{Off: p0, N: end - p0, Attr: c})
            }
        }
        if m.caps {
            var l []*capNode
            for x := caps; x != nil; x = x.next {
                l = append(l, x)
            }
            for i := len(l) - 1; i >= 0; i-- {
                x := l[i]
                if x.n > 0 {
                    if c := synClsOf(x.cls, utils.Subn(text, x.col, x.n)); c != "" {
                        runs = append(runs, editor.Run{Off: x.col, N: x.n, Attr: c})
                    }
                }
            }
        }
        b := synBindings(caps, text)
        if len(b) > 0 && (nxt == "" || nxt[0] == '-') {
            if lineVars == nil {
                lineVars = map[string]string{}
            }
            for _, x := range b {
                lineVars[x[0]] = x[1]
            }
        }
        if nxt != "" {
            state = Next(state, nxt)
            if len(b) > 0 && nxt[0] != '-' {
                state = Attach(state, b)
            }
            top = Top(state)
            rules = syn.Erules[top]
            starts, hasStarts = syn.estarts[top]
            moved = true
        }
        if len(b) > 0 || nxt != "" {
            vals()
        }
        p = end
    }
    // at the end of the line, the state changes that match nothing there
    // (a pop at the end of a statement: what a Sublime Text grammar does
    // by matching the new line, which the editor's lines do not have)
    for k := 0; k < SYN_EMPTIES; k++ {
        var m *SynRule
        var caps *capNode
        for _, r := range rules {
            if r.nxt == "" || r.nxt[0] == '!' || r.first != nil || r.pos != 0 && r.pos != n+1 {
                continue
            }
            if e, c, ok := matchFirst(mc, r.m, text, n+1); ok && e == n+1 {
                // (only a rule that matches nothing because the line
                // ends: one that would take text if there were any --
                // rem, say -- is for the next line)
                if e2, _, ok2 := matchFirst(mc, r.m, text+"\n", n+1); ok2 && e2 > n+1 {
                    continue
                }
                m, caps = r, c
                break
            }
        }
        if m == nil {
            break
        }
        if mc.trace != nil {
            mc.trace(n+1, n+1, m, caps, state)
        }
        b := synBindings(caps, text)
        state = Next(state, m.nxt)
        if len(b) > 0 && m.nxt[0] != '-' {
            state = Attach(state, b)
        }
        top = Top(state)
        rules = syn.Erules[top]
        moved = true
        vals()
    }
    if !moved && syn.oneline[top] {
        state = Next(state, "-")
    }
    // (states that end with the line)
    for i := 0; i < SYN_DEPTH && syn.eol[Top(state)] && state != "INIT"; i++ {
        state = Next(state, "-")
    }
    runs, state, notes := synCheck(mc, syn, text, runs, state)
    if mc.budget <= 0 {
        notes = append(notes, "Coloring stopped on this line: the grammar took too many steps")
    }
    return runs, state, notes
}

// Top is the state in effect in state stack s: its last name.
func Top(s string) string {
    t := s[strings.LastIndex(s, "/")+1:]
    if i := strings.IndexByte(t, '{'); i >= 0 {
        t = t[:i]
    }
    return t
}

// synBranch is a branch point in a line: where it was, and what it was
// like there, to go back to on a fail; which of its states is tried.
type synBranch struct {
    name  string
    alts  []string
    idx   int
    p     int
    state string
    nruns int
    last  editor.Run // the last color run then, as it was
    vars  map[string]string
}

// synBranchFind is the last branch point called name, or -1.
func synBranchFind(l []*synBranch, name string) int {
    for k := len(l) - 1; k >= 0; k-- {
        if l[k].name == name {
            return k
        }
    }
    return -1
}

func synCopyVars(t map[string]string) map[string]string {
    if t == nil {
        return nil
    }
    c := map[string]string{}
    for k, x := range t {
        c[k] = x
    }
    return c
}

// Next is the state stack after stack s and a rule's change nxt (a
// branch, ?P=A+B, goes into its first state).
func Next(s, nxt string) string {
    if nxt[0] == '?' {
        _, alts, _ := strings.Cut(nxt, "=")
        first, _, _ := strings.Cut(alts, "+")
        nxt = "+" + first
    }
    i := strings.LastIndex(s, "/")
    n := strings.Count(s, "/")
    if nxt[0] == '-' {
        // pop, as many times as there are -'s
        for k := 0; k < len(nxt); k++ {
            if i = strings.LastIndex(s, "/"); i < 0 {
                return "INIT"
            }
            s = s[:i]
        }
        return s
    }
    if nxt[0] == '=' || nxt[0] == '+' {
        // set (the last state replaced) or push, then any more pushed:
        // =A+B, +A+B
        parts := strings.Split(nxt[1:], "+")
        if nxt[0] == '=' {
            s = s[:i+1] + parts[0]
            parts = parts[1:]
        }
        for _, x := range parts {
            i = strings.LastIndex(s, "/")
            if n = strings.Count(s, "/"); n+1 < SYN_DEPTH {
                s = s + "/" + x
            } else {
                s = s[:i+1] + x
            }
        }
        return s
    }
    return nxt
}

// synResolve works out each state's rules: its own, then those of the
// states it inherits from.
func synResolve(s *Syntax) {
    s.Erules = map[string][]*SynRule{}
    s.estarts = map[string]utils.Cset{}
    for st := range s.rules {
        var l []*SynRule
        var c utils.Cset
        seen := map[string]bool{}
        x := st
        for x != "" && !seen[x] {
            seen[x] = true
            l = append(l, s.rules[x]...)
            c = c.Union(s.Starts[x])
            x = s.parents[x]
        }
        s.Erules[st] = l
        s.estarts[st] = c
    }
}

// synCheck runs the check rules of syntax syn over line text.
func synCheck(mc *synMatch, syn *Syntax, text string, runs []editor.Run, state string) ([]editor.Run, string, []string) {
    chks := append(append([]*SynChk(nil), syn.checks...), synAllChecks...)
    if len(chks) == 0 {
        return runs, state, nil
    }
    toks := append([]editor.Run(nil), runs...)
    var notes []string
    n := len(text)
    for _, c := range chks {
        p := 1
        for p <= n {
            if c.pos != 0 {
                if c.pos < 1 || c.pos > n+1 {
                    break
                }
                p = c.pos
            } else if c.first != nil {
                q := utils.Upto(*c.first, text, p)
                if q == 0 {
                    break
                }
                p = q
            }
            p0 := p
            matched := false
            if !c.nots[synClassAt(toks, p0)] {
                if e, _, ok := matchFirst(mc, c.m, text, p0); ok && e > p0 {
                    matched = true
                    if cls := synClsOf(c.cls, text[p0-1:e-1]); cls != "" {
                        runs = append(runs, editor.Run{Off: p0, N: e - p0, Attr: cls})
                    }
                    if c.msg != "" {
                        dup := false
                        for _, x := range notes {
                            if x == c.msg {
                                dup = true
                            }
                        }
                        if !dup {
                            notes = append(notes, c.msg)
                        }
                    }
                    p = e
                }
            }
            if !matched {
                p = p0 + 1
                if p0 > n {
                    break
                }
            }
            if c.pos != 0 {
                break
            }
        }
    }
    if len(notes) == 0 {
        notes = nil
    }
    return runs, state, notes
}

// LineMsgs: the messages of the checks that matched the current line,
// if there are no others.
func LineMsgs(v *editor.View) {
    if len(v.Msgs) > 0 {
        return
    }
    l := v.Cur
    if !(1 <= l && l <= v.Nl()) {
        return
    }
    if _, ok := Runs(v, l); !ok {
        return
    }
    for _, m := range v.Ln(l).Notes {
        editor.Msg(v, m)
    }
    if len(v.Msgs) > 0 {
        editor.LspDiagMsgs = v
    }
}

// synClassAt is the class of the token at column p, or "".
func synClassAt(runs []editor.Run, p int) string {
    cls := ""
    for _, r := range runs {
        if r.Off <= p && p < r.Off+r.N {
            cls = r.Attr
        }
    }
    return cls
}

// synPlainSpec is the syntax for a file that has none, so the checks of
// extend * files are made in it too; nil if there are none.
func synPlainSpec() *Syntax {
    if len(synAllChecks) == 0 {
        return nil
    }
    if synPlain == nil {
        s := newSyntax()
        s.Name = ""
        s.rules["INIT"] = nil
        s.Starts["INIT"] = utils.Cset{}
        synResolve(s)
        synPlain = s
    }
    return synPlain
}

func newSyntax() *Syntax {
    return &Syntax{rules: map[string][]*SynRule{}, Starts: map[string]utils.Cset{},
        parents: map[string]string{}, oneline: map[string]bool{},
        eol: map[string]bool{}}
}

func init() { editor.FileGrammar = FileGrammar }
