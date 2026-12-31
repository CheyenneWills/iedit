// Keeping the server's copy of each file in step with the editor's.

package lsp

import (
    "strings"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// Keeping files in step

// Service is called before every screen is shown: read what the
// servers have sent; with SET LSP ON, give each file in the ring a server
// and keep it in step; close the files that have left the ring.
func Service() {
    for _, s := range Lsp.Servers {
        for s.State != "dead" && lspReady(s) {
            if !lspReceive(s) {
                break
            }
        }
    }
    inring := map[*editor.FData]bool{}
    for _, v := range editor.Ring {
        inring[v.Fd] = true
    }
    if Lsp.On {
        for _, v := range editor.Ring {
            lspSync(v)
        }
    }
    for _, s := range Lsp.Servers {
        for uri, fd := range s.Docs {
            if !inring[fd] {
                lspClose(s, fd, uri)
                delete(s.Docs, uri)
            }
        }
    }
}

// lspSync keeps the file of view v in step with its server.
func lspSync(v *editor.View) {
    fd := v.Fd
    if fd.Memory {
        return
    }
    if Of(fd) != nil && Of(fd).State == "dead" {
        lspClearDocs(Of(fd))
    }
    if Of(fd) == nil {
        if fd.LspTried {
            return
        }
        fd.LspTried = true
        s, ok := lspServerFor(v)
        if !ok {
            return
        }
        SetServer(fd, s)
        fd.LspURI = URI(lspPath(v.Fname))
        fd.Diags = nil
    }
    s := Of(fd)
    if s.State != "ready" {
        return
    }
    if !fd.LspOpen {
        s.Docs[fd.LspURI] = fd
        ext, _ := FileExt(v.Fname)
        var lang interface{} = s.Conf.Langid
        if o, ok := s.Conf.Langid.(utils.JObj); ok {
            if l, ok := utils.JStr(o[ext]); ok {
                lang = l
            } else {
                lang = s.Conf.Name
            }
        }
        fd.LspVer = 1
        lspSendNote(s, "textDocument/didOpen", Tbl("textDocument", Tbl(
            "uri", fd.LspURI, "languageId", lang, "version", 1, "text", lspText(v))))
        if lspSyncKind(s) == 2 {
            Snapshot(v)
        }
        fd.LspOpen = true
        fd.LspDirty = false
        lspSemAsk(s, fd)
        return
    }
    if fd.LspDirty {
        fd.LspDirty = false
        if lspSyncKind(s) == 0 {
            return // (a server that takes no changes: none sent)
        }
        // (nothing differs -- a change undone, say: nothing to send)
        changes, ok := Changes(s, v)
        if !ok {
            return
        }
        fd.LspVer++
        lspSendNote(s, "textDocument/didChange", Tbl(
            "textDocument", Tbl("uri", fd.LspURI, "version", fd.LspVer),
            "contentChanges", changes))
        lspSemAsk(s, fd)
        fd.Occs = nil
        fd.OccAt = nil
    }
}

// Changes is the contentChanges that bring server s's copy of view
// v's file up to date: if the server takes changes in parts, the lines
// that differ from what it was last sent, as one change in place of those
// lines (whole lines, so every position is at a line's start: no UTF-16
// counting); else the whole text.  Comparing, rather than recording each
// edit, means no way of changing the file can be missed.  ok is false if
// nothing differs.
func Changes(s *Server, v *editor.View) (utils.JArr, bool) {
    fd := v.Fd
    old := fd.LspSnap
    if lspSyncKind(s) == 2 && old != nil && fd.LspSnapCodec == v.Codec &&
        fd.LspSnapTabsin == v.Fd.Tabsin {
        n := min(len(old), v.Nl())
        // the lines the same at the top, then at the bottom
        a := 0
        for a < n && old[a] == v.Lt(a+1) {
            a++
        }
        b := 0
        for b < n-a && old[len(old)-1-b] == v.Lt(v.Nl()-b) {
            b++
        }
        if a == len(old) && a == v.Nl() {
            return nil, false
        }
        var text strings.Builder
        mid := make([]string, 0, v.Nl()-b-a)
        for k := a + 1; k <= v.Nl()-b; k++ {
            mid = append(mid, v.Lt(k))
            text.WriteString(editor.ToUTF8(v, v.Lt(k)) + "\n")
        }
        c := Tbl("range", Tbl("start", Tbl("line", a, "character", 0),
            "end", Tbl("line", len(old)-b, "character", 0)),
            "text", text.String())
        snap := make([]string, 0, a+len(mid)+b)
        snap = append(snap, old[:a]...)
        snap = append(snap, mid...)
        snap = append(snap, old[len(old)-b:]...)
        fd.LspSnap = snap
        return utils.JArr{c}, true
    }
    if lspSyncKind(s) == 2 {
        Snapshot(v)
    }
    return utils.JArr{Tbl("text", lspText(v))}, true
}

// Snapshot notes view v's file as its server now has it.
func Snapshot(v *editor.View) {
    snap := make([]string, v.Nl())
    for l := 1; l <= v.Nl(); l++ {
        snap[l-1] = v.Lt(l)
    }
    v.Fd.LspSnap = snap
    v.Fd.LspSnapCodec = v.Codec
    v.Fd.LspSnapTabsin = v.Fd.Tabsin
}

// lspSyncKind is how server s takes changes: 2 a part at a time, 1 the
// whole text, 0 not at all (its textDocumentSync capability, a number or
// an object).
func lspSyncKind(s *Server) int {
    t := s.Caps["textDocumentSync"]
    if o := JObj(t); o != nil {
        t = o["change"]
    }
    if n, ok := utils.JInt(t); ok {
        return n
    }
    return 1
}

// lspClose: the file has left the ring.
func lspClose(s *Server, fd *editor.FData, uri string) {
    lspSendNote(s, "textDocument/didClose", Tbl("textDocument", Tbl("uri", uri)))
    fd.LspSnap = nil
    fd.Lsp = nil
    fd.LspOpen = false
    fd.LspTried = false
    fd.Diags = nil
    fd.LspVer++ // (answers to what was asked before are not taken)
    lspSemClear(fd)
}
