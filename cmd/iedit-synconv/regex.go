// Regular expressions, as Sublime Text's and TextMate's grammars write
// them (Oniguruma's syntax), parsed into a tree and written as an IEDIT
// grammar pattern -- or refused, with the reason, where IEDIT's patterns
// cannot say the same.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "fmt"
    "strconv"
    "strings"
    "unicode"
)

// A node of a parsed regular expression.
type rnode struct {
    op       string // lit class any seq alt group rep bol eol wordb nwordb start end look backref
    lit      []byte
    set      *cset
    kids     []*rnode
    min, max int  // rep (max -1: no limit)
    lazy     bool // rep
    group    int  // group: its number (0: not capturing)
    ahead    bool // look: ahead (else behind)
    neg      bool // look
    ref      int  // backref
    fold     bool // lit, class: case does not matter
}

// cset is a set of bytes.
type cset [256]bool

func (c *cset) add(lo, hi byte) {
    for i := int(lo); i <= int(hi); i++ {
        c[i] = true
    }
}

func (c *cset) union(d *cset) {
    for i := range c {
        c[i] = c[i] || d[i]
    }
}

func (c *cset) not() *cset {
    var d cset
    for i := range c {
        d[i] = !c[i]
    }
    return &d
}

func (c *cset) count() int {
    n := 0
    for _, b := range c {
        if b {
            n++
        }
    }
    return n
}

func (c *cset) meets(d *cset) bool {
    for i := range c {
        if c[i] && d[i] {
            return true
        }
    }
    return false
}

func setOf(s string) *cset {
    var c cset
    for i := 0; i < len(s); i++ {
        c[s[i]] = true
    }
    return &c
}

var (
    digitSet = func() *cset { var c cset; c.add('0', '9'); return &c }()
    wordSet  = func() *cset {
        var c cset
        c.add('a', 'z')
        c.add('A', 'Z')
        c.add('0', '9')
        c['_'] = true
        return &c
    }()
    spaceSet = setOf(" \t\r\n\f\v")
    hexSet   = func() *cset { var c cset; c.add('0', '9'); c.add('a', 'f'); c.add('A', 'F'); return &c }()
    allSet   = func() *cset { var c cset; c.add(0, 255); return &c }()
    // (letters as Unicode classes take them: ASCII ones, and every byte of
    // a character outside ASCII)
    letterSet = func() *cset { var c cset; c.add('a', 'z'); c.add('A', 'Z'); c.add(128, 255); return &c }()
)

// errUnsupported is what a regular expression uses that IEDIT cannot say.
type errUnsupported struct{ what string }

func (e errUnsupported) Error() string { return e.what }

func unsupported(f string, a ...any) error { return errUnsupported{fmt.Sprintf(f, a...)} }

// The parser.
type rparser struct {
    s      string
    i      int
    groups int
    fold   bool // (?i) in effect
    ext    bool // (?x) in effect
}

// parseRegex parses regular expression s.
func parseRegex(s string) (*rnode, int, error) {
    p := &rparser{s: s}
    n, err := p.alt()
    if err != nil {
        return nil, 0, err
    }
    if p.i < len(p.s) {
        return nil, 0, unsupported("unexpected %q", p.s[p.i:])
    }
    return n, p.groups, nil
}

func (p *rparser) more() bool { return p.i < len(p.s) }
func (p *rparser) peek() byte { return p.s[p.i] }

// skip passes over what (?x) makes white space and comments.
func (p *rparser) skip() {
    for p.ext && p.more() {
        c := p.peek()
        if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
            p.i++
        } else if c == '#' {
            for p.more() && p.peek() != '\n' {
                p.i++
            }
        } else {
            return
        }
    }
}

func (p *rparser) alt() (*rnode, error) {
    var kids []*rnode
    for {
        s, err := p.seq()
        if err != nil {
            return nil, err
        }
        kids = append(kids, s)
        if p.more() && p.peek() == '|' {
            p.i++
            continue
        }
        break
    }
    if len(kids) == 1 {
        return kids[0], nil
    }
    return &rnode{op: "alt", kids: kids}, nil
}

func (p *rparser) seq() (*rnode, error) {
    var kids []*rnode
    for {
        p.skip()
        if !p.more() || p.peek() == '|' || p.peek() == ')' {
            break
        }
        a, err := p.atom()
        if err != nil {
            return nil, err
        }
        if a == nil {
            continue
        }
        a, err = p.quant(a)
        if err != nil {
            return nil, err
        }
        kids = append(kids, a)
    }
    return &rnode{op: "seq", kids: kids}, nil
}

// quant is atom a with what repeats it, if anything does.
func (p *rparser) quant(a *rnode) (*rnode, error) {
    for {
        p.skip()
        if !p.more() {
            return a, nil
        }
        min, max := -1, -1
        switch p.peek() {
        case '*':
            min, max = 0, -1
            p.i++
        case '+':
            min, max = 1, -1
            p.i++
        case '?':
            min, max = 0, 1
            p.i++
        case '{':
            j := strings.IndexByte(p.s[p.i:], '}')
            if j < 0 {
                return a, nil
            }
            body := p.s[p.i+1 : p.i+j]
            // (only digits: {-1} and {+2} are not repeats, nor {} and
            // {,}: they are themselves)
            if strings.Trim(body, "0123456789, ") != "" || !strings.ContainsAny(body, "0123456789") {
                return a, nil
            }
            lo, hi, ok := strings.Cut(body, ",")
            n1, err1 := strconv.Atoi(strings.TrimSpace(lo))
            if lo == "" {
                n1, err1 = 0, nil
            }
            if err1 != nil {
                return a, nil // (a { that is not a repeat is itself)
            }
            min, max = n1, n1
            if ok {
                max = -1
                if strings.TrimSpace(hi) != "" {
                    n2, err := strconv.Atoi(strings.TrimSpace(hi))
                    if err != nil {
                        return a, nil
                    }
                    max = n2
                }
            }
            if max != -1 && max < min {
                return a, nil
            }
            if min > 1000 || max > 1000 {
                return nil, unsupported("a repeat of more than 1000")
            }
            p.i += j + 1
        default:
            return a, nil
        }
        r := &rnode{op: "rep", kids: []*rnode{a}, min: min, max: max}
        if p.more() && p.peek() == '?' {
            r.lazy = true
            p.i++
        } else if p.more() && p.peek() == '+' {
            p.i++ // (possessive: as greedy)
        }
        a = r
    }
}

func (p *rparser) atom() (*rnode, error) {
    c := p.peek()
    switch c {
    case '(':
        return p.group()
    case '[':
        set, err := p.class()
        if err != nil {
            return nil, err
        }
        return &rnode{op: "class", set: set, fold: p.fold}, nil
    case '.':
        p.i++
        return &rnode{op: "any"}, nil
    case '^':
        p.i++
        return &rnode{op: "bol"}, nil
    case '$':
        p.i++
        return &rnode{op: "eol"}, nil
    case '\\':
        return p.escape()
    }
    p.i++
    return &rnode{op: "lit", lit: []byte{c}, fold: p.fold}, nil
}

// group: ( ... ), and the (? forms.
func (p *rparser) group() (*rnode, error) {
    p.i++ // (
    saveFold, saveExt := p.fold, p.ext
    n := &rnode{op: "group"}
    if strings.HasPrefix(p.s[p.i:], "?") {
        p.i++
        switch {
        case strings.HasPrefix(p.s[p.i:], ":"):
            p.i++
        case strings.HasPrefix(p.s[p.i:], "="), strings.HasPrefix(p.s[p.i:], "!"):
            n = &rnode{op: "look", ahead: true, neg: p.peek() == '!'}
            p.i++
        case strings.HasPrefix(p.s[p.i:], "<="), strings.HasPrefix(p.s[p.i:], "<!"):
            n = &rnode{op: "look", ahead: false, neg: p.s[p.i+1] == '!'}
            p.i += 2
        case strings.HasPrefix(p.s[p.i:], ">"):
            p.i++ // (atomic: as a group)
        case strings.HasPrefix(p.s[p.i:], "#"):
            j := strings.IndexByte(p.s[p.i:], ')')
            if j < 0 {
                return nil, unsupported("unclosed comment")
            }
            p.i += j + 1
            return nil, nil
        case strings.HasPrefix(p.s[p.i:], "<"), strings.HasPrefix(p.s[p.i:], "P<"), strings.HasPrefix(p.s[p.i:], "'"):
            // a named group: numbered as any other
            end := ">"
            if p.peek() == '\'' {
                end = "'"
            }
            // (looked for after the name's opening <, P< or ': for (?'n'
            // the opening ' is not its end)
            j := strings.Index(p.s[p.i+1:], end)
            if j < 0 {
                return nil, unsupported("unclosed group name")
            }
            p.i += 1 + j + 1
            p.groups++
            n.group = p.groups
        case strings.HasPrefix(p.s[p.i:], "("):
            return nil, unsupported("conditional (?(...)")
        default:
            // flags: (?imx-imx) or (?imx-imx: ... )
            j := p.i
            on := true
            fold, ext := p.fold, p.ext
            for j < len(p.s) && p.s[j] != ')' && p.s[j] != ':' {
                switch p.s[j] {
                case '-':
                    on = false
                case 'i':
                    fold = on
                case 'x':
                    ext = on
                case 'm', 's':
                    // (dot matches a new line: lines have none)
                default:
                    return nil, unsupported("flag %q", p.s[j])
                }
                j++
            }
            if j >= len(p.s) {
                return nil, unsupported("unclosed (?")
            }
            p.i = j + 1
            if p.s[j] == ')' {
                // (?i) alone: for the rest of the enclosing group
                p.fold, p.ext = fold, ext
                return nil, nil
            }
            p.fold, p.ext = fold, ext
        }
    } else {
        p.groups++
        n.group = p.groups
    }
    body, err := p.alt()
    if err != nil {
        return nil, err
    }
    p.fold, p.ext = saveFold, saveExt
    if !p.more() || p.peek() != ')' {
        return nil, unsupported("unclosed group")
    }
    p.i++
    n.kids = []*rnode{body}
    return n, nil
}

// escape: \ and what follows, outside a class.
func (p *rparser) escape() (*rnode, error) {
    p.i++
    if !p.more() {
        return nil, unsupported("\\ at the end")
    }
    c := p.peek()
    p.i++
    switch c {
    case 'b':
        return &rnode{op: "wordb"}, nil
    case 'B':
        return &rnode{op: "nwordb"}, nil
    case 'A':
        return &rnode{op: "start"}, nil
    case 'z', 'Z':
        return &rnode{op: "end"}, nil
    case 'G':
        return &rnode{op: "seq"}, nil // (where the last match ended: as nothing)
    case 'K', 'R', 'X', 'g':
        return nil, unsupported("\\%c", c)
    case 'k':
        return nil, unsupported("\\k<name>")
    }
    if c >= '1' && c <= '9' {
        n := int(c - '0')
        for p.more() && p.peek() >= '0' && p.peek() <= '9' && n*10+int(p.peek()-'0') <= p.groups {
            n = n*10 + int(p.peek()-'0')
            p.i++
        }
        return &rnode{op: "backref", ref: n}, nil
    }
    p.i--
    set, b, err := p.escChar()
    if err != nil {
        return nil, err
    }
    if set != nil {
        return &rnode{op: "class", set: set, fold: p.fold}, nil
    }
    // (\n: the editor's lines have none -- it is the end of the line)
    if len(b) == 1 && b[0] == '\n' {
        return &rnode{op: "eol"}, nil
    }
    return &rnode{op: "lit", lit: b, fold: p.fold}, nil
}

// escChar: the escape after a \ (at p.i), as a set (\d \w ...) or bytes.
func (p *rparser) escChar() (*cset, []byte, error) {
    if !p.more() {
        return nil, nil, fmt.Errorf("a \\ at the end")
    }
    c := p.peek()
    p.i++
    switch c {
    case 'd':
        return digitSet, nil, nil
    case 'D':
        return digitSet.not(), nil, nil
    case 'w':
        return wordSet, nil, nil
    case 'W':
        return wordSet.not(), nil, nil
    case 's':
        return spaceSet, nil, nil
    case 'S':
        return spaceSet.not(), nil, nil
    case 'h':
        return hexSet, nil, nil
    case 'H':
        return hexSet.not(), nil, nil
    case 'p', 'P':
        // \p{L} and the like: letters, roughly
        name := ""
        if p.more() && p.peek() == '{' {
            j := strings.IndexByte(p.s[p.i:], '}')
            if j < 0 {
                return nil, nil, unsupported("unclosed \\p{")
            }
            name = p.s[p.i+1 : p.i+j]
            p.i += j + 1
        }
        set, ok := uniClass(strings.TrimPrefix(name, "^"))
        if !ok {
            return nil, nil, unsupported("\\p{%s}", name)
        }
        if c == 'P' != strings.HasPrefix(name, "^") {
            set = set.not()
        }
        return set, nil, nil
    case 't':
        return nil, []byte{'\t'}, nil
    case 'n':
        return nil, []byte{'\n'}, nil
    case 'r':
        return nil, []byte{'\r'}, nil
    case 'f':
        return nil, []byte{'\f'}, nil
    case 'v':
        return nil, []byte{'\v'}, nil
    case 'a':
        return nil, []byte{7}, nil
    case 'e':
        return nil, []byte{27}, nil
    case '0':
        n := 0
        for k := 0; k < 2 && p.more() && p.peek() >= '0' && p.peek() <= '7'; k++ {
            n = n*8 + int(p.peek()-'0')
            p.i++
        }
        return nil, []byte{byte(n)}, nil
    case 'x':
        if p.more() && p.peek() == '{' {
            j := strings.IndexByte(p.s[p.i:], '}')
            if j < 0 {
                return nil, nil, unsupported("unclosed \\x{")
            }
            n, err := strconv.ParseUint(p.s[p.i+1:p.i+j], 16, 32)
            // (not past the last character there is: a rune is signed)
            if err != nil || n > unicode.MaxRune {
                return nil, nil, unsupported("\\x{%s}", p.s[p.i+1:p.i+j])
            }
            p.i += j + 1
            return nil, []byte(string(rune(n))), nil
        }
        j := p.i
        for j < len(p.s) && j < p.i+2 && hexSet[p.s[j]] {
            j++
        }
        if j == p.i {
            return nil, nil, unsupported("\\x with no digits") // (not a NUL)
        }
        n, _ := strconv.ParseUint(p.s[p.i:j], 16, 8)
        p.i = j
        if n > 127 {
            return nil, []byte(string(rune(n))), nil
        }
        return nil, []byte{byte(n)}, nil
    case 'u':
        if p.i+4 > len(p.s) {
            return nil, nil, unsupported("short \\u")
        }
        n, err := strconv.ParseUint(p.s[p.i:p.i+4], 16, 16)
        if err != nil {
            return nil, nil, unsupported("\\u%s", p.s[p.i:p.i+4])
        }
        p.i += 4
        return nil, []byte(string(rune(n))), nil
    }
    if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
        return nil, nil, unsupported("\\%c", c)
    }
    return nil, []byte{c}, nil // (\. \\ \( ...: the character itself)
}

// class: [...].
func (p *rparser) class() (*cset, error) {
    p.i++ // [
    var set cset
    neg := false
    if p.more() && p.peek() == '^' {
        neg = true
        p.i++
    }
    first := true
    for {
        if !p.more() {
            return nil, unsupported("unclosed [")
        }
        c := p.peek()
        if c == ']' && !first {
            p.i++
            break
        }
        first = false
        if strings.HasPrefix(p.s[p.i:], "&&") {
            // what is before && and what is after, both: [a-z&&[^aeiou]]
            p.i += 2
            rest, err := p.classBody()
            if err != nil {
                return nil, err
            }
            for i := range set {
                set[i] = set[i] && rest[i]
            }
            break
        }
        if strings.HasPrefix(p.s[p.i:], "[:") {
            // (the :] after the [: -- not its own colon, as in [:])
            j := strings.Index(p.s[p.i+2:], ":]")
            if j < 0 {
                return nil, unsupported("unclosed [:")
            }
            name := p.s[p.i+2 : p.i+2+j]
            p.i += 2 + j + 2
            s, ok := posixClass(strings.TrimPrefix(name, "^"))
            if !ok {
                return nil, unsupported("[:%s:]", name)
            }
            if strings.HasPrefix(name, "^") {
                s = s.not()
            }
            set.union(s)
            continue
        }
        if c == '[' {
            // a class within: their union
            s, err := p.class()
            if err != nil {
                return nil, err
            }
            set.union(s)
            continue
        }
        // one character (or an escape), and a range from it
        var lo byte
        if c == '\\' {
            p.i++
            if !p.more() {
                return nil, unsupported("\\ at the end")
            }
            if p.peek() == 'b' {
                p.i++
                lo = 8
            } else {
                s, b, err := p.escChar()
                if err != nil {
                    return nil, err
                }
                if s != nil {
                    set.union(s)
                    continue
                }
                if len(b) > 1 {
                    // (a character outside ASCII: its bytes -- or, as the
                    // start of a range, every byte of such characters)
                    if p.i+1 < len(p.s) && p.peek() == '-' && p.s[p.i+1] != ']' {
                        lo = 0x80
                    } else {
                        for _, x := range b {
                            set[x] = true
                        }
                        continue
                    }
                } else {
                    lo = b[0]
                }
            }
        } else {
            lo = c
            p.i++
            if lo >= 0x80 {
                // a character outside ASCII, as its bytes
                for p.more() && p.peek() >= 0x80 && p.peek() < 0xC0 {
                    set[p.peek()] = true
                    p.i++
                }
                // (the start of a range: every byte of such characters)
                if p.i+1 < len(p.s) && p.peek() == '-' && p.s[p.i+1] != ']' {
                    lo = 0x80
                }
            }
        }
        if p.i+1 < len(p.s) && p.peek() == '-' && p.s[p.i+1] != ']' {
            p.i++
            hc := p.peek()
            var hi byte
            if hc == '\\' {
                p.i++
                s, b, err := p.escChar()
                if err != nil || s != nil || len(b) == 0 {
                    return nil, unsupported("a range to an escape")
                }
                hi = b[0]
                if len(b) > 1 {
                    hi = 255 // (to a character outside ASCII: every byte above)
                }
            } else {
                hi = hc
                p.i++
                if hi >= 0x80 {
                    // a character outside ASCII: every byte above
                    for p.more() && p.peek() >= 0x80 && p.peek() < 0xC0 {
                        p.i++
                    }
                    hi = 255
                }
            }
            if hi < lo {
                return nil, unsupported("range %c-%c", lo, hi)
            }
            set.add(lo, hi)
            continue
        }
        set[lo] = true
    }
    if p.fold {
        for b := 'a'; b <= 'z'; b++ {
            if set[b] || set[b-32] {
                set[b], set[b-32] = true, true
            }
        }
    }
    if neg {
        return set.not(), nil
    }
    return &set, nil
}

// classBody is the rest of a class after &&, to its ] (taken): parsed
// as a class of its own.
func (p *rparser) classBody() (*cset, error) {
    q := &rparser{s: "[" + p.s[p.i:], fold: p.fold}
    set, err := q.class()
    if err != nil {
        return nil, err
    }
    p.i += q.i - 1
    return set, nil
}

// uniClass is a Unicode property's set, as near as bytes come: what is
// outside ASCII is taken to be letters (as the editor's text holds it).
func uniClass(name string) (*cset, bool) {
    var c cset
    switch {
    case name == "Word" || name == "Alnum" || name == "w":
        c.union(letterSet)
        c.union(digitSet)
        c['_'] = name != "Alnum"
    case name == "N" || name == "Nd" || name == "Digit":
        c.union(digitSet)
    case name == "Nl" || name == "No":
        c.add(128, 255)
    case strings.HasPrefix(name, "L") || strings.HasPrefix(name, "M") || name == "Alpha" || name == "Letter" ||
        name == "Alphabetic" || strings.HasPrefix(name, "ID_") || strings.HasPrefix(name, "XID_"):
        c.union(letterSet)
        if strings.HasSuffix(name, "Continue") {
            c.union(digitSet)
            c['_'] = true
        }
    case strings.HasPrefix(name, "P"):
        for _, b := range []byte("!\"#%&'()*,-./:;?@[\\]_{}") {
            c[b] = true
        }
    case strings.HasPrefix(name, "S"):
        for _, b := range []byte("$+<=>^`|~") {
            c[b] = true
        }
    case strings.HasPrefix(name, "Z") || name == "Space" || name == "White_Space":
        c.union(spaceSet)
    case strings.HasPrefix(name, "C"):
        c.add(0, 31)
        c[127] = true
    case name == "Any":
        c.add(0, 255)
    default:
        return nil, false
    }
    return &c, true
}

func posixClass(name string) (*cset, bool) {
    var c cset
    switch name {
    case "alpha":
        c.add('a', 'z')
        c.add('A', 'Z')
    case "digit":
        c.add('0', '9')
    case "alnum":
        c.add('a', 'z')
        c.add('A', 'Z')
        c.add('0', '9')
    case "upper":
        c.add('A', 'Z')
    case "lower":
        c.add('a', 'z')
    case "space":
        return spaceSet, true
    case "blank":
        return setOf(" \t"), true
    case "xdigit":
        return hexSet, true
    case "punct":
        for b := byte(33); b < 127; b++ {
            if !wordSet[b] {
                c[b] = true
            }
        }
        c['_'] = true
    case "word":
        return wordSet, true
    case "ascii":
        c.add(0, 127)
    case "cntrl":
        c.add(0, 31)
        c[127] = true
    case "print", "graph":
        c.add(33, 126)
        if name == "print" {
            c[' '] = true
        }
    default:
        return nil, false
    }
    return &c, true
}
