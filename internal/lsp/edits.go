// LSP COMPLETE, FIX, RENAME and FORMAT: edits the server proposes.

package lsp

import (
    "sort"
    "strings"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/fuzzy"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

// COMPLETE, FIX, RENAME and FORMAT

// lspComplete: LSP COMPLETE.
func lspComplete(v *editor.View) (string, bool) {
    if !Has(Of(v.Fd).Caps["completionProvider"]) {
        return editor.Emsg(v, "The language server does not complete words")
    }
    p, ok := lspHere(v)
    if !ok {
        return editor.Emsg(v, "The cursor is not on a line")
    }
    p["context"] = Tbl("triggerKind", 1)
    r, ok := lspRequest(Of(v.Fd), "textDocument/completion", p, 0)
    if !ok {
        return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
    }
    items, isArr := r.(utils.JArr)
    if !isArr {
        items = jArr(JGet(r, "items"))
    }
    if len(items) == 0 {
        editor.Msg(v, "No completions")
        return editor.Succeed()
    }
    l, c := LspAt(v)
    text := v.Lt(l)
    ws := c
    wc := utils.CsWord
    for ws > 1 && wc.Has(utils.Ch(text, ws-1)) {
        ws--
    }
    prefix := editor.ToUTF8(v, utils.Sub(text, ws, utils.Imin(c, len(text)+1)))
    Lsp.Items = items
    chs := CompleteItems(prefix)
    var it interface{}
    if len(chs) == 1 {
        k, _ := utils.Integer(chs[0].Value)
        it = items[k]
    } else {
        title := "Complete "
        if prefix == "" {
            title += "here"
        } else {
            title += prefix
        }
        r, ok := screen.Picker(title, prefix, CompleteItems, nil, "put it in")
        if !ok {
            return editor.Succeed()
        }
        k, _ := utils.Integer(r)
        it = items[k]
    }
    return lspCompleteWith(v, JObj(it), l, ws, c)
}

var lspKinds = []string{"text", "meth", "func", "ctor", "fld", "var",
    "class", "intf", "mod", "prop", "unit", "val",
    "enum", "kw", "snip", "colr", "file", "ref", "dir",
    "enmb", "cnst", "strc", "evnt", "op", "type"}

// CompleteItems is the pick list items for completion query q (UTF-8).
func CompleteItems(q string) []screen.PickItem {
    fold := !fuzzy.HasUpperUTF8(q)
    type ci struct {
        key string
        it  screen.PickItem
    }
    var out []ci
    for i, itv := range Lsp.Items {
        it := JObj(itv)
        lab, _ := utils.JStr(it["label"])
        ft, hasFt := utils.JStr(it["filterText"])
        f := lab
        if hasFt {
            f = ft
        }
        score, pos := 0, []int(nil)
        if q != "" {
            sc, ps, ok := fuzzy.MatchUTF8(q, f, fold)
            if !ok {
                continue
            }
            score, pos = sc, ps
        }
        m := lab
        if hasFt {
            m = ft
        }
        if strings.HasPrefix(m, q) {
            score += 20
        }
        det, _ := utils.JStr(it["detail"])
        st, ok := utils.JStr(it["sortText"])
        if !ok {
            st = lab
        }
        kind := ""
        if k, ok := utils.JInt(it["kind"]); ok && k >= 1 && k <= len(lspKinds) {
            kind = lspKinds[k-1]
        }
        text := lab
        if det != "" {
            text += "  " + det
        }
        if hasFt {
            pos = nil
        }
        out = append(out, ci{utils.RightP(utils.Itoa(utils.Imax(0, 100000000-score)), 12, "0") + "\x00" + st,
            screen.PickItem{Label: utils.Left(kind, 5), Text: text, Pos: pos, Value: utils.Itoa(i)}})
    }
    sort.SliceStable(out, func(i, j int) bool { return out[i].key < out[j].key })
    var r []screen.PickItem
    for _, x := range out {
        r = append(r, x.it)
    }
    return r
}

// lspCompleteWith puts completion item it in on line l of view v.
func lspCompleteWith(v *editor.View, it utils.JObj, l, ws, c int) (string, bool) {
    enc := Of(v.Fd).Enc
    var rg interface{}
    nw := ""
    if e := JObj(it["textEdit"]); e != nil {
        rg = e["range"]
        if rg == nil {
            rg = e["insert"]
        }
        nw, _ = utils.JStr(e["newText"])
    } else {
        rg = Tbl("start", lspPos(v, l, ws, enc), "end", lspPos(v, l, c, enc))
        var ok bool
        nw, ok = utils.JStr(it["insertText"])
        if !ok {
            nw, _ = utils.JStr(it["label"])
        }
    }
    text, cur := nw, len(nw)
    if n, ok := utils.JInt(it["insertTextFormat"]); ok && n == 2 {
        text, cur = Snippet(nw)
    }
    if cur == len(text) && strings.HasSuffix(text, "()") {
        cur--
    }
    e := Tbl("range", rg, "newText", text)
    a := jGetInt(rg, "start", "line") + 1
    a0 := a
    col, _ := Col(v, a, jGetInt(rg, "start", "character"), enc)
    before := text[:cur]
    if k := strings.LastIndex(before, "\n"); k >= 0 {
        a += strings.Count(before, "\n")
        tail := before[k+1:]
        tail = editor.FromUTF8Or(v, tail)
        col = 1 + len(tail)
    } else {
        b := before
        b = editor.FromUTF8Or(v, b)
        col += len(b)
    }
    all := utils.JArr{e}
    delta := 0
    for _, x := range jArr(it["additionalTextEdits"]) {
        all = append(all, x)
        if jGetInt(x, "range", "start", "line")+1 < a0 {
            t, _ := jGetStr(x, "newText")
            delta += strings.Count(t, "\n") - (jGetInt(x, "range", "end", "line") - jGetInt(x, "range", "start", "line"))
        }
    }
    ApplyEdits(v, all, enc)
    a += delta
    editor.ShowSpan(v, col, 1)
    if v.Bykey && v.Aidpos != nil {
        v.Cursor = editor.DataCursor(v, a, col)
    } else {
        v.Cur = a
        v.Colptr = col
    }
    if strings.Contains(text, "(") && Has(Of(v.Fd).Caps["signatureHelpProvider"]) {
        lspSignature(v, []int{a, col}, true)
    }
    return editor.Succeed()
}

// lspSnippet is the text of snippet s, and the offset of its first tab
// stop (else the end).
// lspSnippetBody is a placeholder's text from sc, up to the } that ends
// it (not one of a placeholder in it, nor one after a \), left at it.
func lspSnippetBody(sc *utils.Scanner) string {
    start := sc.Pos
    depth := 0
    for !sc.AtEnd() {
        switch {
        case sc.Match("\\"):
            sc.Move(1)
        case sc.Match("${"):
            depth++
        case sc.Peek() == '}':
            if depth == 0 {
                return sc.S[start-1 : sc.Pos-1]
            }
            depth--
            sc.Move(1)
        default:
            sc.Move(1)
        }
    }
    return sc.S[start-1:]
}

// Snippet is snippet s (a completion's, in the language server
// protocol's snippet syntax) as plain text -- placeholders as their
// default text, choices as their first -- and where the cursor goes in
// it: tab stop 1 (the first numbered), else $0, else the end.
func Snippet(s string) (string, int) {
    var out strings.Builder
    first, zero := -1, -1
    sc := utils.Scan(s)
    for !sc.AtEnd() {
        out.WriteString(sc.UptoOrEnd(utils.Cs("$\\")))
        if sc.Match("\\") {
            if c, ok := sc.Move(1); ok {
                out.WriteString(c)
            } else {
                out.WriteString("\\")
            }
        } else if sc.Match("$") {
            if sc.Match("{") {
                n, _ := sc.Many(utils.CsDigits)
                if n == "0" {
                    if zero < 0 {
                        zero = out.Len()
                    }
                } else if n != "" && first < 0 {
                    first = out.Len()
                }
                if sc.Match(":") {
                    // (placeholders in it too: ${1:f(${2:x})} is f(x))
                    t, _ := Snippet(lspSnippetBody(sc))
                    out.WriteString(t)
                } else if sc.Match("|") {
                    out.WriteString(sc.UptoOrEnd(utils.Cs(",|")))
                    sc.UptoOrEnd(utils.Cs("}"))
                } else {
                    sc.UptoOrEnd(utils.Cs("}"))
                }
                sc.Match("}")
            } else if n, ok := sc.Many(utils.CsDigits); ok {
                if n == "0" {
                    if zero < 0 {
                        zero = out.Len()
                    }
                } else if first < 0 {
                    first = out.Len()
                }
            } else {
                out.WriteString("$")
            }
        }
    }
    if first >= 0 {
        return out.String(), first
    }
    if zero >= 0 {
        return out.String(), zero
    }
    return out.String(), out.Len()
}

// lspFix: LSP FIX.
func lspFix(v *editor.View) (string, bool) {
    if !Has(Of(v.Fd).Caps["codeActionProvider"]) {
        return editor.Emsg(v, "The language server has no fixes")
    }
    p, ok := lspHere(v)
    if !ok {
        return editor.Emsg(v, "The cursor is not on a line")
    }
    l := jGetInt(p, "position", "line") + 1
    delete(p, "position")
    enc := Of(v.Fd).Enc
    p["range"] = Tbl("start", lspPos(v, l, 1, enc), "end", lspPos(v, l, len(v.Lt(l))+1, enc))
    ds := utils.JArr{}
    for _, d := range v.Fd.Diags {
        if d.Line <= l && l <= d.Eline && d.Raw != nil {
            ds = append(ds, d.Raw)
        }
    }
    p["context"] = Tbl("diagnostics", ds)
    r, ok := lspRequest(Of(v.Fd), "textDocument/codeAction", p, 0)
    if !ok {
        return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
    }
    var acts utils.JArr
    seen := map[string]bool{}
    for _, a := range jArr(r) {
        if a == nil {
            continue
        }
        t, ok := jGetStr(a, "title")
        if ok && seen[t] {
            continue
        }
        if ok {
            seen[t] = true
        }
        if isTrue(JGet(a, "isPreferred")) {
            acts = append(utils.JArr{a}, acts...)
        } else {
            acts = append(acts, a)
        }
    }
    if len(acts) == 0 {
        editor.Msg(v, "No fixes for this line")
        return editor.Succeed()
    }
    var a interface{}
    k, _ := jGetStr(acts[0], "kind")
    if len(acts) == 1 && (isTrue(JGet(acts[0], "isPreferred")) || strings.HasPrefix(k, "quickfix")) {
        a = acts[0]
    } else {
        Lsp.Items = acts
        r, ok := screen.Picker("Fixes for line "+utils.Itoa(l), "", FixItems, nil, "do it")
        if !ok {
            return editor.Succeed()
        }
        i, _ := utils.Integer(r)
        a = acts[i-1]
    }
    return lspDoAction(v, JObj(a))
}

// FixItems is the pick list items for fix query q (UTF-8).
func FixItems(q string) []screen.PickItem {
    fold := !fuzzy.HasUpperUTF8(q)
    var out []screen.PickItem
    for i, a := range Lsp.Items {
        t, _ := jGetStr(a, "title")
        var pos []int
        if q != "" {
            _, ps, ok := fuzzy.MatchUTF8(q, t, fold)
            if !ok {
                continue
            }
            pos = ps
        }
        out = append(out, screen.PickItem{Label: utils.Right(utils.Itoa(i+1), 2), Text: t, Pos: pos, Value: utils.Itoa(i + 1)})
    }
    return out
}

// lspDoAction does code action (or command) a.
func lspDoAction(v *editor.View, a utils.JObj) (string, bool) {
    s := Of(v.Fd)
    var c utils.JObj
    if _, ok := a["command"].(string); ok {
        c = a
    } else {
        x := s.Caps["codeActionProvider"]
        if a["edit"] == nil && a["command"] == nil && JObj(x) != nil && isTrue(JGet(x, "resolveProvider")) {
            r, ok := lspRequest(s, "codeAction/resolve", a, 0)
            if !ok {
                return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
            }
            a = JObj(r)
        }
        if e := JObj(a["edit"]); e != nil {
            if _, _, ok := ApplyWsedit(v, s, e); !ok {
                return editor.Emsg(v, "Nothing changed")
            }
        }
        c = JObj(a["command"])
    }
    if c != nil {
        x := Tbl("command", c["command"])
        if c["arguments"] != nil {
            x["arguments"] = c["arguments"]
        }
        if _, ok := lspRequest(s, "workspace/executeCommand", x, 0); !ok {
            return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
        }
    }
    return editor.Succeed()
}

// lspSignature: LSP SIGNATURE.
func lspSignature(v *editor.View, here []int, quiet bool) (string, bool) {
    if !Has(Of(v.Fd).Caps["signatureHelpProvider"]) {
        return editor.Emsg(v, "The language server does not give signatures")
    }
    p, ok := lspHere(v)
    if !ok {
        return editor.Emsg(v, "The cursor is not on a line")
    }
    if here != nil {
        p["position"] = lspPos(v, here[0], here[1], Of(v.Fd).Enc)
    }
    r, ok := lspRequest(Of(v.Fd), "textDocument/signatureHelp", p, 0)
    if !ok {
        if quiet {
            return editor.Succeed()
        }
        return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
    }
    sigs := jArr(JGet(r, "signatures"))
    if len(sigs) == 0 {
        if !quiet {
            editor.Msg(v, "No signature here")
        }
        return editor.Succeed()
    }
    act := 1
    if n, ok := utils.JInt(JGet(r, "activeSignature")); ok {
        act = n + 1
    }
    if !(1 <= act && act <= len(sigs)) {
        act = 1
    }
    ks := []int{act}
    if !quiet {
        for k := 1; k <= len(sigs); k++ {
            if k != act {
                ks = append(ks, k)
            }
        }
    }
    for _, k := range ks {
        s := sigs[k-1]
        ap := 0
        if n, ok := utils.JInt(JGet(s, "activeParameter")); ok {
            ap = n + 1
        } else if n, ok := utils.JInt(JGet(r, "activeParameter")); ok {
            ap = n + 1
        }
        extra := ""
        if len(sigs) > 1 && k == act {
            extra = "  (" + utils.Itoa(len(sigs)) + " forms)"
        }
        lspMsg(v, SigLabel(s, ap, Of(v.Fd).Enc)+extra)
        if k == act && !quiet && ap > 0 {
            ps := jArr(JGet(s, "parameters"))
            if ap <= len(ps) {
                if d := JGet(ps[ap-1], "documentation"); d != nil {
                    for _, line := range lspDocLines(d) {
                        lspMsg(v, "   "+line)
                    }
                }
            }
        }
    }
    return editor.Succeed()
}

// lspUnitsToByte is offset n in UTF-8 text l, counted as encoding enc
// counts (UTF-16 units, or bytes for "utf-8"), as a byte offset.
func lspUnitsToByte(l string, n int, enc string) int {
    if enc == "utf-8" {
        return n
    }
    u := 0
    for i, r := range l {
        if u >= n {
            return i
        }
        if r > 0xFFFF {
            u += 2
        } else {
            u++
        }
    }
    return len(l)
}

// SigLabel is signature s's label with its active parameter (ap, 1 for
// the first) marked, the parameter's place given as a string or as offsets
// in encoding enc.
func SigLabel(s interface{}, ap int, enc string) string {
    l, _ := jGetStr(s, "label")
    ps := jArr(JGet(s, "parameters"))
    if ap < 1 || ap > len(ps) {
        return l
    }
    pl := JGet(ps[ap-1], "label")
    var a, b int
    if arr, ok := pl.(utils.JArr); ok {
        if len(arr) < 2 {
            return l
        }
        x, ok1 := utils.JInt(arr[0])
        y, ok2 := utils.JInt(arr[1])
        if !ok1 || !ok2 {
            return l
        }
        // (offsets in the label as the server counts: UTF-16 units
        // unless UTF-8 was agreed)
        a, b = lspUnitsToByte(l, x, enc)+1, lspUnitsToByte(l, y, enc)+1
    } else {
        t, ok := utils.JStr(pl)
        if !ok {
            return l
        }
        st := utils.Upto(utils.Cs("("), l, 1)
        if st == 0 {
            st = 1
        }
        a = utils.Find(t, l, st)
        if a == 0 {
            a = utils.Find(t, l, 1)
        }
        if a == 0 {
            return l
        }
        b = a + len(t)
    }
    if !(1 <= a && a <= b && b <= len(l)+1) {
        return l
    }
    return utils.Sub(l, 1, a) + ">>" + utils.Sub(l, a, b) + "<<" + utils.From(l, b)
}

// lspDocLines is the lines of documentation d, up to 3.
func lspDocLines(d interface{}) []string {
    s, ok := utils.JStr(d)
    if !ok {
        s, _ = jGetStr(d, "value")
    }
    var out []string
    for _, line := range strings.Split(s, "\n") {
        if len(out) >= 3 {
            break
        }
        if strings.HasPrefix(line, "```") || utils.Trim(line) == "" {
            continue
        }
        out = append(out, line)
    }
    return out
}

// lspRename: LSP RENAME newname.
func lspRename(v *editor.View, name string) (string, bool) {
    if !Has(Of(v.Fd).Caps["renameProvider"]) {
        return editor.Emsg(v, "The language server does not rename")
    }
    p, ok := lspHere(v)
    if !ok {
        return editor.Emsg(v, "The cursor is not on a line")
    }
    p["newName"] = editor.ToUTF8(v, name)
    r, ok := lspRequest(Of(v.Fd), "textDocument/rename", p, 0)
    if !ok {
        return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
    }
    if r == nil {
        return editor.Emsg(v, "Nothing to rename here")
    }
    n, nf, ok := ApplyWsedit(v, Of(v.Fd), JObj(r))
    if !ok {
        return editor.Emsg(v, "Nothing to rename here")
    }
    editor.Msg(v, "Renamed: "+utils.Itoa(n)+" change(s) in "+utils.Itoa(nf)+" file(s)")
    return editor.Succeed()
}

// lspFormat: LSP FORMAT [target|BLOCK].
func lspFormat(v *editor.View, s string) (string, bool) {
    a, b := 0, 0
    meth := ""
    caps := Of(v.Fd).Caps
    if utils.TrimBoth(s) != "" {
        if r, ok := commands.BlockOperand(s); ok {
            if r != "" {
                return editor.BadOperand(v, r)
            }
            e, ok := commands.BlockEndsIn(v.Fd)
            if !ok {
                return editor.Emsg(v, "There is no block here")
            }
            a, b = e[0], e[2]
        } else {
            t, ok := editor.OptTarget(v, s)
            if !ok {
                return editor.Failed()
            }
            rg, ok := editor.RangeOf(v, t)
            if !ok {
                return editor.Failed()
            }
            a, b = rg.First, rg.Last
        }
        if a > b {
            editor.Msg(v, "No lines to format")
            return editor.Succeed()
        }
        if !Has(caps["documentRangeFormattingProvider"]) {
            return editor.Emsg(v, "The language server does not format part of a file")
        }
        meth = "textDocument/rangeFormatting"
    } else {
        if !Has(caps["documentFormattingProvider"]) {
            return editor.Emsg(v, "The language server does not format")
        }
        meth = "textDocument/formatting"
    }
    lspSync(v)
    p := Tbl("textDocument", Tbl("uri", v.Fd.LspURI))
    enc := Of(v.Fd).Enc
    if a != 0 {
        p["range"] = Tbl("start", lspPos(v, a, 1, enc), "end", lspPos(v, b, len(v.Lt(b))+1, enc))
    }
    ts := v.Fd.Tabsin
    if ts == 0 {
        ts = 8
    }
    spaces := true
    for _, l := range v.Fd.Lines {
        if strings.Contains(l.Text, "\t") {
            spaces = false
            break
        }
    }
    p["options"] = Tbl("tabSize", ts, "insertSpaces", utils.JBool(spaces))
    r, ok := lspRequest(Of(v.Fd), meth, p, 0)
    if !ok {
        return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
    }
    if len(jArr(r)) == 0 {
        editor.Msg(v, "Nothing to change")
        return editor.Succeed()
    }
    n := ApplyEdits(v, jArr(r), enc)
    v.Cur = utils.Imin(v.Cur, v.Nl())
    editor.Msg(v, "Formatted: "+utils.Itoa(n)+" change(s)")
    return editor.Succeed()
}

// Of is file fd's language server, or nil.
func Of(fd *editor.FData) *Server {
    s, _ := fd.Lsp.(*Server)
    return s
}

// SetServer makes s file fd's language server (nil: none).
func SetServer(fd *editor.FData, s *Server) {
    if s == nil {
        fd.Lsp = nil
        return
    }
    fd.Lsp = s
}

// Renamed: file fd has a new name -- its server sees it closed (and
// then, at the next change, opened by the new name).
func Renamed(fd *editor.FData) {
    if s := Of(fd); s != nil {
        if fd.LspOpen {
            lspClose(s, fd, fd.LspURI)
            delete(s.Docs, fd.LspURI)
        }
        fd.Lsp, fd.LspOpen, fd.LspTried = nil, false, false
    }
}
