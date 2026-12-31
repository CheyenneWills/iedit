// SET LSP, QUERY LSP and the LSP command.

package lsp

import (
    "os"
    "sort"
    "strings"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

// SET LSP, QUERY LSP and the LSP command

// SetLsp: SET LSP ON|OFF -- language servers used (started as a file
// needs one), or stopped.
func SetLsp(v *editor.View, s string) (string, bool) {
    return commands.SetOnoffDo(v, s, func(on bool) {
        Lsp.On = on
        if on {
            for _, x := range editor.Ring {
                x.Fd.LspTried = false
            }
            return
        }
        for _, x := range append([]*Server(nil), Lsp.Servers...) {
            if x.State != "dead" {
                Stop(x)
            }
        }
    })
}

func QLsp(v *editor.View, a string) (*editor.QRes, bool) {
    s := Of(v.Fd)
    if s != nil {
        return editor.Qr("LSP", editor.OnOff(Lsp.On), s.Conf.Name+" ("+s.State+")")
    }
    return editor.Qr("LSP", editor.OnOff(Lsp.On), "(no server for this file)")
}

// CmdLsp: LSP subcommand ...
func CmdLsp(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    a := "STATUS"
    if len(w) > 0 {
        a = utils.Upper(w[0])
        w = w[1:]
    }
    if a == "ON" || a == "OFF" {
        return SetLsp(v, s)
    }
    if utils.Abbrev(a, "STATUS", 1) {
        return lspStatus(v)
    }
    if utils.Abbrev(a, "NEXT", 1) {
        return GotoDiag(v, 1)
    }
    if utils.Abbrev(a, "PREV", 1) || utils.Abbrev(a, "PREVIOUS", 1) {
        return GotoDiag(v, -1)
    }
    if utils.Abbrev(a, "DIAGNOSTICS", 1) {
        return lspListDiags(v)
    }
    srv := Of(v.Fd)
    if utils.Abbrev(a, "RESTART", 7) {
        // (every file the server had is given one again, not only this)
        var fds []*editor.FData
        if srv != nil {
            seen := map[*editor.FData]bool{}
            add := func(fd *editor.FData) {
                if !seen[fd] {
                    seen[fd] = true
                    fds = append(fds, fd)
                }
            }
            for _, fd := range srv.Docs {
                add(fd)
            }
            for _, w := range editor.Ring {
                if Of(w.Fd) == srv {
                    add(w.Fd)
                }
            }
        }
        Stop(srv)
        for _, fd := range fds {
            fd.LspTried = false
        }
        v.Fd.LspTried = false
        if !Lsp.On {
            return editor.Emsg(v, "LSP is OFF")
        }
        lspSync(v)
        return editor.Succeed()
    }
    if utils.Abbrev(a, "STOP", 4) {
        if !Stop(srv) {
            return editor.Emsg(v, "No language server for this file")
        }
        v.Fd.LspTried = true
        return editor.Succeed()
    }
    if srv != nil && srv.State != "ready" {
        if srv.State == "dead" {
            lspClearDocs(srv)
            Stop(srv)
            srv = nil
        } else {
            return editor.Emsg(v, "The language server is starting")
        }
    }
    if srv == nil {
        return editor.Emsg(v, "No language server for this file")
    }
    Lsp.View = v
    switch {
    case utils.Abbrev(a, "COMPLETE", 5):
        return lspComplete(v)
    case utils.Abbrev(a, "FIX", 3):
        return lspFix(v)
    case utils.Abbrev(a, "RENAME", 3):
        if len(w) == 0 {
            return editor.MissingOperand(v)
        }
        if len(w) > 1 {
            return editor.BadOperand(v, w[1])
        }
        return lspRename(v, w[0])
    case utils.Abbrev(a, "FORMAT", 3):
        sc := utils.Scan(s)
        sc.Blanks()
        sc.Many(utils.CsLetters)
        return lspFormat(v, sc.TabEnd())
    case utils.Abbrev(a, "SIGNATURE", 3):
        return lspSignature(v, nil, false)
    case utils.Abbrev(a, "HOVER", 1):
        return lspHover(v)
    case utils.Abbrev(a, "DEFINITION", 3):
        return lspDefinition(v)
    case utils.Abbrev(a, "REFERENCES", 3):
        return lspReferences(v)
    }
    return editor.BadOperand(v, s)
}

func lspStatus(v *editor.View) (string, bool) {
    editor.Msg(v, "LSP "+editor.OnOff(Lsp.On))
    for _, s := range Lsp.Servers {
        if s.State != "dead" {
            editor.MsgUTF8(v, s.Conf.Name+" "+s.State+" in "+s.Root+" ("+utils.Itoa(len(s.Docs))+" file(s), "+s.Enc+")")
        }
    }
    return editor.Succeed()
}

// GotoDiag: LSP NEXT (dir 1) and PREV (-1).
func GotoDiag(v *editor.View, dir int) (string, bool) {
    lo, hi := editor.Firstl(v), editor.Lastl(v)
    var best *editor.LDiag
    for _, d := range v.Fd.Diags {
        if d.Line < lo || d.Line > hi || !editor.InScope(v, d.Line) {
            continue
        }
        if (dir > 0 && d.Line > v.Cur) || (dir < 0 && d.Line < v.Cur) {
            if best == nil || (dir > 0 && d.Line < best.Line) || (dir < 0 && d.Line > best.Line) {
                best = d
            }
        }
    }
    if best == nil {
        return editor.Emsg(v, "No more diagnostics")
    }
    return Moveto(v, best.Line, best.Col)
}

// Moveto makes line l current and column c the column pointer.
func Moveto(v *editor.View, l, c int) (string, bool) {
    v.Cur = l
    v.Colptr = c
    editor.ShowSpan(v, c, 1)
    v.Cursor = editor.DataCursor(v, l, c)
    return editor.Succeed()
}

// lspListDiags: LSP DIAGNOSTICS.
func lspListDiags(v *editor.View) (string, bool) {
    if len(v.Fd.Diags) == 0 {
        editor.Msg(v, "No diagnostics")
        return editor.Succeed()
    }
    for _, d := range v.Fd.Diags {
        lspMsg(v, utils.Itoa(d.Line)+":"+utils.Itoa(d.Col)+" "+"EWIH"[d.Sev-1:d.Sev]+" "+d.Text)
    }
    return editor.Succeed()
}

// LspAt is "the cursor" for an LSP command: where the cursor was in the
// text when the key that ran it was pressed (Enter for the command
// line, or any other); the current line and column pointer if it was on
// the command line, or for a macro.
func LspAt(v *editor.View) (int, int) {
    l, c := v.Cur, v.Colptr
    if v.Aidpos != nil {
        l = v.Aidpos[0]
        if v.Aidpos[1] != 0 {
            c = v.Aidpos[1]
        }
    }
    return l, c
}

// lspHere is the params of a request about the text at the cursor.
func lspHere(v *editor.View) (utils.JObj, bool) {
    lspSync(v)
    l, c := LspAt(v)
    if !(1 <= l && l <= v.Nl()) || Of(v.Fd) == nil {
        return nil, false
    }
    return Tbl("textDocument", Tbl("uri", v.Fd.LspURI), "position", lspPos(v, l, c, Of(v.Fd).Enc)), true
}

// lspHover: LSP HOVER.
func lspHover(v *editor.View) (string, bool) {
    p, ok := lspHere(v)
    if !ok {
        return editor.Emsg(v, "The cursor is not on a line")
    }
    r, ok := lspRequest(Of(v.Fd), "textDocument/hover", p, 0)
    if !ok {
        return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
    }
    if r == nil {
        editor.Msg(v, "Nothing to show")
        return editor.Succeed()
    }
    s := ""
    switch c := JGet(r, "contents").(type) {
    case string:
        s = c
    case utils.JObj:
        s, _ = utils.JStr(c["value"])
    case utils.JArr:
        s = lspJoin(c)
    }
    for _, line := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
        if s == "" || strings.HasPrefix(line, "```") {
            continue
        }
        lspMsg(v, line)
    }
    return editor.Succeed()
}

// lspJoin is MarkedString[] as text.
func lspJoin(l utils.JArr) string {
    var parts []string
    for _, x := range l {
        if o, ok := x.(utils.JObj); ok {
            s, _ := utils.JStr(o["value"])
            parts = append(parts, s)
        } else {
            s, _ := utils.JStr(x)
            parts = append(parts, s)
        }
    }
    return strings.Join(parts, "\n")
}

// lspDefinition: LSP DEFINITION.  Where the server gives more than one
// place (a C function declared in a header and defined in a .c file),
// the first; again, with the cursor on one of them, the next, round to
// the first.
func lspDefinition(v *editor.View) (string, bool) {
    p, ok := lspHere(v)
    if !ok {
        return editor.Emsg(v, "The cursor is not on a line")
    }
    r, ok := lspRequest(Of(v.Fd), "textDocument/definition", p, 0)
    if !ok {
        return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
    }
    locs := Locations(r)
    if len(locs) == 0 {
        return editor.Emsg(v, "No definition found")
    }
    k := 0
    if i := LocAt(v, locs, jGetInt(p, "position", "line"), jGetInt(p, "position", "character")); i >= 0 {
        k = (i + 1) % len(locs)
    }
    if len(locs) > 1 {
        editor.Msg(v, "Definition "+utils.Itoa(k+1)+" of "+utils.Itoa(len(locs)))
    }
    return lspGoto(v, locs[k].Uri, locs[k].rg)
}

// LocAt is the index of the place in locs that position line, ch
// (the server's, from 0) of view v's file is in; -1 if none.
func LocAt(v *editor.View, locs []lspLoc, line, ch int) int {
    for i, loc := range locs {
        if loc.Uri != v.Fd.LspURI || jGetInt(loc.rg, "start", "line") != line {
            continue
        }
        a := jGetInt(loc.rg, "start", "character")
        b := jGetInt(loc.rg, "end", "character")
        if jGetInt(loc.rg, "end", "line") != line {
            b = a
        }
        if a <= ch && ch <= b {
            return i
        }
    }
    return -1
}

// lspLoc is a place a server gives: a file's URI and a range in it.
type lspLoc struct {
    Uri string
    rg  interface{}
}

// Locations is the places in a server's answer r -- a Location, or
// a list of Locations or LocationLinks -- each once.
func Locations(r interface{}) []lspLoc {
    a, ok := r.(utils.JArr)
    if !ok {
        a = utils.JArr{r}
    }
    var out []lspLoc
    seen := map[string]bool{}
    for _, loc := range a {
        if JObj(loc) == nil {
            continue
        }
        uri, ok := jGetStr(loc, "uri")
        if !ok {
            uri, _ = jGetStr(loc, "targetUri")
        }
        rg := JGet(loc, "targetSelectionRange")
        if rg == nil {
            rg = JGet(loc, "range")
        }
        key := uri + " " + utils.Itoa(jGetInt(rg, "start", "line"))
        if uri == "" || seen[key] {
            continue
        }
        seen[key] = true
        out = append(out, lspLoc{uri, rg})
    }
    return out
}

// lspGoto goes to range rg of the file at uri.
func lspGoto(v *editor.View, uri string, rg interface{}) (string, bool) {
    path, ok := UriPath(uri)
    if !ok {
        return editor.EmsgUTF8(v, "Not a file: "+uri)
    }
    enc := Of(v.Fd).Enc
    nv := v
    if uri != v.Fd.LspURI {
        if _, ok := commands.IeditPath(v, commands.FileidQuote(path)); !ok {
            return editor.Failed()
        }
        if screen.RingSwitch != nil {
            nv = screen.RingSwitch
        }
    }
    l := jGetInt(rg, "start", "line") + 1
    if !(1 <= l && l <= nv.Nl()) {
        return editor.Succeed()
    }
    c, _ := Col(nv, l, jGetInt(rg, "start", "character"), enc)
    return Moveto(nv, l, c)
}

// lspReferences: LSP REFERENCES.
func lspReferences(v *editor.View) (string, bool) {
    p, ok := lspHere(v)
    if !ok {
        return editor.Emsg(v, "The cursor is not on a line")
    }
    p["context"] = Tbl("includeDeclaration", utils.JBool(true))
    r, ok := lspRequest(Of(v.Fd), "textDocument/references", p, 0)
    if !ok {
        return editor.EmsgUTF8(v, "LSP: "+Lsp.lastError)
    }
    locs := jArr(r)
    if len(locs) == 0 {
        editor.Msg(v, "No references found")
        return editor.Succeed()
    }
    here := utils.DirOf(lspPath(v.Fname)) + "/"
    // (the ring's files' paths, once: not for each place)
    ringPaths := make([]string, len(editor.Ring))
    for i, fv := range editor.Ring {
        ringPaths[i] = lspPath(fv.Fname)
    }
    for _, loc := range locs {
        u, _ := jGetStr(loc, "uri")
        path, ok := UriPath(u)
        if !ok {
            continue
        }
        l := jGetInt(loc, "range", "start", "line") + 1
        text := ""
        for i, fv := range editor.Ring {
            if ringPaths[i] == path {
                if l >= 1 && l <= fv.Nl() {
                    text = ": " + utils.TrimCBoth(editor.ToUTF8(fv, fv.Lt(l)), utils.Cs(" \t"))
                } else {
                    text = ""
                }
            }
        }
        shown := path
        if strings.HasPrefix(path, here) {
            shown = path[len(here):]
        }
        lspMsg(v, shown+" "+utils.Itoa(l)+text)
    }
    return editor.Succeed()
}

// Changing files: TextEdits and WorkspaceEdits

// ApplyEdits applies the TextEdits in edits to view v's file, from the
// end backwards.  Returns the number of changes.
func ApplyEdits(v *editor.View, edits utils.JArr, enc string) int {
    // (in the order of where they start, as given where that is the same:
    // compared part by part -- packed into one number, a line past 32767
    // overflowed it)
    type ke struct {
        line, ch, i int
        e           interface{}
    }
    var ks []ke
    for i, e := range edits {
        ks = append(ks, ke{jGetInt(e, "range", "start", "line"), jGetInt(e, "range", "start", "character"), i, e})
    }
    sort.SliceStable(ks, func(i, j int) bool {
        a, b := ks[i], ks[j]
        if a.line != b.line {
            return a.line < b.line
        }
        if a.ch != b.ch {
            return a.ch < b.ch
        }
        return a.i < b.i
    })
    for i := len(ks) - 1; i >= 0; i-- {
        ApplyEdit(v, ks[i].e, enc)
    }
    if len(ks) > 0 {
        v.Fd.Alt++
    }
    return len(ks)
}

// ApplyEdit applies one TextEdit e to view v's file.
func ApplyEdit(v *editor.View, e interface{}, enc string) int {
    r := JGet(e, "range")
    n := v.Nl()
    // (a range a server gets wrong -- a line before the first, an end
    // before its start -- kept to the file)
    a := utils.Imax(1, utils.Imin(jGetInt(r, "start", "line")+1, n+1))
    b := utils.Imax(a, utils.Imin(jGetInt(r, "end", "line")+1, n+1))
    pre, post := "", ""
    if a <= n {
        t := v.Lt(a)
        c, _ := Col(v, a, jGetInt(r, "start", "character"), enc)
        // (a character past the line's end is its end, as the protocol
        // has it: a server's 2147483647 is not padded out to)
        pre = utils.Sub(t, 1, utils.Imin(c, len(t)+1))
    }
    if b <= n {
        t := v.Lt(b)
        c, _ := Col(v, b, jGetInt(r, "end", "character"), enc)
        post = utils.From(t, utils.Imin(c, len(t)+1))
    }
    nw, _ := jGetStr(e, "newText")
    nw = editor.FromUTF8Or(v, nw)
    var parts []string
    for _, p := range strings.Split(pre+nw+post, "\n") {
        parts = append(parts, strings.TrimRight(p, "\r"))
    }
    if b > n && parts[len(parts)-1] == "" {
        parts = parts[:len(parts)-1]
    }
    old := utils.Imin(b, n) - a + 1
    for i := 1; i <= utils.Imin(old, len(parts)); i++ {
        editor.ReplaceLine(v, a+i-1, parts[i-1])
    }
    if len(parts) > old {
        editor.InsertLines(v, a+old-1, parts[old:], nil)
    } else if len(parts) < old {
        editor.DeleteLines(v, a+len(parts), old-len(parts))
    }
    return len(parts) - old
}

// ApplyWsedit applies WorkspaceEdit we from server s; view v gets the
// messages.  Returns the changes and the files changed.
func ApplyWsedit(v *editor.View, s *Server, we utils.JObj) (int, int, bool) {
    type per struct {
        uri   string
        edits utils.JArr
    }
    var pers []per
    if dcs := jArr(we["documentChanges"]); we["documentChanges"] != nil {
        for _, dc := range dcs {
            if ed := jArr(JGet(dc, "edits")); JGet(dc, "edits") != nil {
                u, _ := jGetStr(dc, "textDocument", "uri")
                pers = append(pers, per{u, ed})
            } else {
                k, ok := jGetStr(dc, "kind")
                if !ok {
                    k = "?"
                }
                editor.MsgUTF8(v, "LSP: a change to files themselves ("+k+") is not done")
            }
        }
    } else if ch := JObj(we["changes"]); ch != nil {
        var us []string
        for u := range ch {
            us = append(us, u)
        }
        sort.Strings(us)
        for _, u := range us {
            pers = append(pers, per{u, jArr(ch[u])})
        }
    }
    // (the files found first: a read-only one refuses the whole edit,
    // before any of it is made)
    type fe struct {
        v     *editor.View
        edits utils.JArr
    }
    var fes []fe
    for _, p := range pers {
        if len(p.edits) == 0 {
            continue
        }
        fv, ok := lspViewFor(v, p.uri)
        if !ok {
            continue
        }
        if fv.Fd.Readonly {
            editor.MsgUTF8(v, "LSP: "+fv.Fname+" is read-only; the change is not made")
            return 0, 0, false
        }
        fes = append(fes, fe{fv, p.edits})
    }
    n, nf := 0, 0
    for _, p := range fes {
        fv := p.v
        opened := false
        if fv.Step == nil {
            editor.BeginStep(fv)
            opened = true
        }
        n += ApplyEdits(fv, p.edits, s.Enc)
        nf++
        if opened {
            editor.EndStep(fv)
        }
    }
    if nf == 0 && len(pers) > 0 {
        return 0, 0, false
    }
    return n, nf, true
}

// lspViewFor is the view of the file at uri: v's own, one in the ring, or
// the file read into the ring.
func lspViewFor(v *editor.View, uri string) (*editor.View, bool) {
    if uri == v.Fd.LspURI && v.Fd.LspURI != "" {
        return v, true
    }
    path, ok := UriPath(uri)
    if !ok {
        editor.EmsgUTF8(v, "Not a file: "+uri)
        return nil, false
    }
    for _, fv := range editor.Ring {
        if !fv.Fd.Memory && lspPath(fv.Fname) == path {
            return fv, true
        }
    }
    sw, sp := screen.RingSwitch, screen.RingSwitchPos
    screen.RingSwitchPos = nil
    here, _ := os.Getwd()
    here += "/"
    name := path
    if strings.HasPrefix(path, here) {
        name = path[len(here):]
    }
    if _, ok := commands.IeditPath(v, commands.FileidQuote(name)); !ok {
        screen.RingSwitch, screen.RingSwitchPos = sw, sp
        return nil, false
    }
    fv := screen.RingSwitch
    if fv == nil {
        screen.RingSwitch, screen.RingSwitchPos = sw, sp
        return nil, false
    }
    screen.RingSwitch, screen.RingSwitchPos = sw, sp
    return fv, true
}
