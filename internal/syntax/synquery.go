// QUERY SYNRULE [line col]: what colors a place in the file, and why --
// for writing and mending grammars (and EXTRACT /SYNRULE/ for macros).
//
// At the cursor (where it was when the command was entered, if in the
// file's text; else the current line at the column pointer), or at line
// and col given.  The line is colored again, from the state it starts
// in, noting which rule matched where; the answer is lines that each
// begin with what they give:
//
//	class KEYWORD (a keyword)          its class, and where that is from
//	token 8 10 mov                     the token's columns and text
//	rule syntax/nasm.syn:62 stmt => none
//	state INIT/STMT (the line starts in INIT)
//	lsp PARAM                          (the language server's color)
//
// Author: Cheyenne Wills (AI assisted by Claude)

package syntax

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// RuleAt is QUERY SYNRULE's answer for line l, column c.
func RuleAt(v *editor.View, l, c int) []string {
    syn := Of(v.Fd)
    if syn == nil {
        return []string{"none (no syntax: SET SYNTAX)"}
    }
    if l < 1 || l > v.Nl() {
        return []string{"none (not a line of the file)"}
    }
    Runs(v, l) // (the lines before it brought up to date)
    start := v.Ln(l).Start
    if start == "" {
        start = "INIT"
        if l > 1 {
            start = v.Ln(l - 1).State
        }
    }
    text := v.Lt(l)
    // the line again, noting the rule that matched each token
    type match struct {
        p0, end int
        r       *SynRule
        caps    *capNode
        state   string
    }
    var ms []match
    _, endState, notes := synLineTrace(syn, text, start, func(p0, end int, r *SynRule, caps *capNode, state string) {
        ms = append(ms, match{p0, end, r, caps, state})
    })
    starts := " (the line starts in " + start + ")"
    var out []string
    for _, m := range ms {
        if m.p0 > c || c >= m.end {
            continue
        }
        tok := text[m.p0-1 : m.end-1]
        cls, how := "", ""
        // a capture over the column colors it, else the rule
        for x := m.caps; x != nil; x = x.next {
            if x.cls != nil && x.col <= c && c < x.col+x.n {
                if k := synClsOf(x.cls, utils.Subn(text, x.col, x.n)); k != "" {
                    cls, how = k, "a capture in the rule"
                    break
                }
            }
        }
        if cls == "" && m.r.cls != nil {
            cls = synClsOf(m.r.cls, tok)
            switch m.r.cls.kind {
            case 1:
                how = "the rule's"
            default:
                w := tok
                if m.r.cls.kw.fold {
                    w = utils.Lower(w)
                }
                if _, ok := m.r.cls.kw.words[w]; ok {
                    how = "a keyword"
                } else {
                    how = "not a keyword"
                }
            }
        }
        if cls == "" {
            cls = "none"
        }
        out = append(out, "class "+cls+" ("+how+")",
            "token "+utils.Itoa(m.p0)+" "+utils.Itoa(m.end-1)+" "+editor.ToUTF8(v, tok),
            "rule "+m.r.src+" "+strings.Join(strings.Fields(m.r.text), " "),
            "state "+m.state+starts)
        break
    }
    if len(out) == 0 {
        why := "no rule matches there"
        for _, n := range notes {
            if strings.Contains(n, "too many steps") {
                why = "coloring stopped on this line: the grammar took too many steps"
            }
        }
        out = append(out, "class none ("+why+")", "state "+endState+starts)
    }
    // the language server's color, over the grammar's
    for _, r := range v.Ln(l).Sem {
        if r.Off <= c && c < r.Off+r.N {
            out = append(out, "lsp "+r.Attr)
        }
    }
    return out
}
