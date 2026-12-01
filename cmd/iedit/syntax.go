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

package main

import (
    "os"
    "path/filepath"
    "sort"
    "strconv"
    "strings"
)

const (
    SYNC_MAX    = 20000 // lines brought up to date for one display
    SYNC_BACK   = 300   // lines before a far line to start coloring
    SYN_DEPTH   = 32    // the most states on the stack
    SYN_EMPTIES = 16    // the most state changes in a row that match nothing
)

// KwSet is a grammar's keywords.
type KwSet struct {
    words map[string]string // word -> class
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
    caps  bool  // it captures (: CLASS)
    first *Cset // the characters a match can start with (nil: any)
    pos   int   // the pos(n) a match must start at (0: any)
}

// SynChk is a check rule.
type SynChk struct {
    m     mfun
    cls   *ClsSpec
    nots  map[string]bool // classes it is not tried in, or nil
    msg   string
    first *Cset
    pos   int
}

// Syntax is a syntax, read from a grammar file.
type Syntax struct {
    name    string
    exts    []string
    interps []string
    rules   map[string][]*SynRule
    starts  map[string]Cset
    prods   map[string]*synProdT
    names   []string
    checks  []*SynChk
    sets    map[string]Cset
    kw      *KwSet
    extends string
    parents map[string]string
    oneline map[string]bool
    eol     map[string]bool // states that end with the line they are in
    erules  map[string][]*SynRule
    estarts map[string]Cset
    spell   []string // the classes SET SPELL ON checks (TEXT: what no rule colors); nil: COMMENT STRING
}

// SynRun is a color run: column, length, class.
type SynRun struct {
    col, n int
    cls    string
}

// sTree is a pattern tree.
type sTree struct {
    op  string // S SEQ ALT OPT ARBNO CAP LOOK REF REM ARB ANY NOTANY SPAN
    // BREAK BREAKX LEN POS RPOS TAB RTAB SET VAR BAL
    s    string // S: the string; REF: the name; SET VAR: the variable
    a, b *sTree
    cs   Cset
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
    first Cset
    null  bool // it can match the empty string
    pos   int  // the pos(n) it must start at, 0: none
}

type synTok struct {
    k   byte // S string, N name, I integer, P punctuation
    s   string
    n   int
}

var (
    syntaxes     []*Syntax
    synErrors    []string
    synAllChecks []*SynChk
    synPlain     *Syntax
)

// syntaxNamed is the syntax called name (an abbreviation allowed).
func syntaxNamed(name string) *Syntax {
    name = upper(name)
    for _, s := range syntaxes {
        if s.name == name {
            return s
        }
    }
    for _, s := range syntaxes {
        if len(name) >= 1 && strings.HasPrefix(s.name, name) {
            return s
        }
    }
    return nil
}

// syntaxFor is the syntax AUTO picks for a file: by its whole name, else
// its extension, else the interpreter on its #! line.
func syntaxFor(fname, first string, hasFirst bool) *Syntax {
    base := fname[strings.LastIndex(fname, "/")+1:]
    for _, s := range syntaxes {
        for _, n := range s.names {
            if base == n {
                return s
            }
        }
    }
    if i := strings.LastIndex(fname, "."); i >= 0 && !strings.Contains(fname[i:], "/") {
        ext := lower(fname[i+1:])
        for _, s := range syntaxes {
            for _, e := range s.exts {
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
        for _, s := range syntaxes {
            for _, i := range s.interps {
                if strings.HasPrefix(interp, i) {
                    return s
                }
            }
        }
    }
    return nil
}

// syntaxUse colors the lines of view v's file from scratch with syntax
// s (or none).
func syntaxUse(v *View, s *Syntax) {
    v.fd.syntax = s
    v.fd.brackets = nil
    for _, r := range v.fd.lines {
        r.hl = nil
        r.hlOK = false
        r.start = ""
        r.state = ""
    }
    v.fd.synFrom = 1
}

// synRuns is the color runs of line l of view v, or fails if the file is
// not colored.
func synRuns(v *View, l int) ([]SynRun, bool) {
    fd := v.fd
    syn := fd.syntax
    if syn == nil && fd.synAuto {
        syn = synPlainSpec()
    }
    if syn == nil || l < 1 || l > v.nl() {
        return nil, false
    }
    if fd.synFrom == 0 {
        fd.synFrom = v.nl() + 1
    }
    if l >= fd.synFrom {
        if l-fd.synFrom > SYNC_MAX {
            // too far to bring everything up to date: start a little
            // before it, in INIT, and go on from there line by line as
            // usual -- one place to start from for the lines shown (each
            // starting a little before itself lexed them all again, every
            // time), a new one when they are above it or far past it
            g := &fd.synGuess
            if g[0] == 0 || l < g[0] || l > g[1]+SYNC_MAX || g[0] < fd.synFrom {
                g[0] = imax(fd.synFrom, l-SYNC_BACK)
                g[1] = g[0] - 1
            }
            s0 := "INIT"
            for k := g[0]; k <= l; k++ {
                r := v.ln(k)
                if k > g[0] {
                    s0 = v.ln(k - 1).state
                }
                if !r.hlOK || r.start != s0 {
                    synLex(syn, r, s0)
                }
            }
            g[1] = imax(g[1], l)
            return toSynRuns(v.ln(l).hl), true
        }
        for k := fd.synFrom; k <= l; k++ {
            r := v.ln(k)
            s0 := "INIT"
            if k > 1 {
                s0 = v.ln(k - 1).state
            }
            if !r.hlOK || r.start != s0 {
                synLex(syn, r, s0)
            }
        }
        fd.synFrom = l + 1
    }
    r := v.ln(l)
    if !r.hlOK {
        s0 := "INIT"
        if l > 1 {
            s0 = v.ln(l - 1).state
        }
        synLex(syn, r, s0)
    }
    return toSynRuns(r.hl), true
}

func toSynRuns(hl []Run) []SynRun {
    out := make([]SynRun, len(hl))
    for i, x := range hl {
        out[i] = SynRun{x.off, x.n, x.attr}
    }
    return out
}

// synLex lexes line record r with syntax syn, starting in state s0.
func synLex(syn *Syntax, r *Line, s0 string) {
    runs, st, notes := synLine(syn, r.text, s0)
    r.hl = runs
    r.hlOK = true
    r.notes = notes
    r.start = s0
    r.state = st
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
            w = lower(s)
        }
        if x, ok := c.kw.words[w]; ok {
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

// synLine lexes text from state: the runs, the end state and the check
// rules' messages.
func synLine(syn *Syntax, text, state string) ([]Run, string, []string) {
    return synLineTrace(syn, text, state, nil)
}

// synLineTrace is synLine, trace (if not nil) told of each rule that
// matches: where, the rule, its captures, the state it matched in (QUERY
// SYNRULE).
func synLineTrace(syn *Syntax, text, state string,
    trace func(p0, end int, r *SynRule, caps *capNode, state string)) ([]Run, string, []string) {
    // (active and deferred made when first wanted: most grammars want
    // neither)
    mc := &synMatch{budget: synMaxSteps, trace: trace}
    runs := []Run{}
    top := synTop(state)
    if _, ok := syn.erules[top]; !ok {
        state, top = "INIT", "INIT"
    }
    rules := syn.erules[top]
    starts, hasStarts := syn.estarts[top]
    moved := false
    empties := 0                   // state changes in a row that matched nothing
    var lineVars map[string]string // (set by rules that stay in their state)
    var branches []*synBranch      // the branch points on this line
    vals := func() {
        mc.vals = synStateVars(state)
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
        top = synTop(state)
        rules = syn.erules[top]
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
            if k := len(runs) - 1; k >= 0 && runs[k].attr == c && runs[k].off+runs[k].n == p0 {
                runs[k].n += end - p0
            } else {
                runs = append(runs, Run{p0, end - p0, c})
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
                    if c := synClsOf(x.cls, subn(text, x.col, x.n)); c != "" {
                        runs = append(runs, Run{x.col, x.n, c})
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
            state = synNext(state, nxt)
            if len(b) > 0 && nxt[0] != '-' {
                state = synAttach(state, b)
            }
            top = synTop(state)
            rules = syn.erules[top]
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
        state = synNext(state, m.nxt)
        if len(b) > 0 && m.nxt[0] != '-' {
            state = synAttach(state, b)
        }
        top = synTop(state)
        rules = syn.erules[top]
        moved = true
        vals()
    }
    if !moved && syn.oneline[top] {
        state = synNext(state, "-")
    }
    // (states that end with the line)
    for i := 0; i < SYN_DEPTH && syn.eol[synTop(state)] && state != "INIT"; i++ {
        state = synNext(state, "-")
    }
    runs, state, notes := synCheck(mc, syn, text, runs, state)
    if mc.budget <= 0 {
        notes = append(notes, "Coloring stopped on this line: the grammar took too many steps")
    }
    return runs, state, notes
}

// synTop is the state in effect in state stack s: its last name.
func synTop(s string) string {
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
    last  Run // the last color run then, as it was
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

// synNext is the state stack after stack s and a rule's change nxt (a
// branch, ?P=A+B, goes into its first state).
func synNext(s, nxt string) string {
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
    s.erules = map[string][]*SynRule{}
    s.estarts = map[string]Cset{}
    for st := range s.rules {
        var l []*SynRule
        var c Cset
        seen := map[string]bool{}
        x := st
        for x != "" && !seen[x] {
            seen[x] = true
            l = append(l, s.rules[x]...)
            c = c.Union(s.starts[x])
            x = s.parents[x]
        }
        s.erules[st] = l
        s.estarts[st] = c
    }
}

// synCheck runs the check rules of syntax syn over line text.
func synCheck(mc *synMatch, syn *Syntax, text string, runs []Run, state string) ([]Run, string, []string) {
    chks := append(append([]*SynChk(nil), syn.checks...), synAllChecks...)
    if len(chks) == 0 {
        return runs, state, nil
    }
    toks := append([]Run(nil), runs...)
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
                q := upto(*c.first, text, p)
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
                        runs = append(runs, Run{p0, e - p0, cls})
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

// synLineMsgs: the messages of the checks that matched the current line,
// if there are no others.
func synLineMsgs(v *View) {
    if len(v.msgs) > 0 {
        return
    }
    l := v.cur
    if !(1 <= l && l <= v.nl()) {
        return
    }
    if _, ok := synRuns(v, l); !ok {
        return
    }
    for _, m := range v.ln(l).notes {
        msg(v, m)
    }
    if len(v.msgs) > 0 {
        lsp.diagmsgs = v
    }
}

// synClassAt is the class of the token at column p, or "".
func synClassAt(runs []Run, p int) string {
    cls := ""
    for _, r := range runs {
        if r.off <= p && p < r.off+r.n {
            cls = r.attr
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
        s.name = ""
        s.rules["INIT"] = nil
        s.starts["INIT"] = Cset{}
        synResolve(s)
        synPlain = s
    }
    return synPlain
}

func newSyntax() *Syntax {
    return &Syntax{rules: map[string][]*SynRule{}, starts: map[string]Cset{},
        parents: map[string]string{}, oneline: map[string]bool{},
        eol: map[string]bool{}}
}

// Grammar files

// syntaxInit loads the syntaxes.
func syntaxInit() {
    synErrors = nil
    syntaxes = nil
    synAllChecks = nil
    synPlain = nil
    type ext struct{ path, name string }
    var exts []ext
    synDefcolors = map[string]*Color{}
    dirs := syntaxDirs()
    for i := len(dirs) - 1; i >= 0; i-- {
        d := dirs[i]
        if !isDir(d) {
            continue
        }
        var names []string
        for _, n := range dirFiles(d) {
            if strings.HasSuffix(n, ".syn") {
                names = append(names, n)
            }
        }
        sort.Strings(names)
        for _, n := range names {
            p := d + "/" + n
            if x, ok := synExtends(p); ok {
                exts = append(exts, ext{p, x})
            } else if s, ok := synLoad(p, nil); ok {
                for k, o := range syntaxes {
                    if o != nil && o.name == s.name {
                        syntaxes[k] = nil
                        break
                    }
                }
                syntaxes = append([]*Syntax{s}, syntaxes...)
            }
        }
    }
    var l []*Syntax
    for _, s := range syntaxes {
        if s != nil {
            l = append(l, s)
        }
    }
    syntaxes = l
    for _, x := range exts {
        synExtend(x.path, x.name)
    }
}

// synExtends is the syntax file path extends (NAME or *).
func synExtends(path string) (string, bool) {
    data, err := os.ReadFile(path)
    if err != nil {
        return "", false
    }
    for _, l := range splitLines(string(data)) {
        sc := scan(l)
        sc.Many(cs(" \t"))
        if sc.AtEnd() || sc.Match("#") {
            continue
        }
        if sc.Match("extend") {
            if _, ok := sc.Many(cs(" \t")); ok {
                x := upper(sc.UptoOrEnd(cs(" \t#")))
                return x, true
            }
        }
        break
    }
    return "", false
}

// synExtend loads extend file path and adds it to syntax name (* for
// every file).
func synExtend(path, name string) {
    var base *Syntax
    if name != "*" {
        for _, x := range syntaxes {
            if x.name == name {
                base = x
            }
        }
        if base == nil {
            synErrors = append(synErrors, path+": extend "+name+": no such syntax")
            return
        }
    }
    s, ok := synLoad(path, base)
    if !ok {
        return
    }
    if base == nil {
        synAllChecks = append(synAllChecks, s.checks...)
        return
    }
    base.checks = append(base.checks, s.checks...)
    if s.spell != nil {
        base.spell = s.spell
    }
    for st, rs := range s.rules {
        base.rules[st] = append(base.rules[st], rs...)
        base.starts[st] = base.starts[st].Union(s.starts[st])
    }
    for st, p := range s.parents {
        base.parents[st] = p
    }
    for st := range s.oneline {
        base.oneline[st] = true
    }
    for st := range s.eol {
        base.eol[st] = true
    }
    synResolve(base)
}

// syntaxDirs is the syntax path.
func syntaxDirs() []string { return configSubdirs("IEDIT_SYNTAX", "syntax") }

// synErr notes a grammar error.
func (ld *synLoader) synErr(s string) {
    synErrors = append(synErrors, ld.file+":"+itoa(ld.lineno)+": "+s)
}

type synRuleDef struct {
    st   string
    t    *sTree
    cls  *ClsSpec
    nxt  string
    line int
    text string // as written (for QUERY SYNRULE)
}

type synChkDef struct {
    t    *sTree
    cls  *ClsSpec
    nots map[string]bool
    msg  string
    line int
}

// synLoad loads grammar file name; fails with the errors noted in
// synErrors.
// synStateRef is a state a grammar's line names (to check it is there).
type synStateRef struct {
    st   string
    line int
}

// synLoader is what synLoad keeps as it reads a grammar file: the syntax
// being made, the one it extends, its keywords and colors, the rules and
// checks read (compiled once every production is known), the states they
// name, and the state (or check section) the lines are in.
type synLoader struct {
    s, base *Syntax
    kw      *KwSet // its keywords (the base's, extending one)
    file    string // the file, and the line read (for errors)
    lineno  int

    // the grammar's character sets (set), productions (let, ::=) and
    // variables, and what is worked out about the productions: their
    // matchers, their first characters ..., which are recursive
    sets      map[string]Cset
    prods     map[string]*synProdT
    pcache    map[string]mfun
    pinfo     map[string]pinfo
    recursive map[string]bool
    varNames  map[string]bool

    // the tokens of the line being read, and the next one's index (1 the
    // first)
    toks []synTok
    ti   int

    colors map[string]*Color
    refs   []synStateRef
    rules  []synRuleDef
    checks []synChkDef
    st     string
    hasSt  bool
    chk    bool
}

// synIdc is the characters of a grammar's names.
var synIdc = csLetters.Union(csDigits).Union(cs("_"))

// synLoad reads grammar file name (extending base, if not nil): its
// lines read, then its rules and checks compiled; false, the errors in
// synErrors, if it has any.
func synLoad(name string, base *Syntax) (*Syntax, bool) {
    data, err := os.ReadFile(name)
    if err != nil {
        return nil, false
    }
    // (its colors kept to one side until it has loaded: a grammar with
    // errors leaves none)
    ld := &synLoader{s: newSyntax(), base: base, kw: &KwSet{words: map[string]string{}},
        colors: map[string]*Color{}, file: name, sets: map[string]Cset{},
        prods: map[string]*synProdT{}, pcache: map[string]mfun{}}
    if base != nil {
        for k, x := range base.sets {
            ld.sets[k] = x
        }
        for k, x := range base.prods {
            ld.prods[k] = x
        }
        ld.kw = base.kw
    }
    ld.s.kw = ld.kw
    nerr := len(synErrors)
    for _, line := range splitLines(string(data)) {
        ld.lineno++
        ld.line(line)
    }
    ld.compile()
    ld.checkStates()
    if len(synErrors) > nerr {
        return nil, false
    }
    for k, c := range ld.colors {
        synDefcolors[k] = c
    }
    s := ld.s
    s.prods = ld.prods
    s.sets = ld.sets
    synResolve(s)
    return s, true
}

// line reads one line of a grammar file: a production (NAME ::=
// pattern), a directive (syntax, state, set, keywords ...), a rule
// (pattern => CLASS [-> STATE]) or, after check, a check.
func (ld *synLoader) line(line string) {
    if ld.synProdLine(line) {
        return
    }
    sc := scan(line)
    sc.Many(cs(" \t"))
    if sc.AtEnd() || sc.Match("#") {
        return
    }
    word, _ := sc.Many(csLetters)
    // (a directive is a word on its own: fold_expr = ... and state =>
    // KEYWORD are rules, not directives)
    if !sc.AtEnd() && synIdc.Has(sc.Peek()) {
        word = ""
    }
    sc.Many(cs(" \t"))
    if p := sc.Pos; sc.Match("=>") || sc.Match("->") {
        word = ""
        sc.Pos = p
    }
    rest := sc.TabEnd()
    w := wordList(rest)
    switch word {
    case "syntax":
        if len(w) > 0 {
            ld.s.name = upper(w[0])
        } else {
            ld.synErr("syntax needs a name")
        }
    case "extend":
        if len(w) > 0 {
            ld.s.extends = upper(w[0])
        } else {
            ld.synErr("extend needs a syntax name, or *")
        }
    case "check":
        ld.st, ld.hasSt = "", false
        ld.chk = true
    case "extensions":
        for _, x := range w {
            ld.s.exts = append(ld.s.exts, lower(x))
        }
    case "interpreters":
        ld.s.interps = append(ld.s.interps, w...)
    case "names":
        ld.s.names = append(ld.s.names, w...)
    case "fold":
        ld.kw.fold = true
    case "spell":
        if len(w) == 0 {
            ld.synErr("spell needs class names (TEXT for what no rule colors)")
            return
        }
        ld.s.spell = nil
        for _, x := range w {
            ld.s.spell = append(ld.s.spell, upper(x))
        }
    case "color", "colour":
        if len(w) == 0 {
            return
        }
        x := upper(w[0])
        c := color("DEFAULT", "NONE", false)
        w = parseColor(w[1:], c, false)
        if len(w) > 0 {
            ld.synErr("not a color: " + w[0])
            return
        }
        ld.colors[x] = c
    case "keywords":
        if len(w) == 0 {
            return
        }
        cls := upper(w[0])
        for _, x := range w[1:] {
            ld.kw.words[x] = cls
        }
    case "set", "let":
        ld.setLine(word, rest)
    case "state":
        ld.stateLine(rest)
    default:
        if ld.chk {
            ld.checkLine(line)
        } else {
            ld.ruleLine(line)
        }
    }
}

// synProdLine: is line a production (NAME ::= pattern)?  If so it is
// read, the production made.
func (ld *synLoader) synProdLine(line string) bool {
    sc := scan(line)
    sc.Many(cs(" \t"))
    x, ok := sc.Many(synIdc)
    if !ok {
        return false
    }
    sc.Many(cs(" \t"))
    if !sc.Match("::=") {
        return false
    }
    toks, ok := ld.synTokens(line[find("::=", line, 1)+2:])
    if !ok {
        return true
    }
    ld.toks, ld.ti = toks, 1
    if t, ok := ld.synExpr(); ok {
        if ld.synProd(x, t) && ld.ti <= len(ld.toks) {
            ld.synErr("unexpected " + ld.synTokimage())
        }
    }
    return true
}

// setLine reads a set (set NAME = characters) or a let (let NAME =
// pattern) line; rest is what follows the word.
func (ld *synLoader) setLine(word, rest string) {
    sc := scan(rest)
    x, _ := sc.Many(synIdc)
    sc.Many(cs(" \t"))
    if x == "" || !sc.Match("=") {
        ld.synErr("expected: " + word + " name = ...")
        return
    }
    toks, ok := ld.synTokens(sc.TabEnd())
    if !ok {
        return
    }
    ld.toks, ld.ti = toks, 1
    if word == "set" {
        c, ok := ld.synCset()
        if !ok {
            return
        }
        ld.sets[x] = c
    } else {
        t, ok := ld.synExpr()
        if !ok || !ld.synProd(x, t) {
            return
        }
    }
    if ld.ti <= len(ld.toks) {
        ld.synErr("unexpected " + ld.synTokimage())
    }
}

// stateLine reads a state line: state NAME [: PARENT] [oneline] [eol] --
// the rules after it are that state's.
func (ld *synLoader) stateLine(rest string) {
    sc := scan(rest)
    x, ok := sc.Many(synIdc)
    if !ok {
        ld.synErr("state needs a name")
        return
    }
    ld.st = upper(x)
    sc.Many(cs(" \t"))
    if sc.Match(":") {
        sc.Many(cs(" \t"))
        x, ok := sc.Many(synIdc)
        if !ok {
            ld.synErr("expected a state after :")
            return
        }
        ld.s.parents[ld.st] = upper(x)
        ld.refs = append(ld.refs, synStateRef{upper(x), ld.lineno})
        sc.Many(cs(" \t"))
    }
    bad := false
    for {
        x, ok := sc.Many(csLetters)
        if !ok {
            break
        }
        if x == "oneline" {
            ld.s.oneline[ld.st] = true
        } else if x == "eol" {
            ld.s.eol[ld.st] = true
        } else {
            ld.synErr("unexpected " + x)
            bad = true
            break
        }
        sc.Many(cs(" \t"))
    }
    if bad {
        return
    }
    if !(sc.AtEnd() || sc.Match("#")) {
        ld.synErr("unexpected " + sc.TabEnd())
        return
    }
    ld.hasSt = true
    if _, ok := ld.s.rules[ld.st]; !ok {
        ld.s.rules[ld.st] = []*SynRule{}
    }
    ld.chk = false
}

// patternClass reads the start of a rule or a check: pattern => CLASS,
// the tokens after it left at ld.ti; false (an error said) if it is wrong.
func (ld *synLoader) patternClass(line string) (*sTree, *ClsSpec, bool) {
    toks, ok := ld.synTokens(line)
    if !ok {
        return nil, nil, false
    }
    ld.toks, ld.ti = toks, 1
    x, ok := ld.synExpr()
    if !ok || !ld.synWant("=>") {
        return nil, nil, false
    }
    cls, ok := ld.synClsSpec(ld.kw)
    if !ok {
        return nil, nil, false
    }
    return x, cls, true
}

// checkLine reads a check: pattern => CLASS [not CLASS ...] ["message"].
func (ld *synLoader) checkLine(line string) {
    x, cls, ok := ld.patternClass(line)
    if !ok {
        return
    }
    var nots map[string]bool
    note := ""
    if t, ok := ld.synTokAt(ld.ti); ok && t.k == 'N' && t.s == "not" {
        ld.ti++
        nots = map[string]bool{}
        for {
            t, ok := ld.synTokAt(ld.ti)
            if !ok || t.k != 'N' {
                break
            }
            nots[upper(t.s)] = true
            ld.ti++
        }
        if len(nots) == 0 {
            ld.synErr("expected classes after not")
            return
        }
    }
    if t, ok := ld.synTokAt(ld.ti); ok && t.k == 'S' {
        note = t.s
        ld.ti++
    }
    if ld.ti <= len(ld.toks) {
        ld.synErr("unexpected " + ld.synTokimage())
        return
    }
    ld.checks = append(ld.checks, synChkDef{x, cls, nots, note, ld.lineno})
}

// ruleLine reads a rule: pattern => CLASS [-> STATE].
func (ld *synLoader) ruleLine(line string) {
    if !ld.hasSt {
        ld.synErr("a rule before any state")
        return
    }
    x, cls, ok := ld.patternClass(line)
    if !ok {
        return
    }
    nxt := ""
    if ld.ti <= len(ld.toks) {
        n, states, ok := ld.synRuleNext()
        if !ok {
            return
        }
        nxt = n
        for _, x := range states {
            ld.refs = append(ld.refs, synStateRef{x, ld.lineno})
        }
    }
    if ld.ti <= len(ld.toks) {
        ld.synErr("unexpected " + ld.synTokimage())
        return
    }
    ld.rules = append(ld.rules, synRuleDef{ld.st, x, cls, nxt, ld.lineno, strings.TrimSpace(line)})
}

// synRuleNext reads a rule's -> part (the tokens at ld.ti): pop [n],
// push A [B ...], set A [B ...], branch P A [B ...], fail P, or a state
// -- the rule's next-state code (-, +A, =A, ?P=A+B, !P or A), the states
// it names, and false (an error said) if it is wrong.
func (ld *synLoader) synRuleNext() (string, []string, bool) {
    nxt := ""
    var states []string
    if !ld.synWant("->") {
        return "", nil, false
    }
    t, ok := ld.synTokAt(ld.ti)
    if !ok {
        ld.synErr("expected a state after ->")
        return "", nil, false
    }
    ld.ti++
    if t.k == 'N' && lower(t.s) == "pop" {
        nxt = "-"
        // (pop n: n states)
        if u, ok := ld.synTokAt(ld.ti); ok && u.k == 'I' {
            ld.ti++
            nxt = strings.Repeat("-", max(1, min(u.n, SYN_DEPTH)))
        }
    } else if u, ok := ld.synTokAt(ld.ti); ok && u.k == 'N' && t.k == 'N' &&
        (lower(t.s) == "branch" || lower(t.s) == "fail") {
        // branch P A B: branch point P, trying state A,
        // then B ... (in the line) on a fail P
        w := lower(t.s)
        ld.ti++
        if w == "fail" {
            nxt = "!" + upper(synTokStr(u))
        } else {
            var alts []string
            for {
                t, ok = ld.synTokAt(ld.ti)
                if !ok || t.k != 'N' {
                    break
                }
                ld.ti++
                alts = append(alts, upper(synTokStr(t)))
                states = append(states, upper(synTokStr(t)))
            }
            if len(alts) == 0 {
                ld.synErr("expected the states a branch tries")
                return "", nil, false
            }
            nxt = "?" + upper(synTokStr(u)) + "=" + strings.Join(alts, "+")
        }
    } else {
        if t.k == 'N' && (lower(t.s) == "push" || lower(t.s) == "set") {
            w := lower(t.s)
            t, ok = ld.synTokAt(ld.ti)
            if !ok {
                ld.synErr("expected a state after " + w)
                return "", nil, false
            }
            ld.ti++
            nxt = map[string]string{"push": "+", "set": "="}[w]
            // (push A B: several, the last on top)
            for {
                nxt += upper(synTokStr(t))
                states = append(states, upper(synTokStr(t)))
                u, ok := ld.synTokAt(ld.ti)
                if !ok || u.k != 'N' {
                    break
                }
                t = u
                ld.ti++
                nxt += "+"
            }
        } else {
            nxt += upper(synTokStr(t))
            states = append(states, upper(synTokStr(t)))
        }
    }
    return nxt, states, true
}

// compile compiles the rules and checks read, now that every production
// is known, into the syntax's states.
func (ld *synLoader) compile() {
    for _, p := range ld.prods {
        ld.synBalRefs(p.t)
    }
    for _, r := range ld.rules {
        ld.synBalRefs(r.t)
    }
    for _, r := range ld.checks {
        ld.synBalRefs(r.t)
    }
    ld.synRecursion()
    ld.synFixpoint()
    ld.varNames = map[string]bool{}
    for _, p := range ld.prods {
        ld.synCollectVars(p.t)
    }
    for _, r := range ld.rules {
        ld.synCollectVars(r.t)
    }
    for _, r := range ld.checks {
        ld.synCollectVars(r.t)
    }
    for _, r := range ld.rules {
        ld.lineno = r.line
        m, ok := ld.synCompile(r.t)
        if !ok {
            continue
        }
        p := ld.synInfo(r.t)
        rule := &SynRule{m: m, cls: r.cls, nxt: r.nxt, caps: ld.synHasCaps(r.t, map[string]bool{}), pos: p.pos,
            src: filepath.Base(ld.file) + ":" + itoa(r.line), text: r.text}
        if !p.null {
            f := p.first
            rule.first = &f
        }
        ld.s.rules[r.st] = append(ld.s.rules[r.st], rule)
        if p.pos != 1 {
            if p.null {
                ld.s.starts[r.st] = csAll
            } else {
                ld.s.starts[r.st] = ld.s.starts[r.st].Union(p.first)
            }
        } else if _, ok := ld.s.starts[r.st]; !ok {
            ld.s.starts[r.st] = Cset{}
        }
    }
    for _, r := range ld.checks {
        ld.lineno = r.line
        m, ok := ld.synCompile(r.t)
        if !ok {
            continue
        }
        p := ld.synInfo(r.t)
        c := &SynChk{m: m, cls: r.cls, nots: r.nots, msg: r.msg, pos: p.pos}
        if !p.null {
            f := p.first
            c.first = &f
        }
        ld.s.checks = append(ld.s.checks, c)
    }
}

// checkStates says what a grammar lacks: a syntax (or extend) line, an
// INIT state, a state a line names.
func (ld *synLoader) checkStates() {
    if ld.s.name == "" && ld.s.extends == "" {
        ld.synErr("no syntax line (or extend)")
    }
    if _, ok := ld.s.rules["INIT"]; ld.s.extends == "" && !ok {
        ld.synErr("no INIT state")
    }
    for _, x := range ld.refs {
        _, ok := ld.s.rules[x.st]
        okBase := false
        if ld.base != nil {
            _, okBase = ld.base.rules[x.st]
        }
        if !ok && !okBase {
            ld.lineno = x.line
            ld.synErr("no state " + x.st)
        }
    }
}

// synProd defines production name as tree t.
func (ld *synLoader) synProd(name string, t *sTree) bool {
    if _, ok := ld.prods[name]; ok {
        ld.synErr(name + " is defined twice")
        return false
    }
    ld.prods[name] = &synProdT{t, ld.lineno}
    return true
}

func (ld *synLoader) synTokAt(i int) (synTok, bool) {
    if i < 1 || i > len(ld.toks) {
        return synTok{}, false
    }
    return ld.toks[i-1], true
}

func synTokStr(t synTok) string {
    if t.k == 'I' {
        return itoa(t.n)
    }
    return t.s
}

// synClsSpec is the class at the next token.
func (ld *synLoader) synClsSpec(kw *KwSet) (*ClsSpec, bool) {
    t, ok := ld.synTokAt(ld.ti)
    if !ok || t.k != 'N' {
        ld.synErr("expected a class, found " + ld.synTokimage())
        return nil, false
    }
    ld.ti++
    c := t.s
    if c == "none" {
        return nil, true
    }
    if c == "keywords" {
        if !ld.synAt("/") {
            return &ClsSpec{kw: kw, kind: 2}, true
        }
        ld.ti++
        t, ok := ld.synTokAt(ld.ti)
        if !ok || t.k != 'N' {
            ld.synErr("missing class")
            return nil, false
        }
        ld.ti++
        return &ClsSpec{name: upper(t.s), kw: kw, kind: 3}, true
    }
    return &ClsSpec{name: upper(c), kind: 1}, true
}

// synTokens is the tokens of s; fails (with an error) on a bad character.
func (ld *synLoader) synTokens(s string) ([]synTok, bool) {
    var l []synTok
    sc := scan(s)
    idc := csLetters.Union(csDigits).Union(cs("_"))
    for {
        sc.Many(cs(" \t"))
        if sc.AtEnd() || sc.Match("#") {
            break
        }
        if c := sc.Peek(); c == '"' || c == '\'' {
            q, _ := sc.Move(1)
            var t strings.Builder
            for {
                if sc.AtEnd() {
                    ld.synErr("unterminated string")
                    return nil, false
                }
                if sc.Match(q) {
                    break
                }
                if sc.Match("\\") {
                    e, ok := sc.Move(1)
                    if !ok {
                        ld.synErr("bad escape")
                        return nil, false
                    }
                    switch e {
                    case "t":
                        t.WriteString("\t")
                    case "n":
                        t.WriteString("\n")
                    case "x":
                        h, ok := sc.Move(2)
                        n, ok2 := number("16r" + h)
                        if !ok || !ok2 {
                            ld.synErr("bad \\x")
                            return nil, false
                        }
                        t.WriteByte(byte(n))
                    default:
                        t.WriteString(e)
                    }
                } else {
                    c, _ := sc.Move(1)
                    t.WriteString(c)
                }
            }
            l = append(l, synTok{k: 'S', s: t.String()})
        } else if d, ok := sc.Many(csDigits); ok {
            n, _ := number(d)
            l = append(l, synTok{k: 'I', n: n})
        } else if x, ok := sc.Many(idc); ok {
            l = append(l, synTok{k: 'N', s: x})
        } else if sc.Match("=>") {
            l = append(l, synTok{k: 'P', s: "=>"})
        } else if sc.Match("->") {
            l = append(l, synTok{k: 'P', s: "->"})
        } else if sc.Match("::=") {
            l = append(l, synTok{k: 'P', s: "::="})
        } else if p, ok := sc.Any(cs("()[]|~&,:/.$*")); ok {
            l = append(l, synTok{k: 'P', s: p})
        } else {
            c, _ := sc.Move(1)
            ld.synErr("unexpected " + iconImage(c))
            return nil, false
        }
    }
    return l, true
}

// iconImage is s as Icon's image() shows a string.
func iconImage(s string) string {
    const hex = "0123456789abcdef"
    var b strings.Builder
    b.WriteByte('"')
    for i := 0; i < len(s); i++ {
        c := s[i]
        switch c {
        case '"':
            b.WriteString("\\\"")
        case '\\':
            b.WriteString("\\\\")
        case '\b':
            b.WriteString("\\b")
        case '\t':
            b.WriteString("\\t")
        case '\n':
            b.WriteString("\\n")
        case '\v':
            b.WriteString("\\v")
        case '\f':
            b.WriteString("\\f")
        case '\r':
            b.WriteString("\\r")
        case 27:
            b.WriteString("\\e")
        case 127:
            b.WriteString("\\d")
        default:
            if c < 32 || c > 126 {
                b.WriteString("\\x" + string([]byte{hex[c/16], hex[c%16]}))
            } else {
                b.WriteByte(c)
            }
        }
    }
    b.WriteByte('"')
    return b.String()
}

// synTokimage is the image of the next token.
func (ld *synLoader) synTokimage() string {
    t, ok := ld.synTokAt(ld.ti)
    if !ok {
        return "end of line"
    }
    if t.k == 'I' {
        return itoa(t.n)
    }
    return iconImage(t.s)
}

// synWant expects punctuation p next.
func (ld *synLoader) synWant(p string) bool {
    if ld.synAt(p) {
        ld.ti++
        return true
    }
    ld.synErr("expected " + p + ", found " + ld.synTokimage())
    return false
}

// synAt: is punctuation p next?
func (ld *synLoader) synAt(p string) bool {
    t, ok := ld.synTokAt(ld.ti)
    return ok && t.k == 'P' && t.s == p
}

// Parsing a pattern into a tree

// synExpr: pattern := seq { | seq }.
func (ld *synLoader) synExpr() (*sTree, bool) {
    a, ok := ld.synSeq()
    if !ok {
        return nil, false
    }
    for ld.synAt("|") {
        ld.ti++
        b, ok := ld.synSeq()
        if !ok {
            return nil, false
        }
        a = &sTree{op: "ALT", a: a, b: b}
    }
    return a, true
}

// synSeq: seq := item [: CLASS] { item [: CLASS] }.
func (ld *synLoader) synSeq() (*sTree, bool) {
    stop := func(ps ...string) bool {
        for _, p := range ps {
            if ld.synAt(p) {
                return true
            }
        }
        return false
    }
    if ld.ti > len(ld.toks) || stop("|", ")", "]", "=>", "->", ":") {
        ld.synErr("missing pattern before " + ld.synTokimage())
        return nil, false
    }
    a, ok := ld.synItem()
    if !ok {
        return nil, false
    }
    if a, ok = ld.synCapture(a); !ok {
        return nil, false
    }
    for !(ld.ti > len(ld.toks) || stop("|", ")", "]", "=>", "->", ",")) {
        b, ok := ld.synItem()
        if !ok {
            return nil, false
        }
        if b, ok = ld.synCapture(b); !ok {
            return nil, false
        }
        a = &sTree{op: "SEQ", a: a, b: b}
    }
    return a, true
}

// synCapture is item tree t with what follows it: ": CLASS" colors what
// it matches, "$ name" and ". name" give it to a variable (as SNOBOL's
// immediate and conditional assignments), any number of them.
func (ld *synLoader) synCapture(t *sTree) (*sTree, bool) {
    for {
        switch {
        case ld.synAt(":"):
            ld.ti++
            c, ok := ld.synClsSpec(ld.kw)
            if !ok {
                return nil, false
            }
            t = &sTree{op: "CAP", a: t, cls: c}
        case ld.synAt("$") || ld.synAt("."):
            imm := ld.synAt("$")
            ld.ti++
            x, ok := ld.synTokAt(ld.ti)
            if !ok || x.k != 'N' {
                ld.synErr("expected a variable after $ or ., found " + ld.synTokimage())
                return nil, false
            }
            ld.ti++
            t = &sTree{op: "SET", a: t, s: x.s, imm: imm}
        default:
            return t, true
        }
    }
}

func seqT(a, b *sTree) *sTree { return &sTree{op: "SEQ", a: a, b: b} }
func altT(a, b *sTree) *sTree { return &sTree{op: "ALT", a: a, b: b} }
func strT(s string) *sTree    { return &sTree{op: "S", s: s} }

// synItem parses one item of a grammar's pattern, from token ld.ti on: a
// string, a set, a name, a group, a function (span, bal ...), with what
// follows it (repetition, capture); false (an error said) if it cannot.
func (ld *synLoader) synItem() (*sTree, bool) {
    t, ok := ld.synTokAt(ld.ti)
    if !ok {
        ld.synErr("missing pattern")
        return nil, false
    }
    ld.ti++
    switch t.k {
    case 'S':
        return strT(t.s), true
    case 'P':
        switch t.s {
        case "(":
            a, ok := ld.synExpr()
            if !ok || !ld.synWant(")") {
                return nil, false
            }
            return a, true
        case "[":
            a, ok := ld.synExpr()
            if !ok || !ld.synWant("]") {
                return nil, false
            }
            return &sTree{op: "OPT", a: a}, true
        case "*":
            // *name: the variable's value, as text to match
            x, ok := ld.synTokAt(ld.ti)
            if !ok || x.k != 'N' {
                ld.synErr("expected a variable after *, found " + ld.synTokimage())
                return nil, false
            }
            ld.ti++
            return &sTree{op: "VAR", s: x.s}, true
        case "&", "~":
            if !ld.synWant("(") {
                return nil, false
            }
            a, ok := ld.synExpr()
            if !ok || !ld.synWant(")") {
                return nil, false
            }
            return &sTree{op: "LOOK", a: a, neg: t.s == "~"}, true
        }
        ld.synErr("unexpected " + iconImage(t.s))
        return nil, false
    case 'I':
        ld.synErr("unexpected number " + itoa(t.n))
        return nil, false
    }
    n := t.s
    csFn := func(op string) (*sTree, bool) {
        if v, ok := ld.synDeferArg(); ok {
            return &sTree{op: op, v: v}, true
        }
        c, ok := ld.synCsetArg()
        if !ok {
            return nil, false
        }
        return &sTree{op: op, cs: c}, true
    }
    intFn := func(op string) (*sTree, bool) {
        if v, ok := ld.synDeferArg(); ok {
            return &sTree{op: op, v: v}, true
        }
        k, ok := ld.synIntArg()
        if !ok {
            return nil, false
        }
        return &sTree{op: op, n: k}, true
    }
    switch n {
    case "rem":
        return &sTree{op: "REM"}, true
    case "arb":
        return &sTree{op: "ARB"}, true
    case "any":
        return csFn("ANY")
    case "notany":
        return csFn("NOTANY")
    case "span":
        return csFn("SPAN")
    case "break":
        return csFn("BREAK")
    case "breakx":
        return csFn("BREAKX")
    case "len":
        return intFn("LEN")
    case "pos":
        return intFn("POS")
    case "rpos":
        return intFn("RPOS")
    case "tab":
        return intFn("TAB")
    case "rtab":
        return intFn("RTAB")
    case "bal":
        // bal, bal() or bal("([{}])"): openers, then their closers in
        // mirror order; ( and ) without one
        pairs, bare := "()", true
        if ld.synAt("(") {
            bare = false
            if t, ok := ld.synTokAt(ld.ti + 1); ok && t.k == 'P' && t.s == ")" {
                ld.ti += 2
            } else {
                q, ok := ld.synStrArg()
                if !ok {
                    return nil, false
                }
                if why := balCheck(q); why != "" {
                    ld.synErr("bal: " + why)
                    return nil, false
                }
                pairs = q
            }
        }
        return &sTree{op: "BAL", s: pairs, bare: bare, n: ld.lineno}, true
    case "arbno":
        if !ld.synWant("(") {
            return nil, false
        }
        a, ok := ld.synExpr()
        if !ok || !ld.synWant(")") {
            return nil, false
        }
        return &sTree{op: "ARBNO", a: a}, true
    case "quoted":
        q, ok := ld.synStrArg()
        if !ok {
            return nil, false
        }
        body := &sTree{op: "ARBNO", a: altT(&sTree{op: "SPAN", cs: cs(q + "\\").Not()},
            seqT(strT("\\"), &sTree{op: "LEN", n: 1}))}
        return seqT(strT(q), seqT(body, altT(strT(q), &sTree{op: "RPOS", n: 0}))), true
    case "doubled":
        q, ok := ld.synStrArg()
        if !ok {
            return nil, false
        }
        // (the closing quote is one not doubled: ARBNO is shortest first,
        // and would otherwise end 'it''s' at the first ' of '')
        body := &sTree{op: "ARBNO", a: altT(&sTree{op: "SPAN", cs: cs(q).Not()}, strT(q+q))}
        end := seqT(strT(q), &sTree{op: "LOOK", neg: true, a: strT(q)})
        return seqT(strT(q), seqT(body, altT(end, &sTree{op: "RPOS", n: 0}))), true
    }
    return &sTree{op: "REF", s: n, n: ld.lineno}, true
}

// synDeferArg: an argument "(*name)", the variable's value when the
// pattern is matched (a set of characters, or a number).
func (ld *synLoader) synDeferArg() (string, bool) {
    var t [4]synTok
    for i := range t {
        x, ok := ld.synTokAt(ld.ti + i)
        if !ok {
            return "", false
        }
        t[i] = x
    }
    if t[0].k == 'P' && t[0].s == "(" && t[1].k == 'P' && t[1].s == "*" &&
        t[2].k == 'N' && t[3].k == 'P' && t[3].s == ")" {
        ld.ti += 4
        return t[2].s, true
    }
    return "", false
}

func (ld *synLoader) synCsetArg() (Cset, bool) {
    if !ld.synWant("(") {
        return Cset{}, false
    }
    c, ok := ld.synCset()
    if !ok || !ld.synWant(")") {
        return Cset{}, false
    }
    return c, true
}

func (ld *synLoader) synIntArg() (int, bool) {
    if !ld.synWant("(") {
        return 0, false
    }
    t, ok := ld.synTokAt(ld.ti)
    if !ok || t.k != 'I' {
        ld.synErr("expected a number, found " + ld.synTokimage())
        return 0, false
    }
    ld.ti++
    if !ld.synWant(")") {
        return 0, false
    }
    return t.n, true
}

func (ld *synLoader) synStrArg() (string, bool) {
    if !ld.synWant("(") {
        return "", false
    }
    t, ok := ld.synTokAt(ld.ti)
    if !ok || t.k != 'S' {
        ld.synErr("expected a string, found " + ld.synTokimage())
        return "", false
    }
    ld.ti++
    if !ld.synWant(")") {
        return "", false
    }
    return t.s, true
}

// synCset: cset := item { item }.
func (ld *synLoader) synCset() (Cset, bool) {
    var c Cset
    for !(ld.ti > len(ld.toks) || ld.synAt(")")) {
        if ld.synAt(",") {
            ld.ti++
            continue
        }
        x, ok := ld.synCsetItem()
        if !ok {
            return Cset{}, false
        }
        c = c.Union(x)
    }
    return c, true
}

// synCsetItem parses one item of a character set expression in a grammar:
// a set's name, a literal set, or a range; false (an error said) if it
// cannot.
func (ld *synLoader) synCsetItem() (Cset, bool) {
    t, ok := ld.synTokAt(ld.ti)
    if !ok {
        ld.synErr("missing set")
        return Cset{}, false
    }
    ld.ti++
    if t.k == 'S' {
        return cs(t.s), true
    }
    if t.k == 'P' && t.s == "~" {
        c, ok := ld.synCsetItem()
        return c.Not(), ok
    }
    if t.k == 'N' {
        if c, ok := ld.sets[t.s]; ok {
            return c, true
        }
        switch t.s {
        case "letters":
            return csLetters, true
        case "ucase":
            return csUcase, true
        case "lcase":
            return csLcase, true
        case "digits":
            return csDigits, true
        case "blank":
            return cs(" \t\xFF"), true
        case "all":
            return csAll, true
        }
        ld.synErr("unknown set " + t.s)
        return Cset{}, false
    }
    img := iconImage(t.s)
    if t.k == 'I' {
        img = itoa(t.n)
    }
    ld.synErr("unexpected " + img + " in a set")
    return Cset{}, false
}

// What a tree can start with

// synInfo is what a match of tree t can start with.
func (ld *synLoader) synInfo(t *sTree) pinfo {
    if t.v != "" {
        // (an argument known only when matching: anything)
        return pinfo{first: csAll, null: true}
    }
    switch t.op {
    case "S":
        if t.s == "" {
            return pinfo{null: true}
        }
        return pinfo{first: cs(t.s[:1])}
    case "SEQ":
        a, b := ld.synInfo(t.a), ld.synInfo(t.b)
        f := a.first
        if a.null {
            f = f.Union(b.first)
        }
        return pinfo{f, a.null && b.null, a.pos}
    case "ALT":
        a, b := ld.synInfo(t.a), ld.synInfo(t.b)
        p := 0
        if a.pos == b.pos {
            p = a.pos
        }
        return pinfo{a.first.Union(b.first), a.null || b.null, p}
    case "OPT", "ARBNO":
        return pinfo{first: ld.synInfo(t.a).first, null: true}
    case "LOOK":
        return pinfo{null: true}
    case "CAP", "SET":
        return ld.synInfo(t.a)
    case "REF":
        if p, ok := ld.pinfo[t.s]; ok {
            return p
        }
        return pinfo{}
    case "ANY", "SPAN":
        return pinfo{first: t.cs}
    case "NOTANY":
        return pinfo{first: t.cs.Not()}
    case "LEN":
        return pinfo{first: csAll, null: t.n == 0}
    case "POS":
        return pinfo{null: true, pos: t.n}
    case "RPOS":
        return pinfo{null: true}
    case "BAL":
        _, closes := balPairs(t.s)
        return pinfo{first: cs(closes).Not()}
    }
    return pinfo{first: csAll, null: true} // rem arb break breakx tab rtab
}

// synFixpoint works out ld.pinfo for every production.
func (ld *synLoader) synFixpoint() {
    ld.pinfo = map[string]pinfo{}
    for name := range ld.prods {
        ld.pinfo[name] = pinfo{}
    }
    for {
        changed := false
        for name, p := range ld.prods {
            a := ld.pinfo[name]
            b := ld.synInfo(p.t)
            if b.first.Size() != a.first.Size() || b.null != a.null || b.pos != a.pos {
                ld.pinfo[name] = b
                changed = true
            }
        }
        if !changed {
            return
        }
    }
}

// synRecursion works out which productions are used inside themselves.
func (ld *synLoader) synRecursion() {
    ld.recursive = map[string]bool{}
    for name, p := range ld.prods {
        if ld.synUses(p.t, name, map[string]bool{}) {
            ld.recursive[name] = true
        }
    }
}

// synUses: does tree t use production name?
func (ld *synLoader) synUses(t *sTree, name string, seen map[string]bool) bool {
    if t == nil {
        return false
    }
    if t.op == "REF" {
        if t.s == name {
            return true
        }
        p, ok := ld.prods[t.s]
        if seen[t.s] || !ok {
            return false
        }
        seen[t.s] = true
        return ld.synUses(p.t, name, seen)
    }
    return ld.synUses(t.a, name, seen) || ld.synUses(t.b, name, seen)
}

// synHasCaps: does tree t (or a production it uses) capture anything?
func (ld *synLoader) synHasCaps(t *sTree, seen map[string]bool) bool {
    if t == nil {
        return false
    }
    switch t.op {
    case "CAP":
        return true
    case "REF":
        p, ok := ld.prods[t.s]
        if seen[t.s] || !ok {
            return false
        }
        seen[t.s] = true
        return ld.synHasCaps(p.t, seen)
    }
    return ld.synHasCaps(t.a, seen) || ld.synHasCaps(t.b, seen)
}

// Matchers

// Variables (as SNOBOL's): "P $ x" gives x what P matched at once, for
// the rest of the match to use; "P . x" only once the whole rule has
// matched.  *x matches x's value; f(*x) takes x's value as f's argument
// when matching.  Backtracking undoes a $.  The variables a rule sets go
// with the state it moves to (-> STATE, -> push STATE), kept in the state
// stack from line to line until that state is left; else they last to the
// end of the line.

// synVarKnown: is name a variable the grammar gives a value (else an
// error)?
func (ld *synLoader) synVarKnown(name string) bool {
    if ld.varNames[name] {
        return true
    }
    ld.synErr("variable " + name + " is never given a value ($ or .)")
    return false
}

// synVar is variable name's value in a match of s with captures caps.
func synVar(mc *synMatch, name string, caps *capNode, s string) string {
    for x := caps; x != nil; x = x.next {
        if x.name == name && x.imm {
            return s[x.col-1 : x.col-1+x.n]
        }
    }
    return mc.vals[name]
}

// synDeferred is the matcher for a function whose argument is a
// variable's value (any(*x), len(*n) ...), made when matching for each
// value.
func (ld *synLoader) synDeferred(t *sTree) (mfun, bool) {
    if !ld.synVarKnown(t.v) {
        return nil, false
    }
    op, name := t.op, t.v
    key := new(byte) // (its matchers, in synMatch.deferred)
    return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
        v := synVar(mc, name, caps, s)
        if mc.deferred == nil {
            mc.deferred = map[*byte]map[string]mfun{}
        }
        cache := mc.deferred[key]
        if cache == nil {
            cache = map[string]mfun{}
            mc.deferred[key] = cache
        }
        m, ok := cache[v]
        if !ok {
            x := &sTree{op: op}
            ok = true
            switch op {
            case "LEN", "POS", "RPOS", "TAB", "RTAB":
                // (a count or a place: not below 0 -- len(-1) would
                // take the match back before where it is)
                x.n, ok = number(strings.TrimSpace(v))
                ok = ok && x.n >= 0
            default:
                x.cs = cs(v)
            }
            if ok {
                m, _ = ld.synCompile1(x)
            }
            if len(cache) < 64 {
                cache[v] = m
            }
        }
        return m != nil && m(mc, s, p, caps, k)
    }, true
}

// synCollectVars notes the variables tree t gives values.
func (ld *synLoader) synCollectVars(t *sTree) {
    if t == nil {
        return
    }
    if t.op == "SET" {
        ld.varNames[t.s] = true
    }
    ld.synCollectVars(t.a)
    ld.synCollectVars(t.b)
}

// synBindings is the values the captures caps give variables (the
// earliest first), or nil.
func synBindings(caps *capNode, text string) [][2]string {
    var b [][2]string
    for x := caps; x != nil; x = x.next {
        if x.name != "" {
            b = append(b, [2]string{x.name, text[x.col-1 : x.col-1+x.n]})
        }
    }
    for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
        b[i], b[j] = b[j], b[i]
    }
    return b
}

// The variables in a state stack: a state's are after its name, as
// NAME{x=value,y=value}, with %, /, {, }, = and , in a value (and
// control characters) as %XX.

// synAttach is state stack s with variables b given to its last state.
func synAttach(s string, b [][2]string) string {
    m := map[string]string{}
    for _, x := range b {
        m[x[0]] = x[1]
    }
    keys := make([]string, 0, len(m))
    for k := range m {
        keys = append(keys, k)
    }
    sort.Strings(keys)
    var w strings.Builder
    w.WriteString(s)
    w.WriteByte('{')
    for i, k := range keys {
        if i > 0 {
            w.WriteByte(',')
        }
        w.WriteString(k + "=")
        for _, c := range []byte(m[k]) {
            if c < 32 || c == 127 || strings.IndexByte("%/{}=,", c) >= 0 {
                w.WriteString("%" + strings.ToUpper(strconv.FormatUint(uint64(c)|0x100, 16)[1:]))
            } else {
                w.WriteByte(c)
            }
        }
    }
    w.WriteByte('}')
    return w.String()
}

// synStateVars is the variables of state stack s (a later state's over an
// earlier's), or nil.
func synStateVars(s string) map[string]string {
    if !strings.Contains(s, "{") {
        return nil
    }
    m := map[string]string{}
    for _, f := range strings.Split(s, "/") {
        i := strings.IndexByte(f, '{')
        if i < 0 || !strings.HasSuffix(f, "}") {
            continue
        }
        for _, kv := range strings.Split(f[i+1:len(f)-1], ",") {
            k, v, _ := strings.Cut(kv, "=")
            var b strings.Builder
            for j := 0; j < len(v); j++ {
                if v[j] == '%' && j+2 < len(v) {
                    if n, err := strconv.ParseUint(v[j+1:j+3], 16, 8); err == nil {
                        b.WriteByte(byte(n))
                        j += 2
                        continue
                    }
                }
                b.WriteByte(v[j])
            }
            m[k] = b.String()
        }
    }
    return m
}

// synMaxSteps is how many steps a line's matching may take (each part of
// a pattern tried is one).  Backtracking can make a pattern try very many
// ways to match a long line -- alternatives inside repeats, or arb in
// arb, in a grammar badly written or on a line like no other (minified
// code) -- and coloring must never hang the editor: past it, everything
// fails, and the rest of the line is left uncolored.
const synMaxSteps = 200000

// synCompile is the matcher for tree t, or fails with an error (a
// production that is not defined).  Each part, when tried, takes a step
// from mc.budget, and fails if there is none left.
func (ld *synLoader) synCompile(t *sTree) (mfun, bool) {
    m, ok := ld.synCompile1(t)
    if !ok {
        return nil, false
    }
    return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
        if mc.budget <= 0 {
            return false
        }
        mc.budget--
        return m(mc, s, p, caps, k)
    }, true
}

// synCompile1 is synCompile without the budget.
func (ld *synLoader) synCompile1(t *sTree) (mfun, bool) {
    if t.v != "" {
        return ld.synDeferred(t)
    }
    switch t.op {
    case "S":
        str := t.s
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            if strings.HasPrefix(s[p-1:], str) {
                return k(p+len(str), caps)
            }
            return false
        }, true
    case "SEQ":
        a, ok1 := ld.synCompile(t.a)
        b, ok2 := ld.synCompile(t.b)
        if !ok1 || !ok2 {
            return nil, false
        }
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            return a(mc, s, p, caps, func(q int, c *capNode) bool { return b(mc, s, q, c, k) })
        }, true
    case "ALT":
        a, ok1 := ld.synCompile(t.a)
        if !ok1 {
            return nil, false
        }
        b, ok2 := ld.synCompile(t.b)
        if !ok2 {
            return nil, false
        }
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            return a(mc, s, p, caps, k) || b(mc, s, p, caps, k)
        }, true
    case "OPT":
        a, ok := ld.synCompile(t.a)
        if !ok {
            return nil, false
        }
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            return a(mc, s, p, caps, k) || k(p, caps)
        }, true
    case "ARBNO":
        a, ok := ld.synCompile(t.a)
        if !ok {
            return nil, false
        }
        var arbno mfun
        arbno = func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            if k(p, caps) {
                return true
            }
            return a(mc, s, p, caps, func(q int, c *capNode) bool {
                return q > p && arbno(mc, s, q, c, k)
            })
        }
        return arbno, true
    case "CAP":
        a, ok := ld.synCompile(t.a)
        if !ok {
            return nil, false
        }
        cls := t.cls
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            return a(mc, s, p, caps, func(q int, c *capNode) bool {
                return k(q, &capNode{col: p, n: q - p, cls: cls, next: c})
            })
        }, true
    case "SET":
        a, ok := ld.synCompile(t.a)
        if !ok {
            return nil, false
        }
        name, imm := t.s, t.imm
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            return a(mc, s, p, caps, func(q int, c *capNode) bool {
                return k(q, &capNode{col: p, n: q - p, next: c, name: name, imm: imm})
            })
        }, true
    case "VAR":
        name := t.s
        if !ld.synVarKnown(name) {
            return nil, false
        }
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            v := synVar(mc, name, caps, s)
            if strings.HasPrefix(s[p-1:], v) {
                return k(p+len(v), caps)
            }
            return false
        }, true
    case "LOOK":
        a, ok := ld.synCompile(t.a)
        if !ok {
            return nil, false
        }
        neg := t.neg
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            found := false
            var got *capNode
            a(mc, s, p, caps, func(q int, c *capNode) bool {
                found = true
                got = c
                return true
            })
            if neg {
                if !found {
                    return k(p, caps)
                }
                return false
            }
            if found {
                return k(p, got)
            }
            return false
        }, true
    case "REF":
        return ld.synRef(t.s, t.n)
    case "REM":
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            return k(len(s)+1, caps)
        }, true
    case "ARB":
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            for q := p; q <= len(s)+1; q++ {
                if k(q, caps) {
                    return true
                }
            }
            return false
        }, true
    case "BAL":
        // (as SNOBOL's: not empty, and longer each time the match goes
        // back -- a character that is not a bracket, or a bracketed
        // group with its brackets nested rightly, at a time)
        opens, closes := balPairs(t.s)
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            for q := p; q <= len(s); {
                c := s[q-1]
                if strings.IndexByte(closes, c) >= 0 {
                    return false
                }
                if strings.IndexByte(opens, c) >= 0 {
                    e, ok := balGroup(s, q, opens, closes)
                    if !ok {
                        return false
                    }
                    q = e
                } else {
                    q++
                }
                if k(q, caps) {
                    return true
                }
            }
            return false
        }, true
    case "ANY", "NOTANY":
        c := t.cs
        if t.op == "NOTANY" {
            c = c.Not()
        }
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            if p <= len(s) && c.Has(s[p-1]) {
                return k(p+1, caps)
            }
            return false
        }, true
    case "SPAN":
        c := t.cs
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            q := p
            for q <= len(s) && c.Has(s[q-1]) {
                q++
            }
            if q == p {
                return false
            }
            return k(q, caps)
        }, true
    case "BREAK":
        c := t.cs
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            q := upto(c, s, p)
            if q == 0 {
                return false
            }
            return k(q, caps)
        }, true
    case "BREAKX":
        c := t.cs
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            for q := upto(c, s, p); q != 0; q = upto(c, s, q+1) {
                if k(q, caps) {
                    return true
                }
            }
            return false
        }, true
    case "LEN":
        n := t.n
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            if n >= 0 && p+n <= len(s)+1 {
                return k(p+n, caps)
            }
            return false
        }, true
    case "POS":
        n := t.n
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            return p == n && k(p, caps)
        }, true
    case "RPOS":
        n := t.n
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            return p == len(s)+1-n && k(p, caps)
        }, true
    case "TAB":
        n := t.n
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            return n >= p && n <= len(s)+1 && k(n, caps)
        }, true
    case "RTAB":
        n := t.n
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            q := len(s) + 1 - n
            return n >= 0 && q >= p && k(q, caps)
        }, true
    }
    return nil, false
}

// synRef is the matcher of production name (used on line l).  One that
// is used inside itself is made once and stops left recursion (it fails
// where it is already being matched at the same place); any other is
// made for each place it is used.
func (ld *synLoader) synRef(name string, l int) (mfun, bool) {
    p, ok := ld.prods[name]
    if !ok {
        save := ld.lineno
        ld.lineno = l
        ld.synErr("unknown name " + name)
        ld.lineno = save
        return nil, false
    }
    if !ld.recursive[name] {
        return ld.synCompile(p.t)
    }
    if m, ok := ld.pcache[name]; ok {
        return m, true
    }
    var body mfun
    key := new(byte) // (this production, in synMatch.active)
    m := func(mc *synMatch, s string, q int, caps *capNode, k func(int, *capNode) bool) bool {
        if body == nil {
            return false
        }
        if mc.active == nil {
            mc.active = map[*byte][]int{}
        }
        for _, a := range mc.active[key] {
            if a == q {
                return false // (left recursion)
            }
        }
        mc.active[key] = append(mc.active[key], q)
        r := body(mc, s, q, caps, func(e int, c *capNode) bool {
            mc.active[key] = mc.active[key][:len(mc.active[key])-1]
            x := k(e, c)
            mc.active[key] = append(mc.active[key], q)
            return x
        })
        mc.active[key] = mc.active[key][:len(mc.active[key])-1]
        return r
    }
    ld.pcache[name] = m
    b, ok := ld.synCompile(p.t)
    if !ok {
        return nil, false
    }
    body = b
    return m, true
}

// Display

// synFieldRuns is the color runs for the part of line l a field shows
// (columns col to col + len - 1), in area's colors.
func synFieldRuns(v *View, l, col, ln int, area string) []Run {
    r, ok := synRuns(v, l)
    if !ok {
        if !v.fd.synAuto {
            return nil
        }
        r = nil
    }
    if l < 1 || l > v.nl() {
        return nil
    }
    line := v.ln(l)
    if !lsp.semOff {
        // a line #if leaves out is all in the INACTIVE color
        if line.inact && col <= len(line.text) && colorsOf(v)["INACTIVE"] != nil {
            return []Run{{1, imin(ln, len(line.text)-col+1), overAttr(v, colorsOf(v)["INACTIVE"], area)}}
        }
        for _, x := range line.sem {
            if syncolors[x.attr] != nil || synDefcolors[x.attr] != nil {
                r = append(r, SynRun{x.off, x.n, x.attr})
            }
        }
    }
    var out []Run
    for _, x := range r {
        a := imax(x.col, col)
        b := imin(x.col+x.n, col+ln)
        if a < b {
            out = append(out, Run{a - col + 1, b - a, synAttr(v, x.cls, area)})
        }
    }
    return out
}

// synAttr is the SGR attributes for syntax class cls in area: its SET
// SYNCOLOR color, else the one its grammar file gives it, else area's
// own.
func synAttr(v *View, cls, area string) string {
    if c := syncolors[cls]; c != nil {
        return overAttr(v, c, area)
    }
    if c := synDefcolors[cls]; c != nil {
        return overAttr(v, c, area)
    }
    return areaAttr(v, area, false)
}

// overAttr is the SGR attributes for color c over area: c, on area's
// background if c has none of its own.
func overAttr(v *View, c *Color, area string) string {
    if c == nil {
        c = color("DEFAULT", "NONE", false)
    }
    c = c.copy()
    if c.bg == "" && colorsOf(v)[area] != nil {
        c.bg = colorsOf(v)[area].bg
    }
    return colorAttr(c, false)
}

// balPairs is the openers and their closers (closes[i] closes opens[i])
// of a bal() argument: "([{}])" is ( ), [ ], { }.
func balPairs(pairs string) (string, string) {
    n := len(pairs) / 2
    opens := pairs[:n]
    b := []byte(pairs[n:])
    for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
        b[i], b[j] = b[j], b[i]
    }
    return opens, string(b)
}

// balCheck is what is wrong with a bal() argument, or "".
func balCheck(pairs string) string {
    if len(pairs) < 2 || len(pairs)%2 != 0 {
        return "the brackets in pairs: openers, then their closers (\"([{}])\")"
    }
    seen := map[byte]bool{}
    for i := 0; i < len(pairs); i++ {
        if seen[pairs[i]] {
            return "each bracket once: " + pairs
        }
        seen[pairs[i]] = true
    }
    return ""
}

// balGroup is the place after the group opened at position q of s (a
// closer of the same kind, with what is between nested rightly).
func balGroup(s string, q int, opens, closes string) (int, bool) {
    var stack []byte
    for i := q; i <= len(s); i++ {
        c := s[i-1]
        if k := strings.IndexByte(opens, c); k >= 0 {
            stack = append(stack, closes[k])
        } else if strings.IndexByte(closes, c) >= 0 {
            if len(stack) == 0 || stack[len(stack)-1] != c {
                return 0, false
            }
            stack = stack[:len(stack)-1]
            if len(stack) == 0 {
                return i + 1, true
            }
        }
    }
    return 0, false
}
