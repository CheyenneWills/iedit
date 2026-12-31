// The messages to and from a server, and the reader of its replies.

package lsp

import (
    "errors"
    "io"
    "os"
    "sort"
    "strings"
    "syscall"
    "time"

    "iedit/internal/editor"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

// Messages

// lspWrite sends JSON-RPC message x to server s (queued, not waited for);
// false if the server is dead.
func lspWrite(s *Server, x utils.JObj) bool {
    if s.State == "dead" {
        return false
    }
    x["jsonrpc"] = "2.0"
    j := utils.JsonEncode(x)
    lspTrace("-> "+s.Conf.Name, j)
    if _, err := io.WriteString(s.Out, "Content-Length: "+utils.Itoa(len(j))+"\r\n\r\n"+j); err != nil {
        // a server that has stopped reading is ended (lspDied then says so)
        if errors.Is(err, macro.ErrNotReading) {
            syscall.Kill(-s.Pid, syscall.SIGTERM)
        }
        return false
    }
    return true
}

// lspSendRequest sends request meth with params; returns its id.
func lspSendRequest(s *Server, meth string, params interface{}) (int, bool) {
    id := s.nextid
    s.nextid++
    x := Tbl("id", id, "method", meth)
    if params != nil {
        x["params"] = params
    }
    return id, lspWrite(s, x)
}

func lspSendNote(s *Server, meth string, params interface{}) bool {
    x := Tbl("method", meth)
    if params != nil {
        x["params"] = params
    }
    return lspWrite(s, x)
}

// lspRequest sends a request and waits (up to ms milliseconds) for its
// answer, dealing with whatever else comes meanwhile.  Returns the
// answer's result (which may be nil), or fails on an error, a timeout or
// PA1.
func lspRequest(s *Server, meth string, params interface{}, ms int) (interface{}, bool) {
    id, ok := lspSendRequest(s, meth, params)
    if !ok {
        Lsp.lastError = "the server has ended"
        return nil, false
    }
    if ms <= 0 {
        ms = LSP_TIMEOUT
    }
    t0 := screen.KeysMsnow()
    for {
        if r, ok := Lsp.Answers[AnsKey{s, id}]; ok {
            delete(Lsp.Answers, AnsKey{s, id})
            if e := r["error"]; e != nil {
                Lsp.lastError = "error"
                if m, ok := jGetStr(e, "message"); ok {
                    Lsp.lastError = m
                }
                return nil, false
            }
            return r["result"], true
        }
        if s.State == "dead" {
            Lsp.lastError = s.Conf.Name + " has stopped"
            return nil, false
        }
        left := int64(ms) - (screen.KeysMsnow() - t0)
        if left <= 0 {
            Lsp.lastError = "no answer from " + s.Conf.Name
            lspGiveUp(s, id)
            return nil, false
        }
        if s.peek != nil || s.eof {
            lspReceive(s)
            continue
        }
        // a message, a key (PA1 stops the wait), or the time running out
        var keys chan byte
        if editor.Scr.Stty != "" {
            keys = screen.TtyIn
        }
        t := time.NewTimer(time.Duration(left) * time.Millisecond)
        select {
        case b, ok := <-s.Msgs:
            if !ok {
                s.eof = true
            } else {
                s.peek = b
            }
            lspReceive(s)
        case b, ok := <-keys:
            screen.TtyGot(b, ok)
            for screen.Kbhit() {
                k := screen.ReadkeyTty()
                if screen.IsPa1Key(k) {
                    t.Stop()
                    Lsp.lastError = "interrupted"
                    lspGiveUp(s, id)
                    return nil, false
                }
                screen.Kbd.Typeahead = append(screen.Kbd.Typeahead, k)
            }
        case <-t.C:
        case r := <-editor.ExitAsked:
            t.Stop()
            editor.EmergencyExit(r.Why, r.Stack)
        }
        t.Stop()
    }
}

// lspReady: is there something from server s?
func lspReady(s *Server) bool {
    if s.peek != nil || s.eof {
        return true
    }
    select {
    case b, ok := <-s.Msgs:
        if !ok {
            s.eof = true
        } else {
            s.peek = b
        }
        return true
    default:
        return false
    }
}

// lspReceive deals with the message from server s that is waiting.
// False at end of file (the server has ended).
func lspReceive(s *Server) bool {
    if s.peek == nil {
        if s.eof {
            Died(s)
        }
        return false
    }
    body := string(s.peek)
    s.peek = nil
    lspTrace("<- "+s.Conf.Name, body)
    xv, ok := utils.JsonDecode(body)
    x := JObj(xv)
    if !ok || x == nil {
        return true
    }
    idv, hasID := x["id"]
    id, isInt := utils.JInt(idv)
    if x["method"] != nil {
        if hasID && idv != nil {
            ServerRequest(s, x)
        } else {
            lspNotification(s, x)
        }
    } else if isInt && id == s.initid {
        lspInitialized(s, x)
    } else if fd, ok := s.Semreqs[id]; isInt && ok {
        delete(s.Semreqs, id)
        SemResult(s, fd, x)
    } else if o, ok := s.Occreqs[id]; isInt && ok {
        delete(s.Occreqs, id)
        OccResult(s, o.fd, o.ver, x)
    } else if isInt && Lsp.gaveUp[AnsKey{s, id}] {
        delete(Lsp.gaveUp, AnsKey{s, id}) // (not waited for now)
    } else if isInt {
        Lsp.Answers[AnsKey{s, id}] = x
    }
    return true
}

// lspGiveUp: request id to server s is no longer waited for -- the
// server asked to stop, its answer let go when it comes.
func lspGiveUp(s *Server, id int) {
    Lsp.gaveUp[AnsKey{s, id}] = true
    lspSendNote(s, "$/cancelRequest", Tbl("id", id))
}

// AnsKey is an answer's server and request number.
type AnsKey struct {
    S   *Server
    Id  int
}

// lspTrace adds message text j to the trace file, if there is one.
func lspTrace(who, j string) {
    p := os.Getenv("IEDIT_LSP_TRACE")
    if p == "" {
        return
    }
    f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600) // (it holds what the files say)
    if err != nil {
        return
    }
    f.WriteString(who + " " + j + "\n")
    f.Close()
}

// Died: server s has ended: say so, with the end of its error output.
func Died(s *Server) {
    if s.State == "dead" {
        return
    }
    s.State = "dead"
    s.Out.Close()
    lspReap(s, false)
    lspNote("Language server " + s.Conf.Name + " ended")
    if s.Errs != nil {
        for _, m := range s.Errs.Lines() {
            if m != "" {
                lspNote(m)
            }
        }
    }
    lspClearDocs(s)
    s.Docs = map[string]*editor.FData{}
}

// lspInitialized: the answer to initialize.
func lspInitialized(s *Server, x utils.JObj) {
    if e := x["error"]; e != nil {
        m, ok := jGetStr(e, "message")
        if !ok {
            m = "initialize"
        }
        lspNote("Language server " + s.Conf.Name + " failed: " + m)
        Stop(s)
        return
    }
    s.Caps = JObj(JGet(x, "result", "capabilities"))
    if s.Caps == nil {
        s.Caps = utils.JObj{}
    }
    e, ok := utils.JStr(s.Caps["positionEncoding"])
    if !ok {
        e, _ = utils.JStr(s.Caps["offsetEncoding"])
    }
    if e == "utf-8" {
        s.Enc = "utf-8"
    } else {
        s.Enc = "utf-16"
    }
    s.State = "ready"
    lspSendNote(s, "initialized", utils.JObj{})
    if s.Conf.Settings != nil {
        lspSendNote(s, "workspace/didChangeConfiguration", Tbl("settings", s.Conf.Settings))
    }
}

// ServerRequest answers a request from server s.
func ServerRequest(s *Server, x utils.JObj) {
    r := Tbl("id", x["id"])
    meth, _ := utils.JStr(x["method"])
    switch meth {
    case "workspace/configuration":
        res := utils.JArr{}
        for _, it := range jArr(JGet(x, "params", "items")) {
            var v interface{} = s.Conf.Settings
            if sec, ok := jGetStr(it, "section"); ok && s.Conf.Settings != nil {
                if g, ok := utils.JsonGet(s.Conf.Settings, sec); ok {
                    v = g
                }
            }
            res = append(res, v)
        }
        r["result"] = res
    case "window/workDoneProgress/create", "client/registerCapability",
        "client/unregisterCapability", "window/showMessageRequest",
        "workspace/inlayHint/refresh", "workspace/diagnostic/refresh",
        "workspace/codeLens/refresh":
        r["result"] = nil
    case "workspace/semanticTokens/refresh":
        r["result"] = nil
        for _, fd := range s.Docs {
            lspSemAsk(s, fd)
        }
    case "workspace/applyEdit":
        // (an active view of the last LSP command: a dropped sibling view
        // would take edits and messages unseen)
        v := Lsp.View
        if v != nil && !screen.InRing(v) && !screen.ViewShownElsewhere(v, 0) {
            var alt *editor.View
            for _, w := range editor.Ring {
                if w.Fd == v.Fd {
                    alt = w
                    break
                }
            }
            v = alt
        }
        if v == nil && len(editor.Ring) > 0 {
            v = editor.Ring[0]
        }
        applied := false
        if e := JGet(x, "params", "edit"); e != nil && v != nil {
            _, _, applied = ApplyWsedit(v, s, JObj(e))
        }
        r["result"] = Tbl("applied", utils.JBool(applied))
    case "workspace/workspaceFolders":
        r["result"] = utils.JArr{Tbl("uri", URI(s.Root), "name", s.Root)}
    default:
        r["error"] = Tbl("code", -32601, "message", "not supported: "+meth)
    }
    lspWrite(s, r)
}

// lspNotification handles a notification from server s.
func lspNotification(s *Server, x utils.JObj) {
    p := JObj(x["params"])
    if p == nil {
        return
    }
    meth, _ := utils.JStr(x["method"])
    switch meth {
    case "textDocument/publishDiagnostics":
        u, _ := utils.JStr(p["uri"])
        if fd := s.Docs[u]; fd != nil {
            fd.Diags = Diags(s, fd, jArr(p["diagnostics"]))
            fd.LspNew = true
        }
    case "window/showMessage":
        if t, ok := utils.JInt(p["type"]); ok && t <= 2 {
            if m, ok := utils.JStr(p["message"]); ok {
                lspNote(s.Conf.Name + ": " + m)
            }
        }
    case "textDocument/inactiveRegions":
        u, _ := jGetStr(p, "textDocument", "uri")
        if fd := s.Docs[u]; fd != nil {
            Inactive(s, fd, jArr(p["regions"]))
        }
    }
}

// lspFirstPara is the first paragraph of message s, its lines joined
// with blanks.
func lspFirstPara(s string) string {
    if k := strings.Index(s, "\n\n"); k >= 0 {
        s = s[:k]
    }
    return utils.TrimBoth(strings.ReplaceAll(s, "\n", " "))
}

// Diags is the diagnostics ds for file fd, sorted by line.
func Diags(s *Server, fd *editor.FData, ds utils.JArr) []*editor.LDiag {
    if len(fd.Views) == 0 {
        return nil
    }
    v := fd.Views[0]
    var out []*editor.LDiag
    for _, d := range ds {
        r := JGet(d, "range")
        if r == nil {
            continue
        }
        l := jGetInt(r, "start", "line") + 1
        el := jGetInt(r, "end", "line") + 1
        text, _ := jGetStr(d, "message")
        text = lspFirstPara(text)
        if src, ok := jGetStr(d, "source"); ok {
            text = src + ": " + text
        }
        sev, ok := utils.JInt(JGet(d, "severity"))
        if !ok {
            sev = 1
        }
        if sev < 1 || sev > 4 {
            sev = 1
        }
        c, _ := Col(v, l, jGetInt(r, "start", "character"), s.Enc)
        ec, _ := Col(v, el, jGetInt(r, "end", "character"), s.Enc)
        out = append(out, &editor.LDiag{Line: l, Col: c, Eline: el, Ecol: ec, Sev: sev, Text: text, Raw: d})
    }
    sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
    return out
}
