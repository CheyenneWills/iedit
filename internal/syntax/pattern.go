// A grammar's patterns parsed into trees, and what each tree can start
// with (to try only the rules that may match at a place).

package syntax

import "iedit/internal/utils"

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
        return ld.synPunctItem(t.s)
    case 'I':
        ld.synErr("unexpected number " + utils.Itoa(t.n))
        return nil, false
    }
    return ld.synNamedItem(t.s)
}

// synPunctItem is the pattern punctuation p starts: ( ... ), [ ... ]
// (optional), *name (a variable's value), &( ... ) and ~( ... ) (looking
// ahead).
func (ld *synLoader) synPunctItem(p string) (*sTree, bool) {
    switch p {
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
        x, ok := ld.synTokAt(ld.ti)
        if !ok || x.k != 'N' {
            ld.synErr("expected a variable after *, found " + ld.synTokimage())
            return nil, false
        }
        ld.ti++
        return &sTree{op: "VAR", s: x.s}, true
    case "&", "~":
        a, ok := ld.synParenExpr()
        if !ok {
            return nil, false
        }
        return &sTree{op: "LOOK", a: a, neg: p == "~"}, true
    }
    ld.synErr("unexpected " + iconImage(p))
    return nil, false
}

// synParenExpr is a pattern in parentheses: arbno( ... ), &( ... ).
func (ld *synLoader) synParenExpr() (*sTree, bool) {
    if !ld.synWant("(") {
        return nil, false
    }
    a, ok := ld.synExpr()
    if !ok || !ld.synWant(")") {
        return nil, false
    }
    return a, true
}

// synNamedItem is the pattern name n stands for: one of SNOBOL's (rem,
// arb, any(cs), len(n) ...), quoted(q) or doubled(q), else a production
// of the grammar's.
func (ld *synLoader) synNamedItem(n string) (*sTree, bool) {
    switch n {
    case "rem":
        return &sTree{op: "REM"}, true
    case "arb":
        return &sTree{op: "ARB"}, true
    case "any", "notany", "span", "break", "breakx":
        return ld.synCsetPrim(utils.Upper(n))
    case "len", "pos", "rpos", "tab", "rtab":
        return ld.synIntPrim(utils.Upper(n))
    case "bal":
        return ld.synBalItem()
    case "arbno":
        a, ok := ld.synParenExpr()
        if !ok {
            return nil, false
        }
        return &sTree{op: "ARBNO", a: a}, true
    case "quoted", "doubled":
        q, ok := ld.synStrArg()
        if !ok {
            return nil, false
        }
        if n == "quoted" {
            return quotedT(q), true
        }
        return doubledT(q), true
    }
    return &sTree{op: "REF", s: n, n: ld.lineno}, true
}

// synCsetPrim is primitive op (ANY, SPAN ...) and its character set, or
// a variable to be read for it when the line is matched.
func (ld *synLoader) synCsetPrim(op string) (*sTree, bool) {
    if v, ok := ld.synDeferArg(); ok {
        return &sTree{op: op, v: v}, true
    }
    c, ok := ld.synCsetArg()
    if !ok {
        return nil, false
    }
    return &sTree{op: op, cs: c}, true
}

// synIntPrim is primitive op (LEN, POS ...) and its number, or a
// variable to be read for it when the line is matched.
func (ld *synLoader) synIntPrim(op string) (*sTree, bool) {
    if v, ok := ld.synDeferArg(); ok {
        return &sTree{op: op, v: v}, true
    }
    k, ok := ld.synIntArg()
    if !ok {
        return nil, false
    }
    return &sTree{op: op, n: k}, true
}

// synBalItem is bal, bal() or bal("([{}])"): openers, then their closers
// in mirror order; ( and ) without one.
func (ld *synLoader) synBalItem() (*sTree, bool) {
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
}

// quotedT is quoted(q): a string in quotes q, a backslash escaping the
// next character, to the closing quote or the end of the line.
func quotedT(q string) *sTree {
    body := &sTree{op: "ARBNO", a: altT(&sTree{op: "SPAN", cs: utils.Cs(q + "\\").Not()},
        seqT(strT("\\"), &sTree{op: "LEN", n: 1}))}
    return seqT(strT(q), seqT(body, altT(strT(q), &sTree{op: "RPOS", n: 0})))
}

// doubledT is doubled(q): a string in quotes q, a quote in it written
// twice, to the closing quote or the end of the line.  (The closing
// quote is one not doubled: ARBNO is shortest first, and would otherwise
// end 'it”s' at the first ' of ”.)
func doubledT(q string) *sTree {
    body := &sTree{op: "ARBNO", a: altT(&sTree{op: "SPAN", cs: utils.Cs(q).Not()}, strT(q+q))}
    end := seqT(strT(q), &sTree{op: "LOOK", neg: true, a: strT(q)})
    return seqT(strT(q), seqT(body, altT(end, &sTree{op: "RPOS", n: 0})))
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

func (ld *synLoader) synCsetArg() (utils.Cset, bool) {
    if !ld.synWant("(") {
        return utils.Cset{}, false
    }
    c, ok := ld.synCset()
    if !ok || !ld.synWant(")") {
        return utils.Cset{}, false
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
func (ld *synLoader) synCset() (utils.Cset, bool) {
    var c utils.Cset
    for !(ld.ti > len(ld.toks) || ld.synAt(")")) {
        if ld.synAt(",") {
            ld.ti++
            continue
        }
        x, ok := ld.synCsetItem()
        if !ok {
            return utils.Cset{}, false
        }
        c = c.Union(x)
    }
    return c, true
}

// synCsetItem parses one item of a character set expression in a grammar:
// a set's name, a literal set, or a range; false (an error said) if it
// cannot.
func (ld *synLoader) synCsetItem() (utils.Cset, bool) {
    t, ok := ld.synTokAt(ld.ti)
    if !ok {
        ld.synErr("missing set")
        return utils.Cset{}, false
    }
    ld.ti++
    if t.k == 'S' {
        return utils.Cs(t.s), true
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
            return utils.CsLetters, true
        case "ucase":
            return utils.CsUcase, true
        case "lcase":
            return utils.CsLcase, true
        case "digits":
            return utils.CsDigits, true
        case "blank":
            return utils.Cs(" \t\xFF"), true
        case "all":
            return utils.CsAll, true
        }
        ld.synErr("unknown set " + t.s)
        return utils.Cset{}, false
    }
    img := iconImage(t.s)
    if t.k == 'I' {
        img = utils.Itoa(t.n)
    }
    ld.synErr("unexpected " + img + " in a set")
    return utils.Cset{}, false
}

// What a tree can start with

// synInfo is what a match of tree t can start with.
func (ld *synLoader) synInfo(t *sTree) pinfo {
    if t.v != "" {
        // (an argument known only when matching: anything)
        return pinfo{first: utils.CsAll, null: true}
    }
    switch t.op {
    case "S":
        if t.s == "" {
            return pinfo{null: true}
        }
        return pinfo{first: utils.Cs(t.s[:1])}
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
        return pinfo{first: utils.CsAll, null: t.n == 0}
    case "POS":
        return pinfo{null: true, pos: t.n}
    case "RPOS":
        return pinfo{null: true}
    case "BAL":
        _, closes := balPairs(t.s)
        return pinfo{first: utils.Cs(closes).Not()}
    }
    return pinfo{first: utils.CsAll, null: true} // rem arb break breakx tab rtab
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
