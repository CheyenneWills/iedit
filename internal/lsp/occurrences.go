// Occurrences: the other places of the name under the cursor.

package lsp

import (
    "net/url"
    "strings"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/syntax"
    "iedit/internal/utils"
)

// Occurrences

// OccAsk: typing has paused at line l, column c of view v's file: ask
// the server where else the name there is.
func OccAsk(v *editor.View, l, c int) {
    fd := v.Fd
    if Lsp.occOff || !fd.LspOpen || fd.LspDirty || Of(fd) == nil {
        return
    }
    s := Of(fd)
    if s.State != "ready" || s.Caps["documentHighlightProvider"] == nil || isFalse(s.Caps["documentHighlightProvider"]) {
        return
    }
    for _, f := range editor.Scr.Fields {
        if f.Mdt {
            return
        }
    }
    if fd.OccAt != nil && fd.OccAt[0] == l && fd.OccAt[1] == c {
        return
    }
    fd.OccAt = []int{l, c}
    id, ok := lspSendRequest(s, "textDocument/documentHighlight", Tbl(
        "textDocument", Tbl("uri", fd.LspURI), "position", lspPos(v, l, c, s.Enc)))
    if !ok {
        return
    }
    s.Occreqs[id] = OccReq{fd, fd.LspVer}
}

// OccResult: server s's answer: where the name is in file fd.
func OccResult(s *Server, fd *editor.FData, ver int, x utils.JObj) {
    if fd.LspDirty || ver != fd.LspVer || x["error"] != nil {
        return
    }
    v := fd.Views[0]
    fd.Occs = [][4]int{}
    for _, h := range jArr(x["result"]) {
        if JGet(h, "range", "start", "line") == nil || JGet(h, "range", "end", "line") == nil {
            continue
        }
        l := jGetInt(h, "range", "start", "line") + 1
        el := jGetInt(h, "range", "end", "line") + 1
        c, ok := Col(v, l, jGetInt(h, "range", "start", "character"), s.Enc)
        if !ok {
            continue
        }
        var ec int
        if el == l {
            ec, _ = Col(v, l, jGetInt(h, "range", "end", "character"), s.Enc)
        } else {
            ec = len(v.Lt(l)) + 1
        }
        k, ok := utils.JInt(JGet(h, "kind"))
        if !ok {
            k = 1
        }
        fd.Occs = append(fd.Occs, [4]int{l, c, ec, k})
    }
    fd.LspNew = true
}

// OccRuns is color runs for the occurrences on the part of line l a
// field shows.
func OccRuns(v *editor.View, l, col, ln int) []editor.Run {
    if Lsp.occOff {
        return nil
    }
    var out []editor.Run
    for _, o := range v.Fd.Occs {
        if o[0] != l {
            continue
        }
        a := utils.Imax(o[1], col)
        b := utils.Imin(o[2], col+ln)
        if a >= b {
            continue
        }
        area := "OCCURRENCE"
        if o[3] == 3 {
            area = "OCCWRITE"
        }
        oc := editor.ColorsOf(v)[area]
        if oc == nil {
            oc = editor.NewColor("DEFAULT", "NONE", false)
        }
        if oc.Name != "DEFAULT" {
            out = append(out, editor.Run{Off: a - col + 1, N: b - a, Attr: editor.AreaAttr(v, area, false)})
            continue
        }
        c := editor.ColorsOf(v)[editor.LineArea(v, l)]
        if c == nil {
            c = editor.NewColor("DEFAULT", "NONE", false)
        }
        c = c.Copy()
        c.Bg = oc.Bg
        if oc.Ext != "NONE" {
            c.Ext = oc.Ext
        }
        out = append(out, editor.Run{Off: a - col + 1, N: b - a, Attr: editor.ColorAttr(c, false)})
        for _, r := range syntax.FieldRuns(v, l, a, b-a, area) {
            out = append(out, editor.Run{Off: r.Off + a - col, N: r.N, Attr: r.Attr})
        }
    }
    return out
}

// SetOccurrences: SET OCCURRENCES ON|OFF -- whether a language server's
// other occurrences of the symbol at the cursor are shown.
func SetOccurrences(v *editor.View, s string) (string, bool) {
    return commands.SetOnoffDo(v, s, func(on bool) {
        Lsp.occOff = !on
        if !on {
            for _, x := range editor.Ring {
                x.Fd.Occs = nil
                x.Fd.OccAt = nil
            }
        }
    })
}

func QOccurrences(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("OCCURRENCES", editor.OnOff(!Lsp.occOff))
}

// SetSemantic: SET SEMANTIC ON|OFF -- whether a language server's semantic
// colors are shown over the grammar's.
func SetSemantic(v *editor.View, s string) (string, bool) {
    return commands.SetOnoffDo(v, s, func(on bool) {
        editor.LspSemOff = !on
        if on {
            for _, x := range Lsp.Servers {
                for _, fd := range x.Docs {
                    lspSemAsk(x, fd)
                }
            }
        }
    })
}

func QSemantic(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("SEMANTIC", editor.OnOff(!editor.LspSemOff))
}

// Saved: the file of view v has been saved.
func Saved(v *editor.View) {
    if !v.Fd.LspOpen {
        return
    }
    lspSync(v)
    if Of(v.Fd) != nil {
        lspSendNote(Of(v.Fd), "textDocument/didSave", Tbl("textDocument", Tbl("uri", v.Fd.LspURI)))
    }
}

// lspText is the text of view v's file as the server is to have it.
func lspText(v *editor.View) string {
    var b strings.Builder
    for l := 1; l <= v.Nl(); l++ {
        b.WriteString(editor.ToUTF8(v, v.Lt(l)) + "\n")
    }
    return b.String()
}

// URI is the file: URI of absolute path p.
func URI(p string) string {
    return (&url.URL{Scheme: "file", Path: p}).String()
}

// UriPath is the path of a file: URI.
func UriPath(u string) (string, bool) {
    x, err := url.Parse(u)
    if err != nil || x.Scheme != "file" || (x.Host != "" && x.Host != "localhost") {
        return "", false
    }
    return x.Path, true
}
