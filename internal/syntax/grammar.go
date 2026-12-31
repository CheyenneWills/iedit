// Reading grammar files: finding them, their sections and rules.

package syntax

import (
    "os"
    "path/filepath"
    "sort"
    "strings"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/utils"
)

// Grammar files

// Init loads the syntaxes.
func Init() {
    Errors = nil
    Syntaxes = nil
    synAllChecks = nil
    synPlain = nil
    type ext struct{ path, name string }
    var exts []ext
    editor.SynDefcolors = map[string]*editor.Color{}
    dirs := Dirs()
    for i := len(dirs) - 1; i >= 0; i-- {
        d := dirs[i]
        if !config.IsDir(d) {
            continue
        }
        var names []string
        for _, n := range utils.DirFiles(d) {
            if strings.HasSuffix(n, ".syn") {
                names = append(names, n)
            }
        }
        sort.Strings(names)
        for _, n := range names {
            p := d + "/" + n
            if x, ok := synExtends(p); ok {
                exts = append(exts, ext{p, x})
            } else if s, ok := Load(p, nil); ok {
                for k, o := range Syntaxes {
                    if o != nil && o.Name == s.Name {
                        Syntaxes[k] = nil
                        break
                    }
                }
                Syntaxes = append([]*Syntax{s}, Syntaxes...)
            }
        }
    }
    var l []*Syntax
    for _, s := range Syntaxes {
        if s != nil {
            l = append(l, s)
        }
    }
    Syntaxes = l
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
    for _, l := range utils.SplitLines(string(data)) {
        sc := utils.Scan(l)
        sc.Many(utils.Cs(" \t"))
        if sc.AtEnd() || sc.Match("#") {
            continue
        }
        if sc.Match("extend") {
            if _, ok := sc.Many(utils.Cs(" \t")); ok {
                x := utils.Upper(sc.UptoOrEnd(utils.Cs(" \t#")))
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
        for _, x := range Syntaxes {
            if x.Name == name {
                base = x
            }
        }
        if base == nil {
            Errors = append(Errors, path+": extend "+name+": no such syntax")
            return
        }
    }
    s, ok := Load(path, base)
    if !ok {
        return
    }
    if base == nil {
        synAllChecks = append(synAllChecks, s.checks...)
        return
    }
    base.checks = append(base.checks, s.checks...)
    if s.Spell != nil {
        base.Spell = s.Spell
    }
    for st, rs := range s.rules {
        base.rules[st] = append(base.rules[st], rs...)
        base.Starts[st] = base.Starts[st].Union(s.Starts[st])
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

// Dirs is the syntax path.
func Dirs() []string { return config.ConfigSubdirs("IEDIT_SYNTAX", "syntax") }

// synErr notes a grammar error.
func (ld *synLoader) synErr(s string) {
    Errors = append(Errors, ld.file+":"+utils.Itoa(ld.lineno)+": "+s)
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
    sets      map[string]utils.Cset
    prods     map[string]*synProdT
    pcache    map[string]mfun
    pinfo     map[string]pinfo
    recursive map[string]bool
    varNames  map[string]bool

    // the tokens of the line being read, and the next one's index (1 the
    // first)
    toks []synTok
    ti   int

    colors map[string]*editor.Color
    refs   []synStateRef
    rules  []synRuleDef
    checks []synChkDef
    st     string
    hasSt  bool
    chk    bool
}

// synIdc is the characters of a grammar's names.
var synIdc = utils.CsLetters.Union(utils.CsDigits).Union(utils.Cs("_"))

// Load reads grammar file name (extending base, if not nil): its
// lines read, then its rules and checks compiled; false, the errors in
// synErrors, if it has any.
func Load(name string, base *Syntax) (*Syntax, bool) {
    data, err := os.ReadFile(name)
    if err != nil {
        return nil, false
    }
    // (its colors kept to one side until it has loaded: a grammar with
    // errors leaves none)
    ld := &synLoader{s: newSyntax(), base: base, kw: &KwSet{Words: map[string]string{}},
        colors: map[string]*editor.Color{}, file: name, sets: map[string]utils.Cset{},
        prods: map[string]*synProdT{}, pcache: map[string]mfun{}}
    kwWords, kwFold := map[string]string{}, false // (the base's, to put back)
    if base != nil {
        for k, x := range base.sets {
            ld.sets[k] = x
        }
        for k, x := range base.prods {
            ld.prods[k] = x
        }
        ld.kw = base.Kw
        kwFold = base.Kw.fold
        for k, c := range base.Kw.Words {
            kwWords[k] = c
        }
    }
    ld.s.Kw = ld.kw
    nerr := len(Errors)
    for _, line := range utils.SplitLines(string(data)) {
        ld.lineno++
        ld.line(line)
    }
    ld.compile()
    ld.checkStates()
    if len(Errors) > nerr {
        // (the base's keywords as they were: they are shared, and a
        // grammar with errors adds none)
        if base != nil {
            base.Kw.Words, base.Kw.fold = kwWords, kwFold
        }
        return nil, false
    }
    for k, c := range ld.colors {
        editor.SynDefcolors[k] = c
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
    sc := utils.Scan(line)
    sc.Many(utils.Cs(" \t"))
    if sc.AtEnd() || sc.Match("#") {
        return
    }
    word, _ := sc.Many(utils.CsLetters)
    // (a directive is a word on its own: fold_expr = ... and state =>
    // KEYWORD are rules, not directives)
    if !sc.AtEnd() && synIdc.Has(sc.Peek()) {
        word = ""
    }
    sc.Many(utils.Cs(" \t"))
    if p := sc.Pos; sc.Match("=>") || sc.Match("->") {
        word = ""
        sc.Pos = p
    }
    rest := sc.TabEnd()
    w := editor.WordList(rest)
    switch word {
    case "syntax":
        if len(w) > 0 {
            ld.s.Name = utils.Upper(w[0])
        } else {
            ld.synErr("syntax needs a name")
        }
    case "extend":
        if len(w) > 0 {
            ld.s.extends = utils.Upper(w[0])
        } else {
            ld.synErr("extend needs a syntax name, or *")
        }
    case "check":
        ld.st, ld.hasSt = "", false
        ld.chk = true
    case "extensions":
        for _, x := range w {
            ld.s.Exts = append(ld.s.Exts, utils.Lower(x))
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
        ld.s.Spell = nil
        for _, x := range w {
            ld.s.Spell = append(ld.s.Spell, utils.Upper(x))
        }
    case "color", "colour":
        if len(w) == 0 {
            return
        }
        x := utils.Upper(w[0])
        c := editor.NewColor("DEFAULT", "NONE", false)
        w = editor.ParseColor(w[1:], c, false)
        if len(w) > 0 {
            ld.synErr("not a color: " + w[0])
            return
        }
        ld.colors[x] = c
    case "keywords":
        if len(w) == 0 {
            return
        }
        cls := utils.Upper(w[0])
        for _, x := range w[1:] {
            ld.kw.Words[x] = cls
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
    sc := utils.Scan(line)
    sc.Many(utils.Cs(" \t"))
    x, ok := sc.Many(synIdc)
    if !ok {
        return false
    }
    sc.Many(utils.Cs(" \t"))
    if !sc.Match("::=") {
        return false
    }
    toks, ok := ld.synTokens(line[utils.Find("::=", line, 1)+2:])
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
    sc := utils.Scan(rest)
    x, _ := sc.Many(synIdc)
    sc.Many(utils.Cs(" \t"))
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
    sc := utils.Scan(rest)
    x, ok := sc.Many(synIdc)
    if !ok {
        ld.synErr("state needs a name")
        return
    }
    ld.st = utils.Upper(x)
    sc.Many(utils.Cs(" \t"))
    if sc.Match(":") {
        sc.Many(utils.Cs(" \t"))
        x, ok := sc.Many(synIdc)
        if !ok {
            ld.synErr("expected a state after :")
            return
        }
        ld.s.parents[ld.st] = utils.Upper(x)
        ld.refs = append(ld.refs, synStateRef{utils.Upper(x), ld.lineno})
        sc.Many(utils.Cs(" \t"))
    }
    bad := false
    for {
        x, ok := sc.Many(utils.CsLetters)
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
        sc.Many(utils.Cs(" \t"))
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
            nots[utils.Upper(t.s)] = true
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
    if t.k == 'N' && utils.Lower(t.s) == "pop" {
        nxt = "-"
        // (pop n: n states)
        if u, ok := ld.synTokAt(ld.ti); ok && u.k == 'I' {
            ld.ti++
            nxt = strings.Repeat("-", max(1, min(u.n, SYN_DEPTH)))
        }
    } else if u, ok := ld.synTokAt(ld.ti); ok && u.k == 'N' && t.k == 'N' &&
        (utils.Lower(t.s) == "branch" || utils.Lower(t.s) == "fail") {
        // branch P A B: branch point P, trying state A,
        // then B ... (in the line) on a fail P
        w := utils.Lower(t.s)
        ld.ti++
        if w == "fail" {
            nxt = "!" + utils.Upper(synTokStr(u))
        } else {
            var alts []string
            for {
                t, ok = ld.synTokAt(ld.ti)
                if !ok || t.k != 'N' {
                    break
                }
                ld.ti++
                alts = append(alts, utils.Upper(synTokStr(t)))
                states = append(states, utils.Upper(synTokStr(t)))
            }
            if len(alts) == 0 {
                ld.synErr("expected the states a branch tries")
                return "", nil, false
            }
            nxt = "?" + utils.Upper(synTokStr(u)) + "=" + strings.Join(alts, "+")
        }
    } else {
        if t.k == 'N' && (utils.Lower(t.s) == "push" || utils.Lower(t.s) == "set") {
            w := utils.Lower(t.s)
            t, ok = ld.synTokAt(ld.ti)
            if !ok {
                ld.synErr("expected a state after " + w)
                return "", nil, false
            }
            ld.ti++
            nxt = map[string]string{"push": "+", "set": "="}[w]
            // (push A B: several, the last on top)
            for {
                nxt += utils.Upper(synTokStr(t))
                states = append(states, utils.Upper(synTokStr(t)))
                u, ok := ld.synTokAt(ld.ti)
                if !ok || u.k != 'N' {
                    break
                }
                t = u
                ld.ti++
                nxt += "+"
            }
        } else {
            nxt += utils.Upper(synTokStr(t))
            states = append(states, utils.Upper(synTokStr(t)))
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
            src: filepath.Base(ld.file) + ":" + utils.Itoa(r.line), text: r.text}
        if !p.null {
            f := p.first
            rule.first = &f
        }
        ld.s.rules[r.st] = append(ld.s.rules[r.st], rule)
        if p.pos != 1 {
            if p.null {
                ld.s.Starts[r.st] = utils.CsAll
            } else {
                ld.s.Starts[r.st] = ld.s.Starts[r.st].Union(p.first)
            }
        } else if _, ok := ld.s.Starts[r.st]; !ok {
            ld.s.Starts[r.st] = utils.Cset{}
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
    if ld.s.Name == "" && ld.s.extends == "" {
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
        return utils.Itoa(t.n)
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
        return &ClsSpec{name: utils.Upper(t.s), kw: kw, kind: 3}, true
    }
    return &ClsSpec{name: utils.Upper(c), kind: 1}, true
}

// synTokens is the tokens of s; fails (with an error) on a bad character.
func (ld *synLoader) synTokens(s string) ([]synTok, bool) {
    var l []synTok
    sc := utils.Scan(s)
    idc := utils.CsLetters.Union(utils.CsDigits).Union(utils.Cs("_"))
    for {
        sc.Many(utils.Cs(" \t"))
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
                        n, ok2 := editor.Number("16r" + h)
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
        } else if d, ok := sc.Many(utils.CsDigits); ok {
            n, _ := editor.Number(d)
            l = append(l, synTok{k: 'I', n: n})
        } else if x, ok := sc.Many(idc); ok {
            l = append(l, synTok{k: 'N', s: x})
        } else if sc.Match("=>") {
            l = append(l, synTok{k: 'P', s: "=>"})
        } else if sc.Match("->") {
            l = append(l, synTok{k: 'P', s: "->"})
        } else if sc.Match("::=") {
            l = append(l, synTok{k: 'P', s: "::="})
        } else if p, ok := sc.Any(utils.Cs("()[]|~&,:/.$*")); ok {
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
        return utils.Itoa(t.n)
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
