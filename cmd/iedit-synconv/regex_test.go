package main

import (
    "strings"
    "testing"
)

func TestRulePattern(t *testing.T) {
    for _, c := range []struct{ re, pre, pat string }{
        {`#`, ``, `"#"`},
        {`\b(break|case|do)\b`, ``, `("break" | "case" | "do") ~(any(letters digits "_"))`},
        {`'[^']*'`, ``, `"'" [span(~"'")] "'"`},
        {`"(?:[^"\\]|\\.)*"`, ``, `"\"" arbno(any(~"\"\\") | "\\" len(1)) "\""`},
        {`\d+(\.\d+)?`, ``, `span(digits) ["." span(digits)]`},
        {`\w+`, ``, `span(letters digits "_")`},
        {`(?i:select)`, ``, `any("Ss") any("Ee") any("Ll") any("Ee") any("Cc") any("Tt")`},
        {`^\*.*$`, ``, `pos(1) "*" rem rpos(0)`},
        {`//.*`, ``, `"//" rem`},
        {`(?<=\.)[a-z]+`, `"."`, `span(lcase)`},
        {`[a-z]+(?=\()`, ``, `span(lcase) &("(")`},
        {`<<(\w+)`, ``, `"<<" span(letters digits "_") $ g1`},
        {`x{2,3}`, ``, `any("x") any("x") [any("x")]`},
        {`[ \t]+`, ``, `span(blank)`},
        {`\s*=`, ``, `[span(blank)] "="`},
        // a lookahead after .*: something follows (rem would take it)
        {`.*(?=#)`, ``, `arb &("#")`},
        // a greedy repeat at the end: as many as there are
        {`\d+(?:_\d+)*`, ``, `span(digits) arbno("_" span(digits)) ~("_" span(digits))`},
        // {} and {,} are themselves; (?'name' ...) is a named group
        {`x{}`, ``, `"x{}"`},
        {`(?'name'ab)`, ``, `"ab"`},
    } {
        vars := map[int]bool{}
        if c.re == `<<(\w+)` {
            vars[1] = true
        }
        pre, pat, _, err := rulePattern(c.re, nil, vars)
        if err != nil {
            t.Errorf("%s: %v", c.re, err)
            continue
        }
        if pre != c.pre || pat != c.pat {
            t.Errorf("%s:\n got %s | %s\nwant %s | %s", c.re, pre, pat, c.pre, c.pat)
        }
    }
    // (and escapes past the last Unicode character: refused, not wrapped)
    for _, re := range []string{`(?(1)a|b)`, `a\Kb`, `x(?<=y)`, `\x{110000}`, `\x{FFFFFFFF}`} {
        if _, _, _, err := rulePattern(re, nil, nil); err == nil {
            t.Errorf("%s: no error", re)
        }
    }
}

func TestRegexClasses(t *testing.T) {
    for _, c := range []struct{ re, pat string }{
        {`[a-z&&[^aeiou]]`, `any("bcdfghjklmnpqrstvwxyz")`},
        {`[[:ascii:]&&[^a-z]]`, `any(blank ucase digits "\x00`},
        {`\p{Nl}`, `any(`},
        {`[\x{0}-\x{10FFFF}]`, `any(all)`},
        {`[^\s&();<>|]`, `any(~"\t\x0a\x0b\x0c\x0d &();<>|\xff")`},
        {`<{7}`, `"<<<<<<<"`},
        {`[à-ÿ]`, `any(`},
        // a range of characters outside ASCII: no "-" in it
        {`[\x{80}-\x{ffff}]`, `any("\x80`},
    } {
        _, pat, _, err := rulePattern(c.re, nil, nil)
        if err != nil || !strings.HasPrefix(pat, c.pat) {
            t.Errorf("%s: %s %v (want %s...)", c.re, pat, err, c.pat)
        }
    }
}
