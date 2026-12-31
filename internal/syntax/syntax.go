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
type mfun func(mc *synMatch, s string, p int, caps *capNode, k mcont) bool

// mcont is a matcher's continuation: told where a match ends and the
// captures so far, true to stop (the whole match has succeeded).
type mcont = func(int, *capNode) bool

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
    lx := &synLexer{syn: syn, text: text, n: len(text), runs: []editor.Run{},
        mc: &synMatch{budget: synMaxSteps, trace: trace}}
    if _, ok := syn.Erules[Top(state)]; !ok {
        state = "INIT"
    }
    lx.setState(state)
    lx.vals()
    lx.scan()
    lx.endPops()
    if !lx.moved && syn.oneline[lx.top] {
        lx.state = Next(lx.state, "-")
    }
    // (states that end with the line)
    for i := 0; i < SYN_DEPTH && syn.eol[Top(lx.state)] && lx.state != "INIT"; i++ {
        lx.state = Next(lx.state, "-")
    }
    runs, state, notes := synCheck(lx.mc, syn, text, lx.runs, lx.state)
    if lx.mc.budget <= 0 {
        notes = append(notes, "Coloring stopped on this line: the grammar took too many steps")
    }
    return runs, state, notes
}

// synLexer is synLineTrace's work on one line.
type synLexer struct {
    syn       *Syntax
    text      string
    n         int // len(text)
    mc        *synMatch
    runs      []editor.Run
    state     string // the state stack
    top       string // its state in effect, and that state's rules:
    rules     []*SynRule
    starts    utils.Cset // (the bytes they can start at, if hasStarts)
    hasStarts bool
    moved     bool              // the state changed on this line
    empties   int               // state changes in a row that matched nothing
    lineVars  map[string]string // (set by rules that stay in their state)
    branches  []*synBranch      // the branch points on this line
    p         int               // where the next match is looked for
    endTried  bool              // a fail at the line's end was tried
}

// setState makes s the state, its rules those tried.
func (lx *synLexer) setState(s string) {
    lx.state, lx.top = s, Top(s)
    lx.rules = lx.syn.Erules[lx.top]
    lx.starts, lx.hasStarts = lx.syn.estarts[lx.top]
}

// vals sets the variables the rules see: the state's, then the line's.
func (lx *synLexer) vals() {
    mc := lx.mc
    mc.vals = StateVars(lx.state)
    if len(lx.lineVars) > 0 {
        if mc.vals == nil {
            mc.vals = map[string]string{}
        }
        for k, x := range lx.lineVars {
            mc.vals[k] = x
        }
    }
}

// fail goes back to branch point name, to try its next state; false if
// there is none (one left on an earlier line is gone).
func (lx *synLexer) fail(name string) bool {
    k := synBranchFind(lx.branches, name)
    if k < 0 || lx.branches[k].idx+1 >= len(lx.branches[k].alts) {
        return false
    }
    bp := lx.branches[k]
    lx.branches = lx.branches[:k+1]
    bp.idx++
    lx.runs = lx.runs[:bp.nruns]
    if bp.nruns > 0 {
        lx.runs[bp.nruns-1] = bp.last // (it may have grown since)
    }
    lx.lineVars = synCopyVars(bp.vars)
    lx.setState(bp.state)
    lx.vals()
    lx.p, lx.empties = bp.p, 0
    lx.endTried = false
    return true
}

// scan matches the rules along the line, coloring what they match and
// changing state as they say.
func (lx *synLexer) scan() {
    text, n := lx.text, lx.n
    lx.p = 1
    for lx.mc.budget > 0 { // (out of steps: the rest of the line is left as it is)
        if lx.p > n {
            if !lx.endFail() {
                return
            }
            continue
        }
        p0 := lx.p
        if p0 > 1 && lx.hasStarts {
            for p0 <= n && !lx.starts.Has(text[p0-1]) {
                p0++
            }
        }
        if p0 > n {
            return
        }
        lx.p = p0
        m, end, caps := lx.match(p0)
        if m == nil {
            lx.p++
            lx.empties = 0
            continue
        }
        if end == p0 {
            lx.empties++
        } else {
            lx.empties = 0
        }
        nxt := m.nxt
        if nxt != "" && nxt[0] == '!' {
            // (with no branch point to go back to, the fail is a plain
            // match)
            if lx.fail(nxt[1:]) {
                continue
            }
            nxt = ""
        }
        if nxt != "" && nxt[0] == '?' {
            nxt = lx.branch(nxt, p0)
        }
        if lx.mc.trace != nil {
            lx.mc.trace(p0, end, m, caps, lx.state)
        }
        lx.color(m, caps, p0, end)
        lx.follow(nxt, synBindings(caps, text))
        lx.p = end
    }
}

// endFail: at the end of the line, a fail rule that matches there --
// rpos(0) -> fail P -- goes back, once; false if none does.
func (lx *synLexer) endFail() bool {
    if lx.endTried || len(lx.branches) == 0 {
        return false
    }
    lx.endTried = true
    n := lx.n
    for _, r := range lx.rules {
        if r.nxt == "" || r.nxt[0] != '!' || r.pos != 0 && r.pos != n+1 {
            continue
        }
        if _, _, ok := matchFirst(lx.mc, r.m, lx.text, n+1); ok && lx.fail(r.nxt[1:]) {
            return true
        }
    }
    return false
}

// match is the first rule that matches at p0, where its match ends, and
// its captures; nil if none does.
func (lx *synLexer) match(p0 int) (*SynRule, int, *capNode) {
    text, b := lx.text, lx.text[p0-1]
    for _, r := range lx.rules {
        if r.first != nil && !r.first.Has(b) {
            continue
        }
        if r.pos != 0 && p0 != r.pos {
            continue
        }
        e, c, ok := matchFirst(lx.mc, r.m, text, p0)
        // (a match of nothing counts only if the rule changes state:
        // the next state's rules are tried at the same place -- but
        // not without end)
        if ok && (e > p0 || r.nxt != "" && lx.empties < SYN_EMPTIES) {
            return r, e, c
        }
    }
    return nil, 0, nil
}

// branch is where branch rule ?name=a+b+... (matched at p0) goes: the
// first of its states, or the next after a fail came back to it.
func (lx *synLexer) branch(nxt string, p0 int) string {
    name, alts, _ := strings.Cut(nxt[1:], "=")
    k := synBranchFind(lx.branches, name)
    if k < 0 || lx.branches[k].p != p0 || lx.branches[k].state != lx.state {
        bp := &synBranch{name: name, alts: strings.Split(alts, "+"), p: p0,
            state: lx.state, nruns: len(lx.runs), vars: synCopyVars(lx.lineVars)}
        if len(lx.runs) > 0 {
            bp.last = lx.runs[len(lx.runs)-1]
        }
        lx.branches = append(lx.branches, bp)
        k = len(lx.branches) - 1
    }
    return "+" + lx.branches[k].alts[lx.branches[k].idx]
}

// color colors what rule m matched (p0 to end), and its captures.
func (lx *synLexer) color(m *SynRule, caps *capNode, p0, end int) {
    text := lx.text
    if c := synClsOf(m.cls, text[p0-1:end-1]); c != "" && end > p0 {
        if k := len(lx.runs) - 1; k >= 0 && lx.runs[k].Attr == c && lx.runs[k].Off+lx.runs[k].N == p0 {
            lx.runs[k].N += end - p0
        } else {
            lx.runs = append(lx.runs, editor.Run{Off: p0, N: end - p0, Attr: c})
        }
    }
    if !m.caps {
        return
    }
    var l []*capNode
    for x := caps; x != nil; x = x.next {
        l = append(l, x)
    }
    for i := len(l) - 1; i >= 0; i-- {
        if x := l[i]; x.n > 0 {
            if c := synClsOf(x.cls, utils.Subn(text, x.col, x.n)); c != "" {
                lx.runs = append(lx.runs, editor.Run{Off: x.col, N: x.n, Attr: c})
            }
        }
    }
}

// follow does what a match says next: nxt, the state to go to ("" to
// stay), and b, the variables it bound -- kept for the line if it stays
// in its state or pops, else given to the state it goes to.
func (lx *synLexer) follow(nxt string, b [][2]string) {
    if len(b) > 0 && (nxt == "" || nxt[0] == '-') {
        if lx.lineVars == nil {
            lx.lineVars = map[string]string{}
        }
        for _, x := range b {
            lx.lineVars[x[0]] = x[1]
        }
    }
    if nxt != "" {
        state := Next(lx.state, nxt)
        if len(b) > 0 && nxt[0] != '-' {
            state = Attach(state, b)
        }
        lx.setState(state)
        lx.moved = true
    }
    if len(b) > 0 || nxt != "" {
        lx.vals()
    }
}

// endPops: at the end of the line, the state changes that match nothing
// there (a pop at the end of a statement: what a Sublime Text grammar
// does by matching the new line, which the editor's lines do not have).
func (lx *synLexer) endPops() {
    text, n := lx.text, lx.n
    for k := 0; k < SYN_EMPTIES; k++ {
        var m *SynRule
        var caps *capNode
        for _, r := range lx.rules {
            if r.nxt == "" || r.nxt[0] == '!' || r.first != nil || r.pos != 0 && r.pos != n+1 {
                continue
            }
            if e, c, ok := matchFirst(lx.mc, r.m, text, n+1); ok && e == n+1 {
                // (only a rule that matches nothing because the line
                // ends: one that would take text if there were any --
                // rem, say -- is for the next line)
                if e2, _, ok2 := matchFirst(lx.mc, r.m, text+"\n", n+1); ok2 && e2 > n+1 {
                    continue
                }
                m, caps = r, c
                break
            }
        }
        if m == nil {
            return
        }
        if lx.mc.trace != nil {
            lx.mc.trace(n+1, n+1, m, caps, lx.state)
        }
        b := synBindings(caps, text)
        state := Next(lx.state, m.nxt)
        if len(b) > 0 && m.nxt[0] != '-' {
            state = Attach(state, b)
        }
        lx.setState(state)
        lx.moved = true
        lx.vals()
    }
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
