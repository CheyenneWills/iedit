// Positions in the server's units, the keyboard wait, and what is shown
// on the screen: diagnostics, their marks and their colors.

package lsp

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// Positions

// lspUnits is how many units character c of view v's file takes in enc.
func lspUnits(v *editor.View, c byte, enc string) int {
    if c < 128 {
        return 1
    }
    var u string
    switch v.Codec.Kind {
    case "UTF8":
        if x, ok := v.Codec.Dec[c]; ok {
            u = x
        } else {
            u = string([]byte{c})
        }
    case "LATIN1":
        u = utils.Utf8Encode(int(c))
    default:
        u = string([]byte{c})
    }
    if enc == "utf-8" {
        return len(u)
    }
    if cp, _ := editor.Utf8Codepoint(u); cp > 0xFFFF {
        return 2
    }
    return 1
}

// Char is the character offset (LSP) of column col of line l.
func Char(v *editor.View, l, col int, enc string) int {
    text := ""
    if l >= 1 && l <= v.Nl() {
        text = v.Lt(l)
    }
    n := 0
    for i := 0; i < utils.Imin(col-1, len(text)); i++ {
        c := text[i]
        if c == 0xFF && v.Fd.Tabsin != 0 {
            continue
        }
        n += lspUnits(v, c, enc)
    }
    if len(text) < col-1 {
        n += col - 1 - len(text)
    }
    return n
}

// Col is the column of character offset ch (LSP) on line l.
func Col(v *editor.View, l, ch int, enc string) (int, bool) {
    if l < 1 || l > v.Nl() {
        return 0, false
    }
    text := v.Lt(l)
    n := 0
    for col := 1; col <= len(text); col++ {
        c := text[col-1]
        if c == 0xFF && v.Fd.Tabsin != 0 {
            continue
        }
        if n >= ch {
            return col, true
        }
        n += lspUnits(v, c, enc)
    }
    return len(text) + 1 + utils.Imax(0, ch-n), true
}

// lspPos is the LSP position of line l, column c.
func lspPos(v *editor.View, l, c int, enc string) utils.JObj {
    return Tbl("line", l-1, "character", Char(v, l, c, enc))
}

// The keyboard wait

// lspPoll: has a server sent something, with nothing typed on the
// screen, so it can be shown now?
func lspPoll() bool {
    if len(Lsp.Servers) == 0 {
        return false
    }
    for _, f := range editor.Scr.Fields {
        if f.Mdt {
            return false
        }
    }
    for _, s := range Lsp.Servers {
        if s.State != "dead" && lspReady(s) {
            return true
        }
    }
    return false
}

// The screen

// lspLineDiag is the worst diagnostic on line l of view v's file.
func lspLineDiag(v *editor.View, l int) *editor.LDiag {
    var best *editor.LDiag
    for _, d := range v.Fd.Diags {
        if d.Line <= l && l <= d.Eline && (best == nil || d.Sev < best.Sev) {
            best = d
        }
    }
    return best
}

// Mark is the mark beside line l for its worst diagnostic -- E, W, I
// or H (error, warning, information, hint) -- and its color area; false
// if it has none.
func Mark(v *editor.View, l int) (string, string, bool) {
    d := lspLineDiag(v, l)
    if d == nil {
        return "", "", false
    }
    return "EWIH"[d.Sev-1 : d.Sev], lspArea(d.Sev), true
}

// QDiagnostics: QUERY DIAGnostics [line|*] -- a language server's
// diagnostics on the current line, line n, or (*) every line: for each,
// "line col S text", S being E, W, I or H as the mark beside the line.
// EXTRACT /DIAGNOSTICS/ gives diagnostics.0 (how many), then each.
func QDiagnostics(v *editor.View, a string) (*editor.QRes, bool) {
    a = utils.TrimBoth(a)
    lo, hi := v.Cur, v.Cur
    switch {
    case a == "*":
        lo, hi = 1, v.Nl()
    case a != "":
        n, ok := editor.Number(a)
        if !ok || n < 1 || n > v.Nl() {
            editor.Emsg(v, "Invalid operand: "+a)
            return nil, false
        }
        lo, hi = n, n
    }
    var l []string
    for _, d := range v.Fd.Diags {
        if d.Eline < lo || d.Line > hi || d.Sev < 1 || d.Sev > 4 {
            continue
        }
        text := strings.Join(strings.Fields(d.Text), " ")
        l = append(l, utils.Itoa(d.Line)+" "+utils.Itoa(d.Col)+" "+"EWIH"[d.Sev-1:d.Sev]+" "+text)
    }
    return editor.QrLines("DIAGNOSTICS", l)
}

func lspArea(sev int) string {
    switch sev {
    case 1:
        return "DIAGERROR"
    case 2:
        return "DIAGWARNING"
    }
    return "DIAGINFO"
}

// Runs is color runs for the diagnostics on the part of line l a
// field shows.
func Runs(v *editor.View, l, col, ln int) []editor.Run {
    var out []editor.Run
    for _, d := range v.Fd.Diags {
        if !(d.Line <= l && l <= d.Eline) {
            continue
        }
        a, b := 1, col+ln
        if l == d.Line {
            a = d.Col
        }
        if l == d.Eline {
            b = d.Ecol
        }
        if a == b {
            b++
        }
        a = utils.Imax(a, col)
        b = utils.Imin(b, col+ln)
        if a < b {
            out = append(out, editor.Run{Off: a - col + 1, N: b - a, Attr: editor.AreaAttr(v, lspArea(d.Sev), false)})
        }
    }
    return out
}

// LineMsgs: with no other messages, the diagnostics of the current
// line go in the message area.
func LineMsgs(v *editor.View) {
    if len(v.Msgs) > 0 || v.Fd.Diags == nil {
        return
    }
    for _, d := range v.Fd.Diags {
        if d.Line <= v.Cur && v.Cur <= d.Eline {
            lspMsg(v, "EWIH"[d.Sev-1:d.Sev]+" "+d.Text)
            editor.LspDiagMsgs = v
        }
    }
}

// lspMsg is a message from a server (UTF-8) in view v.
func lspMsg(v *editor.View, s string) {
    editor.MsgUTF8(v, s)
}
