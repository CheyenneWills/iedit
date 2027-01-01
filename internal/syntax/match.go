// The matchers a pattern tree is made into.

package syntax

import (
    "sort"
    "strconv"
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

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
                x.n, ok = editor.Number(strings.TrimSpace(v))
                ok = ok && x.n >= 0
            default:
                x.cs = utils.Cs(v)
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

// Attach is state stack s with variables b given to its last state.
func Attach(s string, b [][2]string) string {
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

// StateVars is the variables of state stack s (a later state's over an
// earlier's), or nil.
func StateVars(s string) map[string]string {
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
            q := utils.Upto(c, s, p)
            if q == 0 {
                return false
            }
            return k(q, caps)
        }, true
    case "BREAKX":
        c := t.cs
        return func(mc *synMatch, s string, p int, caps *capNode, k func(int, *capNode) bool) bool {
            for q := utils.Upto(c, s, p); q != 0; q = utils.Upto(c, s, q+1) {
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
