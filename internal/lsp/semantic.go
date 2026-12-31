// Semantic tokens: coloring by what the server knows of the code.

package lsp

import (
    "iedit/internal/editor"
    "iedit/internal/utils"
)

// Semantic tokens

// lspSemAsk asks server s for file fd's semantic tokens.
func lspSemAsk(s *Server, fd *editor.FData) {
    if editor.LspSemOff || s.State != "ready" || !fd.LspOpen {
        return
    }
    p := JObj(s.Caps["semanticTokensProvider"])
    if p == nil || p["full"] == nil || isFalse(p["full"]) {
        return
    }
    if fd.SemReq != nil {
        fd.SemWant = true
        return
    }
    fd.SemWant = false
    id, ok := lspSendRequest(s, "textDocument/semanticTokens/full", Tbl("textDocument", Tbl("uri", fd.LspURI)))
    if !ok {
        return
    }
    fd.SemReq = &editor.SemReq{Id: id, Ver: fd.LspVer}
    s.Semreqs[id] = fd
}

// SemResult: server s's answer x with file fd's semantic tokens.
func SemResult(s *Server, fd *editor.FData, x utils.JObj) {
    ver := -1
    if fd.SemReq != nil {
        ver = fd.SemReq.Ver
    }
    fd.SemReq = nil
    data := jArr(JGet(x, "result", "data"))
    leg := JObj(JGet(s.Caps, "semanticTokensProvider", "legend"))
    if !fd.LspDirty && ver == fd.LspVer && x["error"] == nil && data != nil && leg != nil && len(fd.Views) > 0 {
        types := jArr(leg["tokenTypes"])
        mods := jArr(leg["tokenModifiers"])
        v := fd.Views[0]
        for _, r := range v.Fd.Lines {
            r.Sem = nil
        }
        l, ch := 1, 0
        num := func(i int) int { n, _ := utils.JInt(data[i]); return n }
        for i := 0; i+4 < len(data); i += 5 {
            if num(i) > 0 {
                l += num(i)
                ch = num(i + 1)
            } else {
                ch += num(i + 1)
            }
            if l < 1 || l > v.Nl() {
                break
            }
            r := v.Ln(l)
            t := ""
            if k := num(i + 3); k >= 0 && k < len(types) {
                t, _ = utils.JStr(types[k])
            }
            cls, ok := SemClass(t, num(i+4), mods)
            if !ok {
                continue
            }
            c1 := lspSemCol(v, l, ch, s.Enc)
            c2 := lspSemCol(v, l, ch+num(i+2), s.Enc)
            if c2 > c1 {
                r.Sem = append(r.Sem, editor.Run{Off: c1, N: c2 - c1, Attr: cls})
            }
        }
        fd.LspNew = true
    }
    if fd.SemWant {
        lspSemAsk(s, fd)
    }
}

// lspSemCol is the column of character offset ch on line l.
func lspSemCol(v *editor.View, l, ch int, enc string) int {
    if !utils.HasAny(utils.CsHigh, v.Lt(l)) {
        return ch + 1
    }
    c, _ := Col(v, l, ch, enc)
    return c
}

// SemClass is the class for a semantic token of type t with modifier
// bits, or fails for those the grammar colors.
func SemClass(t string, bits int, mods utils.JArr) (string, bool) {
    switch t {
    case "":
        return "", false
    case "parameter":
        return "PARAM", true
    case "function", "method":
        for k, m := range mods {
            if s, _ := utils.JStr(m); (s == "declaration" || s == "definition") && bits&(1<<uint(k)) != 0 {
                return "FUNCTION", true
            }
        }
        return "CALL", true
    case "type", "class", "struct", "enum", "interface", "typeParameter":
        return "TYPE", true
    case "keyword", "modifier", "comment", "string", "number", "regexp", "operator":
        return "", false
    }
    return utils.Upper(t), true
}

// lspSemClear forgets file fd's semantic tokens, inactive lines and
// occurrences.
func lspSemClear(fd *editor.FData) {
    for _, r := range fd.Lines {
        r.Sem = nil
        r.Inact = false
    }
    fd.SemReq = nil
    fd.SemWant = false
    fd.Occs = nil
    fd.OccAt = nil
}

// Inactive: server s says which parts of file fd #if leaves out.
func Inactive(s *Server, fd *editor.FData, regions utils.JArr) {
    if fd.LspDirty || len(fd.Views) == 0 {
        return
    }
    v := fd.Views[0]
    for _, r := range fd.Lines {
        r.Inact = false
    }
    for _, r := range regions {
        if JGet(r, "start", "line") == nil || JGet(r, "end", "line") == nil {
            continue
        }
        l1 := jGetInt(r, "start", "line") + 1
        l2 := jGetInt(r, "end", "line") + 1
        if jGetInt(r, "end", "character") == 0 && l2 > l1 {
            l2--
        }
        for k := l1; k <= l2; k++ {
            if k >= 1 && k <= v.Nl() {
                v.Ln(k).Inact = true
            }
        }
    }
    fd.LspNew = true
}
