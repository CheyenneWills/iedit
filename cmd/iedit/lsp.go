// Language servers (LSP): diagnostics, hover, definition, references,
// completion, fixes, rename, formatting and semantic tokens.
//
// SET LSP ON starts a language server for each file one is configured
// for.  A server is configured by a file NAME.json in the lsp directory
// of the configuration search path:
//
//	{
//	  "command": ["clangd"],                  how to run it
//	  "extensions": ["c", "h", "cpp"],        the files it is for
//	  "languageId": {"c": "c", "cpp": "cpp"}, or one name for all
//	  "rootMarkers": [".git"],                what marks a project's top
//	  "initializationOptions": {...},         sent with initialize
//	  "settings": {...}                       sent as its configuration
//	}
//
// One server runs for each configuration and project top; the files
// edited are kept in step with it after every attention (the whole text:
// full synchronization).  Each server has a goroutine that reads its
// messages and hands them to the editor's loop over a channel; everything
// else happens in the editor's own goroutine.
//
//	LSP Next|Prev|Diagnostics|Hover|DEFinition|REFerences|COMPLete|FIX|
//	    REName newname|FORmat [target|BLOCK]|SIGnature|Status|RESTART|
//	    STOP|ON|OFF
//
// Positions are sent as UTF-8 if the server takes that, else UTF-16; tabs
// count as one character.  If $IEDIT_LSP_TRACE names a file, every
// message to and from the servers is added to it.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "bufio"
    "errors"
    "io"
    "net/url"
    "os"
    "os/exec"
    "path/filepath"
    "sort"
    "strconv"
    "strings"
    "syscall"
    "time"
)

const (
    LSP_TIMEOUT = 10000    // milliseconds to wait for an answer
    lspMaxMsg   = 64 << 20 // the largest message from a server that is read
)

// LspConf is a server configuration.
type LspConf struct {
    name     string
    command  []string
    exts     map[string]bool
    langid   interface{} // a string, or an object ext -> id
    roots    []string
    initopts interface{}
    settings interface{}
}

// LspSrv is a running server.
type LspSrv struct {
    conf    *LspConf
    root    string
    cmd     *exec.Cmd
    pid     int
    out     io.WriteCloser
    msgs    chan []byte // message bodies from the reader goroutine
    peek    []byte      // a message taken from msgs, not yet handled
    eof     bool        // msgs has been closed
    errs    *tailBuffer // the end of its standard error
    nextid  int
    initid  int
    state   string // "starting", "ready" or "dead"
    enc     string // "utf-8" or "utf-16"
    caps    JObj
    docs    map[string]*FData
    semreqs map[int]*FData
    occreqs map[int]occReq
}

type occReq struct {
    fd  *FData
    ver int
}

// LDiag is a diagnostic.
type LDiag struct {
    line, col   int
    eline, ecol int
    sev         int
    text        string
    raw         interface{}
}

// SemReq is a semantic tokens request: its id and the text's version.
type SemReq struct {
    id, ver int
}

// lspState is what the language servers' client keeps: SET LSP, the
// servers running, the answers to requests (by server: each numbers its
// requests from 1), the view of the last LSP command (where a server's
// edits go), the completions or fixes being chosen from, the view whose
// messages are the current line's diagnostics, SET SEMANTIC and SET
// OCCURRENCES OFF, and the last error (for the next LSP command to say).
type lspState struct {
    on        bool
    servers   []*LspSrv
    answers   map[lspAnsKey]JObj
    view      *View
    items     JArr
    diagmsgs  *View
    semOff    bool
    occOff    bool
    lastError string
}

var lsp = lspState{answers: map[lspAnsKey]JObj{}}

func lspInit() {
    lsp.servers = nil
    lsp.answers = map[lspAnsKey]JObj{}
    kbd.poll = lspPoll
}

// JSON helpers

func jObj(x interface{}) JObj { o, _ := x.(JObj); return o }

func jArr(x interface{}) JArr { a, _ := x.(JArr); return a }

// jGet is x[k1][k2]... (nil if any is missing).
func jGet(x interface{}, ks ...string) interface{} {
    for _, k := range ks {
        o, ok := x.(JObj)
        if !ok {
            return nil
        }
        x = o[k]
    }
    return x
}

func jGetInt(x interface{}, ks ...string) int {
    n, _ := jInt(jGet(x, ks...))
    return n
}

func jGetStr(x interface{}, ks ...string) (string, bool) {
    return jStr(jGet(x, ks...))
}

// isTrue: is x JSON true?
func isTrue(x interface{}) bool { b, ok := x.(JBool); return ok && bool(b) }

// isFalse: is x JSON false?
func isFalse(x interface{}) bool { b, ok := x.(JBool); return ok && !bool(b) }

// Configurations

// lspConfs is the configurations in the lsp directories of the
// configuration path (the first of a name wins).
func lspConfs() []*LspConf {
    t := map[string]*LspConf{}
    var order []*LspConf
    for _, d0 := range configPath() {
        d := d0 + "/lsp"
        names := dirFiles(d)
        sort.Strings(names)
        for _, f := range names {
            if !strings.HasSuffix(f, ".json") || len(f) <= 5 {
                continue
            }
            name := f[:len(f)-5]
            if t[name] != nil {
                continue
            }
            if c, ok := lspReadConf(name, d+"/"+f); ok {
                t[name] = c
                order = append(order, c)
            }
        }
    }
    return order
}

// lspReadConf is the configuration in file path.
func lspReadConf(name, path string) (*LspConf, bool) {
    data, err := os.ReadFile(path)
    if err != nil {
        return nil, false
    }
    x, ok := jsonDecode(string(data))
    o := jObj(x)
    if !ok || o == nil {
        lspNote("Not a JSON object: " + path)
        return nil, false
    }
    c := &LspConf{name: name, exts: map[string]bool{}}
    switch cmd := o["command"].(type) {
    case JArr:
        for _, a := range cmd {
            s, ok := jStr(a)
            if !ok {
                lspNote("A command word that is not a string in " + path)
                return nil, false
            }
            c.command = append(c.command, s)
        }
    case string:
        c.command = []string{cmd}
    }
    if len(c.command) == 0 {
        lspNote("No command in " + path)
        return nil, false
    }
    for _, e := range jArr(o["extensions"]) {
        if s, ok := jStr(e); ok {
            c.exts[s] = true
        }
    }
    c.langid = o["languageId"]
    if c.langid == nil {
        c.langid = name
    }
    c.roots = []string{".git"}
    if r := jArr(o["rootMarkers"]); r != nil {
        c.roots = nil
        for _, x := range r {
            if s, ok := jStr(x); ok {
                c.roots = append(c.roots, s)
            }
        }
    }
    if o["initializationOptions"] != nil {
        c.initopts = jsonNest(o["initializationOptions"])
    }
    if o["settings"] != nil {
        c.settings = jsonNest(o["settings"])
    }
    return c, true
}

// lspConfFor is the configuration for file name.
func lspConfFor(name string) (*LspConf, bool) {
    ext, ok := fileExt(name)
    if !ok {
        return nil, false
    }
    for _, c := range lspConfs() {
        if c.exts[ext] {
            return c, true
        }
    }
    return nil, false
}

// fileExt is the extension of file name (after its last dot).
func fileExt(name string) (string, bool) {
    b := name[strings.LastIndex(name, "/")+1:]
    j := strings.LastIndex(b, ".")
    if j < 0 {
        return "", false
    }
    return b[j+1:], true
}

// lspNote is a message to show at the next attention.
func lspNote(s string) {
    var v *View
    if curScr >= 1 && curScr <= len(screens) {
        v = screens[curScr-1].view
    } else if len(ring) > 0 {
        v = ring[0]
    }
    if v != nil {
        msgUTF8(v, s) // (what a server or its configuration says: UTF-8)
    }
}

// Servers

// lspServerFor is the server for file view v (starting it if need be).
func lspServerFor(v *View) (*LspSrv, bool) {
    c, ok := lspConfFor(v.fname)
    if !ok {
        return nil, false
    }
    root := lspRoot(lspPath(v.fname), c.roots)
    for _, s := range lsp.servers {
        if s.conf.name == c.name && s.root == root && s.state != "dead" {
            return s, true
        }
    }
    return lspStart(c, root)
}

// lspRoot is the project top for the file at path.
func lspRoot(path string, markers []string) string {
    d := dirOf(path)
    for {
        for _, m := range markers {
            if _, err := os.Stat(d + "/" + m); err == nil {
                return d
            }
        }
        // (to the top: "/", or "." for a relative path)
        up := dirOf(d)
        if d == "" || d == "/" || up == d {
            break
        }
        d = up
    }
    return dirOf(path)
}

// lspPath is the absolute path of file name.
func lspPath(name string) string {
    if p, err := filepath.Abs(name); err == nil {
        return p
    }
    return name
}

func tbl(kv ...interface{}) JObj {
    o := JObj{}
    for i := 0; i+1 < len(kv); i += 2 {
        o[kv[i].(string)] = kv[i+1]
    }
    return o
}

func strArr(s ...string) JArr {
    a := JArr{}
    for _, x := range s {
        a = append(a, x)
    }
    return a
}

// lspStart starts a server for configuration c and project directory
// root, and sends initialize.
func lspStart(c *LspConf, root string) (*LspSrv, bool) {
    prog := c.command[0]
    if !strings.Contains(prog, "/") {
        // (a program that can be run: not a directory, or a file without
        // leave to run it, of the same name earlier in PATH)
        found, err := exec.LookPath(prog)
        if err != nil {
            lspNote("Language server not found: " + prog)
            return nil, false
        }
        prog = found
    }
    cmd := exec.Command(prog, c.command[1:]...)
    cmd.Dir = root
    cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
    // what it writes on its standard error, shown if it ends
    errs := &tailBuffer{}
    cmd.Stderr = errs
    cmd.WaitDelay = time.Second
    in, err1 := cmd.StdinPipe()
    outp, childOut, err2 := os.Pipe()
    if err1 != nil || err2 != nil {
        if err2 == nil {
            outp.Close()
            childOut.Close()
        }
        return nil, false
    }
    cmd.Stdout = childOut
    if err := cmd.Start(); err != nil {
        outp.Close()
        childOut.Close()
        lspNote("Language server not found: " + prog)
        return nil, false
    }
    childOut.Close()
    // (written through a queue: a server that stops reading must not stop
    // the editor -- pipe.go)
    s := &LspSrv{conf: c, root: root, cmd: cmd, pid: cmd.Process.Pid, out: newPipeWriter(in),
        msgs: make(chan []byte, 256), errs: errs, nextid: 1, state: "starting",
        enc: "utf-16", caps: JObj{}, docs: map[string]*FData{}, semreqs: map[int]*FData{},
        occreqs: map[int]occReq{}}
    go func() {
        defer crashGuard()
        defer outp.Close()
        lspReader(outp, s.msgs)
    }()
    lsp.servers = append(lsp.servers, s)

    t := JObj{}
    caps := tbl("general", tbl("positionEncodings", strArr("utf-8", "utf-16")),
        "offsetEncoding", strArr("utf-8", "utf-16"),
        "textDocument", t,
        "workspace", tbl("semanticTokens", tbl("refreshSupport", JBool(true)),
            "applyEdit", JBool(true),
            "workspaceEdit", tbl("documentChanges", JBool(true)),
            "configuration", JBool(true),
            "workspaceFolders", JBool(true)))
    t["synchronization"] = tbl("didSave", JBool(true))
    t["publishDiagnostics"] = tbl("relatedInformation", JBool(true))
    t["hover"] = tbl("contentFormat", strArr("plaintext", "markdown"))
    t["definition"] = JObj{}
    t["references"] = JObj{}
    t["completion"] = tbl("completionItem", tbl("snippetSupport", JBool(false)))
    t["codeAction"] = tbl("codeActionLiteralSupport", tbl("codeActionKind", tbl("valueSet",
        strArr("", "quickfix", "refactor", "refactor.extract", "refactor.inline",
            "refactor.rewrite", "source", "source.organizeImports"))),
        "resolveSupport", tbl("properties", strArr("edit")))
    t["signatureHelp"] = tbl("signatureInformation", tbl(
        "documentationFormat", strArr("plaintext", "markdown"),
        "parameterInformation", tbl("labelOffsetSupport", JBool(true)),
        "activeParameterSupport", JBool(true)))
    t["rename"] = JObj{}
    t["formatting"] = JObj{}
    t["rangeFormatting"] = JObj{}
    t["semanticTokens"] = tbl("requests", tbl("full", JBool(true)),
        "tokenTypes", strArr("namespace", "type", "class", "enum", "interface",
            "struct", "typeParameter", "parameter", "variable",
            "property", "enumMember", "event", "function",
            "method", "macro", "keyword", "modifier", "comment",
            "string", "number", "regexp", "operator", "decorator"),
        "tokenModifiers", strArr("declaration", "definition", "readonly", "static",
            "deprecated", "abstract", "async", "modification",
            "documentation", "defaultLibrary"),
        "formats", strArr("relative"),
        "multilineTokenSupport", JBool(false),
        "overlappingTokenSupport", JBool(false))
    t["documentHighlight"] = JObj{}
    t["inactiveRegionsCapabilities"] = tbl("inactiveRegions", JBool(true))

    params := tbl("processId", os.Getpid(),
        "clientInfo", tbl("name", "iedit"),
        "rootUri", lspURI(root),
        "rootPath", root,
        "workspaceFolders", JArr{tbl("uri", lspURI(root), "name", root)},
        "capabilities", caps)
    if c.initopts != nil {
        params["initializationOptions"] = c.initopts
    }
    s.initid, _ = lspSendRequest(s, "initialize", params)
    return s, true
}

// lspReader reads the messages a server sends, handing each body to the
// editor; the channel is closed at end of file.
func lspReader(r io.Reader, ch chan []byte) {
    defer lspNotify()
    defer close(ch)
    br := bufio.NewReaderSize(r, 65536)
    for {
        n := -1
        for {
            line, err := br.ReadString('\n')
            if err != nil {
                return
            }
            line = strings.TrimRight(line, "\r\n")
            if line == "" {
                break
            }
            // (the name in any case, as a header's is; a length that is not
            // a number leaves the messages unframed: the server is given up)
            if k := strings.IndexByte(line, ':'); k > 0 && strings.EqualFold(line[:k], "Content-Length") {
                x, err := strconv.Atoi(strings.TrimSpace(line[k+1:]))
                if err != nil || x < 0 {
                    return
                }
                n = x
            }
        }
        if n < 0 {
            return
        }
        // (a message larger than any a server sends is passed over: what
        // asked for it is not answered)
        if n > lspMaxMsg {
            if _, err := io.CopyN(io.Discard, br, int64(n)); err != nil {
                return
            }
            continue
        }
        body := make([]byte, n)
        if _, err := io.ReadFull(br, body); err != nil {
            return
        }
        ch <- body
        lspNotify()
    }
}

// lspReap waits for server s's process, sending SIGTERM / SIGKILL if it
// lingers.
func lspReap(s *LspSrv, termFirst bool) {
    if s.cmd == nil {
        return
    }
    if termFirst {
        syscall.Kill(-s.pid, syscall.SIGTERM)
    }
    done := make(chan struct{})
    go func() {
        defer crashGuard()
        s.cmd.Wait()
        close(done)
    }()
    waitKill := func(wait time.Duration, sig syscall.Signal) bool {
        select {
        case <-done:
            return true
        case <-time.After(wait):
            syscall.Kill(-s.pid, sig)
            return false
        }
    }
    if termFirst {
        if !waitKill(2*time.Second, syscall.SIGKILL) {
            <-done
        }
        return
    }
    if !waitKill(time.Second, syscall.SIGTERM) && !waitKill(time.Second, syscall.SIGKILL) {
        <-done
    }
}

// lspClearDocs forgets server s's documents: each file it had open no
// longer has a server, diagnostics or semantic colors from it.
func lspClearDocs(s *LspSrv) {
    clear := func(fd *FData) {
        fd.lsp = nil
        fd.lspOpen = false
        fd.diags = nil
        lspSemClear(fd) // (a request outstanding would stop the next server's)
    }
    for _, fd := range s.docs {
        clear(fd)
    }
    for _, v := range ring {
        if v.fd.lsp == s {
            clear(v.fd)
        }
    }
    for _, sc := range screens {
        if sc.view != nil && sc.view.fd.lsp == s {
            clear(sc.view.fd)
        }
    }
}

func lspRemoveServer(s *LspSrv) {
    for i, x := range lsp.servers {
        if x == s {
            lsp.servers = append(lsp.servers[:i:i], lsp.servers[i+1:]...)
            return
        }
    }
}

// lspStop stops server s: shutdown and exit, then end its process.
func lspStop(s *LspSrv) bool {
    if s == nil {
        return false
    }
    if s.state == "ready" {
        lspRequest(s, "shutdown", nil, 1000)
        if s.state != "dead" {
            lspSendNote(s, "exit", nil)
        }
    }
    if s.state != "dead" {
        s.state = "dead"
        s.out.Close()
        lspReap(s, true)
        // (what its reader still hands over is let go, so the reader ends)
        go func() {
            defer crashGuard()
            for range s.msgs {
            }
        }()
    }
    lspClearDocs(s)
    s.docs = map[string]*FData{}
    lspRemoveServer(s)
    return true
}

// lspShutdown stops every server (when the editor ends).
func lspShutdown() {
    for _, s := range append([]*LspSrv(nil), lsp.servers...) {
        if s.state != "dead" {
            lspStop(s)
        }
    }
}

// Messages

// lspWrite sends JSON-RPC message x to server s (queued, not waited for);
// false if the server is dead.
func lspWrite(s *LspSrv, x JObj) bool {
    if s.state == "dead" {
        return false
    }
    x["jsonrpc"] = "2.0"
    j := jsonEncode(x)
    lspTrace("-> "+s.conf.name, j)
    if _, err := io.WriteString(s.out, "Content-Length: "+itoa(len(j))+"\r\n\r\n"+j); err != nil {
        // a server that has stopped reading is ended (lspDied then says so)
        if errors.Is(err, errNotReading) {
            syscall.Kill(-s.pid, syscall.SIGTERM)
        }
        return false
    }
    return true
}

// lspSendRequest sends request meth with params; returns its id.
func lspSendRequest(s *LspSrv, meth string, params interface{}) (int, bool) {
    id := s.nextid
    s.nextid++
    x := tbl("id", id, "method", meth)
    if params != nil {
        x["params"] = params
    }
    return id, lspWrite(s, x)
}

func lspSendNote(s *LspSrv, meth string, params interface{}) bool {
    x := tbl("method", meth)
    if params != nil {
        x["params"] = params
    }
    return lspWrite(s, x)
}

// lspRequest sends a request and waits (up to ms milliseconds) for its
// answer, dealing with whatever else comes meanwhile.  Returns the
// answer's result (which may be nil), or fails on an error, a timeout or
// PA1.
func lspRequest(s *LspSrv, meth string, params interface{}, ms int) (interface{}, bool) {
    id, ok := lspSendRequest(s, meth, params)
    if !ok {
        lsp.lastError = "the server has ended"
        return nil, false
    }
    if ms <= 0 {
        ms = LSP_TIMEOUT
    }
    t0 := keysMsnow()
    for {
        if r, ok := lsp.answers[lspAnsKey{s, id}]; ok {
            delete(lsp.answers, lspAnsKey{s, id})
            if e := r["error"]; e != nil {
                lsp.lastError = "error"
                if m, ok := jGetStr(e, "message"); ok {
                    lsp.lastError = m
                }
                return nil, false
            }
            return r["result"], true
        }
        if s.state == "dead" {
            return nil, false
        }
        left := int64(ms) - (keysMsnow() - t0)
        if left <= 0 {
            lsp.lastError = "no answer from " + s.conf.name
            return nil, false
        }
        if s.peek != nil || s.eof {
            lspReceive(s)
            continue
        }
        // a message, a key (PA1 stops the wait), or the time running out
        var keys chan byte
        if scr.stty != "" {
            keys = ttyIn
        }
        t := time.NewTimer(time.Duration(left) * time.Millisecond)
        select {
        case b, ok := <-s.msgs:
            if !ok {
                s.eof = true
            } else {
                s.peek = b
            }
            lspReceive(s)
        case b, ok := <-keys:
            ttyGot(b, ok)
            for kbhit() {
                k := readkeyTty()
                if isPa1Key(k) {
                    t.Stop()
                    lsp.lastError = "interrupted"
                    return nil, false
                }
                kbd.typeahead = append(kbd.typeahead, k)
            }
        case <-t.C:
        case r := <-exitAsked:
            t.Stop()
            emergencyExit(r.why, r.stack)
        }
        t.Stop()
    }
}

// lspReady: is there something from server s?
func lspReady(s *LspSrv) bool {
    if s.peek != nil || s.eof {
        return true
    }
    select {
    case b, ok := <-s.msgs:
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
func lspReceive(s *LspSrv) bool {
    if s.peek == nil {
        if s.eof {
            lspDied(s)
        }
        return false
    }
    body := string(s.peek)
    s.peek = nil
    lspTrace("<- "+s.conf.name, body)
    xv, ok := jsonDecode(body)
    x := jObj(xv)
    if !ok || x == nil {
        return true
    }
    idv, hasID := x["id"]
    id, isInt := jInt(idv)
    if x["method"] != nil {
        if hasID && idv != nil {
            lspServerRequest(s, x)
        } else {
            lspNotification(s, x)
        }
    } else if isInt && id == s.initid {
        lspInitialized(s, x)
    } else if fd, ok := s.semreqs[id]; isInt && ok {
        delete(s.semreqs, id)
        lspSemResult(s, fd, x)
    } else if o, ok := s.occreqs[id]; isInt && ok {
        delete(s.occreqs, id)
        lspOccResult(s, o.fd, o.ver, x)
    } else if isInt {
        lsp.answers[lspAnsKey{s, id}] = x
    }
    return true
}

// lspAnsKey is an answer's server and request number.
type lspAnsKey struct {
    s   *LspSrv
    id  int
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

// lspDied: server s has ended: say so, with the end of its error output.
func lspDied(s *LspSrv) {
    if s.state == "dead" {
        return
    }
    s.state = "dead"
    s.out.Close()
    lspReap(s, false)
    lspNote("Language server " + s.conf.name + " ended")
    if s.errs != nil {
        for _, m := range s.errs.lines() {
            if m != "" {
                lspNote(m)
            }
        }
    }
    lspClearDocs(s)
    s.docs = map[string]*FData{}
}

// lspInitialized: the answer to initialize.
func lspInitialized(s *LspSrv, x JObj) {
    if e := x["error"]; e != nil {
        m, ok := jGetStr(e, "message")
        if !ok {
            m = "initialize"
        }
        lspNote("Language server " + s.conf.name + " failed: " + m)
        lspStop(s)
        return
    }
    s.caps = jObj(jGet(x, "result", "capabilities"))
    if s.caps == nil {
        s.caps = JObj{}
    }
    e, ok := jStr(s.caps["positionEncoding"])
    if !ok {
        e, _ = jStr(s.caps["offsetEncoding"])
    }
    if e == "utf-8" {
        s.enc = "utf-8"
    } else {
        s.enc = "utf-16"
    }
    s.state = "ready"
    lspSendNote(s, "initialized", JObj{})
    if s.conf.settings != nil {
        lspSendNote(s, "workspace/didChangeConfiguration", tbl("settings", s.conf.settings))
    }
}

// lspServerRequest answers a request from server s.
func lspServerRequest(s *LspSrv, x JObj) {
    r := tbl("id", x["id"])
    meth, _ := jStr(x["method"])
    switch meth {
    case "workspace/configuration":
        res := JArr{}
        for _, it := range jArr(jGet(x, "params", "items")) {
            var v interface{} = s.conf.settings
            if sec, ok := jGetStr(it, "section"); ok && s.conf.settings != nil {
                if g, ok := jsonGet(s.conf.settings, sec); ok {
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
        for _, fd := range s.docs {
            lspSemAsk(s, fd)
        }
    case "workspace/applyEdit":
        // (an active view of the last LSP command: a dropped sibling view
        // would take edits and messages unseen)
        v := lsp.view
        if v != nil && !inRing(v) && !viewShownElsewhere(v, 0) {
            var alt *View
            for _, w := range ring {
                if w.fd == v.fd {
                    alt = w
                    break
                }
            }
            v = alt
        }
        if v == nil && len(ring) > 0 {
            v = ring[0]
        }
        applied := false
        if e := jGet(x, "params", "edit"); e != nil && v != nil {
            _, _, applied = lspApplyWsedit(v, s, jObj(e))
        }
        r["result"] = tbl("applied", JBool(applied))
    case "workspace/workspaceFolders":
        r["result"] = JArr{tbl("uri", lspURI(s.root), "name", s.root)}
    default:
        r["error"] = tbl("code", -32601, "message", "not supported: "+meth)
    }
    lspWrite(s, r)
}

// lspNotification handles a notification from server s.
func lspNotification(s *LspSrv, x JObj) {
    p := jObj(x["params"])
    if p == nil {
        return
    }
    meth, _ := jStr(x["method"])
    switch meth {
    case "textDocument/publishDiagnostics":
        u, _ := jStr(p["uri"])
        if fd := s.docs[u]; fd != nil {
            fd.diags = lspDiags(s, fd, jArr(p["diagnostics"]))
            fd.lspNew = true
        }
    case "window/showMessage":
        if t, ok := jInt(p["type"]); ok && t <= 2 {
            if m, ok := jStr(p["message"]); ok {
                lspNote(s.conf.name + ": " + m)
            }
        }
    case "textDocument/inactiveRegions":
        u, _ := jGetStr(p, "textDocument", "uri")
        if fd := s.docs[u]; fd != nil {
            lspInactive(s, fd, jArr(p["regions"]))
        }
    }
}

// lspFirstPara is the first paragraph of message s, its lines joined
// with blanks.
func lspFirstPara(s string) string {
    if k := strings.Index(s, "\n\n"); k >= 0 {
        s = s[:k]
    }
    return trimBoth(strings.ReplaceAll(s, "\n", " "))
}

// lspDiags is the diagnostics ds for file fd, sorted by line.
func lspDiags(s *LspSrv, fd *FData, ds JArr) []*LDiag {
    v := fd.views[0]
    var out []*LDiag
    for _, d := range ds {
        r := jGet(d, "range")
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
        sev, ok := jInt(jGet(d, "severity"))
        if !ok {
            sev = 1
        }
        if sev < 1 || sev > 4 {
            sev = 1
        }
        c, _ := lspCol(v, l, jGetInt(r, "start", "character"), s.enc)
        ec, _ := lspCol(v, el, jGetInt(r, "end", "character"), s.enc)
        out = append(out, &LDiag{l, c, el, ec, sev, text, d})
    }
    sort.SliceStable(out, func(i, j int) bool { return out[i].line < out[j].line })
    return out
}

// Keeping files in step

// lspService is called before every screen is shown: read what the
// servers have sent; with SET LSP ON, give each file in the ring a server
// and keep it in step; close the files that have left the ring.
func lspService() {
    for _, s := range lsp.servers {
        for s.state != "dead" && lspReady(s) {
            if !lspReceive(s) {
                break
            }
        }
    }
    inring := map[*FData]bool{}
    for _, v := range ring {
        inring[v.fd] = true
    }
    if lsp.on {
        for _, v := range ring {
            lspSync(v)
        }
    }
    for _, s := range lsp.servers {
        for uri, fd := range s.docs {
            if !inring[fd] {
                lspClose(s, fd, uri)
                delete(s.docs, uri)
            }
        }
    }
}

// lspSync keeps the file of view v in step with its server.
func lspSync(v *View) {
    fd := v.fd
    if fd.memory {
        return
    }
    if fd.lsp != nil && fd.lsp.state == "dead" {
        lspClearDocs(fd.lsp)
    }
    if fd.lsp == nil {
        if fd.lspTried {
            return
        }
        fd.lspTried = true
        s, ok := lspServerFor(v)
        if !ok {
            return
        }
        fd.lsp = s
        fd.lspURI = lspURI(lspPath(v.fname))
        fd.diags = nil
    }
    s := fd.lsp
    if s.state != "ready" {
        return
    }
    if !fd.lspOpen {
        s.docs[fd.lspURI] = fd
        ext, _ := fileExt(v.fname)
        var lang interface{} = s.conf.langid
        if o, ok := s.conf.langid.(JObj); ok {
            if l, ok := jStr(o[ext]); ok {
                lang = l
            } else {
                lang = s.conf.name
            }
        }
        fd.lspVer = 1
        lspSendNote(s, "textDocument/didOpen", tbl("textDocument", tbl(
            "uri", fd.lspURI, "languageId", lang, "version", 1, "text", lspText(v))))
        if lspSyncKind(s) == 2 {
            lspSnapshot(v)
        }
        fd.lspOpen = true
        fd.lspDirty = false
        lspSemAsk(s, fd)
        return
    }
    if fd.lspDirty {
        fd.lspDirty = false
        if lspSyncKind(s) == 0 {
            return // (a server that takes no changes: none sent)
        }
        // (nothing differs -- a change undone, say: nothing to send)
        changes, ok := lspChanges(s, v)
        if !ok {
            return
        }
        fd.lspVer++
        lspSendNote(s, "textDocument/didChange", tbl(
            "textDocument", tbl("uri", fd.lspURI, "version", fd.lspVer),
            "contentChanges", changes))
        lspSemAsk(s, fd)
        fd.occs = nil
        fd.occAt = nil
    }
}

// lspChanges is the contentChanges that bring server s's copy of view
// v's file up to date: if the server takes changes in parts, the lines
// that differ from what it was last sent, as one change in place of those
// lines (whole lines, so every position is at a line's start: no UTF-16
// counting); else the whole text.  Comparing, rather than recording each
// edit, means no way of changing the file can be missed.  ok is false if
// nothing differs.
func lspChanges(s *LspSrv, v *View) (JArr, bool) {
    fd := v.fd
    old := fd.lspSnap
    if lspSyncKind(s) == 2 && old != nil && fd.lspSnapCodec == v.codec &&
        fd.lspSnapTabsin == v.fd.tabsin {
        n := min(len(old), v.nl())
        // the lines the same at the top, then at the bottom
        a := 0
        for a < n && old[a] == v.lt(a+1) {
            a++
        }
        b := 0
        for b < n-a && old[len(old)-1-b] == v.lt(v.nl()-b) {
            b++
        }
        if a == len(old) && a == v.nl() {
            return nil, false
        }
        var text strings.Builder
        mid := make([]string, 0, v.nl()-b-a)
        for k := a + 1; k <= v.nl()-b; k++ {
            mid = append(mid, v.lt(k))
            text.WriteString(toUTF8(v, v.lt(k)) + "\n")
        }
        c := tbl("range", tbl("start", tbl("line", a, "character", 0),
            "end", tbl("line", len(old)-b, "character", 0)),
            "text", text.String())
        snap := make([]string, 0, a+len(mid)+b)
        snap = append(snap, old[:a]...)
        snap = append(snap, mid...)
        snap = append(snap, old[len(old)-b:]...)
        fd.lspSnap = snap
        return JArr{c}, true
    }
    if lspSyncKind(s) == 2 {
        lspSnapshot(v)
    }
    return JArr{tbl("text", lspText(v))}, true
}

// lspSnapshot notes view v's file as its server now has it.
func lspSnapshot(v *View) {
    snap := make([]string, v.nl())
    for l := 1; l <= v.nl(); l++ {
        snap[l-1] = v.lt(l)
    }
    v.fd.lspSnap = snap
    v.fd.lspSnapCodec = v.codec
    v.fd.lspSnapTabsin = v.fd.tabsin
}

// lspSyncKind is how server s takes changes: 2 a part at a time, 1 the
// whole text, 0 not at all (its textDocumentSync capability, a number or
// an object).
func lspSyncKind(s *LspSrv) int {
    t := s.caps["textDocumentSync"]
    if o := jObj(t); o != nil {
        t = o["change"]
    }
    if n, ok := jInt(t); ok {
        return n
    }
    return 1
}

// lspClose: the file has left the ring.
func lspClose(s *LspSrv, fd *FData, uri string) {
    lspSendNote(s, "textDocument/didClose", tbl("textDocument", tbl("uri", uri)))
    fd.lspSnap = nil
    fd.lsp = nil
    fd.lspOpen = false
    fd.lspTried = false
    fd.diags = nil
    lspSemClear(fd)
}

// Semantic tokens

// lspSemAsk asks server s for file fd's semantic tokens.
func lspSemAsk(s *LspSrv, fd *FData) {
    if lsp.semOff || s.state != "ready" || !fd.lspOpen {
        return
    }
    p := jObj(s.caps["semanticTokensProvider"])
    if p == nil || p["full"] == nil || isFalse(p["full"]) {
        return
    }
    if fd.semReq != nil {
        fd.semWant = true
        return
    }
    fd.semWant = false
    id, ok := lspSendRequest(s, "textDocument/semanticTokens/full", tbl("textDocument", tbl("uri", fd.lspURI)))
    if !ok {
        return
    }
    fd.semReq = &SemReq{id, fd.lspVer}
    s.semreqs[id] = fd
}

// lspSemResult: server s's answer x with file fd's semantic tokens.
func lspSemResult(s *LspSrv, fd *FData, x JObj) {
    ver := -1
    if fd.semReq != nil {
        ver = fd.semReq.ver
    }
    fd.semReq = nil
    data := jArr(jGet(x, "result", "data"))
    leg := jObj(jGet(s.caps, "semanticTokensProvider", "legend"))
    if !fd.lspDirty && ver == fd.lspVer && x["error"] == nil && data != nil && leg != nil {
        types := jArr(leg["tokenTypes"])
        mods := jArr(leg["tokenModifiers"])
        v := fd.views[0]
        for _, r := range v.fd.lines {
            r.sem = nil
        }
        l, ch := 1, 0
        num := func(i int) int { n, _ := jInt(data[i]); return n }
        for i := 0; i+4 < len(data); i += 5 {
            if num(i) > 0 {
                l += num(i)
                ch = num(i + 1)
            } else {
                ch += num(i + 1)
            }
            if l < 1 || l > v.nl() {
                break
            }
            r := v.ln(l)
            t := ""
            if k := num(i + 3); k >= 0 && k < len(types) {
                t, _ = jStr(types[k])
            }
            cls, ok := lspSemClass(t, num(i+4), mods)
            if !ok {
                continue
            }
            c1 := lspSemCol(v, l, ch, s.enc)
            c2 := lspSemCol(v, l, ch+num(i+2), s.enc)
            if c2 > c1 {
                r.sem = append(r.sem, Run{c1, c2 - c1, cls})
            }
        }
        fd.lspNew = true
    }
    if fd.semWant {
        lspSemAsk(s, fd)
    }
}

// lspSemCol is the column of character offset ch on line l.
func lspSemCol(v *View, l, ch int, enc string) int {
    if !hasAny(csHigh, v.lt(l)) {
        return ch + 1
    }
    c, _ := lspCol(v, l, ch, enc)
    return c
}

// lspSemClass is the class for a semantic token of type t with modifier
// bits, or fails for those the grammar colors.
func lspSemClass(t string, bits int, mods JArr) (string, bool) {
    switch t {
    case "":
        return "", false
    case "parameter":
        return "PARAM", true
    case "function", "method":
        for k, m := range mods {
            if s, _ := jStr(m); (s == "declaration" || s == "definition") && bits&(1<<uint(k)) != 0 {
                return "FUNCTION", true
            }
        }
        return "CALL", true
    case "type", "class", "struct", "enum", "interface", "typeParameter":
        return "TYPE", true
    case "keyword", "modifier", "comment", "string", "number", "regexp", "operator":
        return "", false
    }
    return upper(t), true
}

// lspSemClear forgets file fd's semantic tokens, inactive lines and
// occurrences.
func lspSemClear(fd *FData) {
    for _, r := range fd.lines {
        r.sem = nil
        r.inact = false
    }
    fd.semReq = nil
    fd.semWant = false
    fd.occs = nil
    fd.occAt = nil
}

// lspInactive: server s says which parts of file fd #if leaves out.
func lspInactive(s *LspSrv, fd *FData, regions JArr) {
    if fd.lspDirty {
        return
    }
    v := fd.views[0]
    for _, r := range fd.lines {
        r.inact = false
    }
    for _, r := range regions {
        if jGet(r, "start", "line") == nil || jGet(r, "end", "line") == nil {
            continue
        }
        l1 := jGetInt(r, "start", "line") + 1
        l2 := jGetInt(r, "end", "line") + 1
        if jGetInt(r, "end", "character") == 0 && l2 > l1 {
            l2--
        }
        for k := l1; k <= l2; k++ {
            if k >= 1 && k <= v.nl() {
                v.ln(k).inact = true
            }
        }
    }
    fd.lspNew = true
}

// Occurrences

// lspOccAsk: typing has paused at line l, column c of view v's file: ask
// the server where else the name there is.
func lspOccAsk(v *View, l, c int) {
    fd := v.fd
    if lsp.occOff || !fd.lspOpen || fd.lspDirty || fd.lsp == nil {
        return
    }
    s := fd.lsp
    if s.state != "ready" || s.caps["documentHighlightProvider"] == nil || isFalse(s.caps["documentHighlightProvider"]) {
        return
    }
    for _, f := range scr.fields {
        if f.mdt {
            return
        }
    }
    if fd.occAt != nil && fd.occAt[0] == l && fd.occAt[1] == c {
        return
    }
    fd.occAt = []int{l, c}
    id, ok := lspSendRequest(s, "textDocument/documentHighlight", tbl(
        "textDocument", tbl("uri", fd.lspURI), "position", lspPos(v, l, c, s.enc)))
    if !ok {
        return
    }
    s.occreqs[id] = occReq{fd, fd.lspVer}
}

// lspOccResult: server s's answer: where the name is in file fd.
func lspOccResult(s *LspSrv, fd *FData, ver int, x JObj) {
    if fd.lspDirty || ver != fd.lspVer || x["error"] != nil {
        return
    }
    v := fd.views[0]
    fd.occs = [][4]int{}
    for _, h := range jArr(x["result"]) {
        if jGet(h, "range", "start", "line") == nil || jGet(h, "range", "end", "line") == nil {
            continue
        }
        l := jGetInt(h, "range", "start", "line") + 1
        el := jGetInt(h, "range", "end", "line") + 1
        c, ok := lspCol(v, l, jGetInt(h, "range", "start", "character"), s.enc)
        if !ok {
            continue
        }
        var ec int
        if el == l {
            ec, _ = lspCol(v, l, jGetInt(h, "range", "end", "character"), s.enc)
        } else {
            ec = len(v.lt(l)) + 1
        }
        k, ok := jInt(jGet(h, "kind"))
        if !ok {
            k = 1
        }
        fd.occs = append(fd.occs, [4]int{l, c, ec, k})
    }
    fd.lspNew = true
}

// lspOccRuns is color runs for the occurrences on the part of line l a
// field shows.
func lspOccRuns(v *View, l, col, ln int) []Run {
    if lsp.occOff {
        return nil
    }
    var out []Run
    for _, o := range v.fd.occs {
        if o[0] != l {
            continue
        }
        a := imax(o[1], col)
        b := imin(o[2], col+ln)
        if a >= b {
            continue
        }
        area := "OCCURRENCE"
        if o[3] == 3 {
            area = "OCCWRITE"
        }
        oc := colorsOf(v)[area]
        if oc == nil {
            oc = color("DEFAULT", "NONE", false)
        }
        if oc.name != "DEFAULT" {
            out = append(out, Run{a - col + 1, b - a, areaAttr(v, area, false)})
            continue
        }
        c := colorsOf(v)[lineArea(v, l)]
        if c == nil {
            c = color("DEFAULT", "NONE", false)
        }
        c = c.copy()
        c.bg = oc.bg
        if oc.ext != "NONE" {
            c.ext = oc.ext
        }
        out = append(out, Run{a - col + 1, b - a, colorAttr(c, false)})
        for _, r := range synFieldRuns(v, l, a, b-a, area) {
            out = append(out, Run{r.off + a - col, r.n, r.attr})
        }
    }
    return out
}

// setOccurrences: SET OCCURRENCES ON|OFF -- whether a language server's
// other occurrences of the symbol at the cursor are shown.
func setOccurrences(v *View, s string) (string, bool) {
    return setOnoffDo(v, s, func(on bool) {
        lsp.occOff = !on
        if !on {
            for _, x := range ring {
                x.fd.occs = nil
                x.fd.occAt = nil
            }
        }
    })
}

func qOccurrences(v *View, a string) (*QRes, bool) {
    return qr("OCCURRENCES", onOff(!lsp.occOff))
}

// setSemantic: SET SEMANTIC ON|OFF -- whether a language server's semantic
// colors are shown over the grammar's.
func setSemantic(v *View, s string) (string, bool) {
    return setOnoffDo(v, s, func(on bool) {
        lsp.semOff = !on
        if on {
            for _, x := range lsp.servers {
                for _, fd := range x.docs {
                    lspSemAsk(x, fd)
                }
            }
        }
    })
}

func qSemantic(v *View, a string) (*QRes, bool) {
    return qr("SEMANTIC", onOff(!lsp.semOff))
}

// lspSaved: the file of view v has been saved.
func lspSaved(v *View) {
    if !v.fd.lspOpen {
        return
    }
    lspSync(v)
    if v.fd.lsp != nil {
        lspSendNote(v.fd.lsp, "textDocument/didSave", tbl("textDocument", tbl("uri", v.fd.lspURI)))
    }
}

// lspText is the text of view v's file as the server is to have it.
func lspText(v *View) string {
    var b strings.Builder
    for l := 1; l <= v.nl(); l++ {
        b.WriteString(toUTF8(v, v.lt(l)) + "\n")
    }
    return b.String()
}

// lspURI is the file: URI of absolute path p.
func lspURI(p string) string {
    return (&url.URL{Scheme: "file", Path: p}).String()
}

// uriPath is the path of a file: URI.
func uriPath(u string) (string, bool) {
    x, err := url.Parse(u)
    if err != nil || x.Scheme != "file" || (x.Host != "" && x.Host != "localhost") {
        return "", false
    }
    return x.Path, true
}

// Positions

// lspUnits is how many units character c of view v's file takes in enc.
func lspUnits(v *View, c byte, enc string) int {
    if c < 128 {
        return 1
    }
    var u string
    switch v.codec.kind {
    case "UTF8":
        if x, ok := v.codec.dec[c]; ok {
            u = x
        } else {
            u = string([]byte{c})
        }
    case "LATIN1":
        u = utf8Encode(int(c))
    default:
        u = string([]byte{c})
    }
    if enc == "utf-8" {
        return len(u)
    }
    if cp, _ := utf8Codepoint(u); cp > 0xFFFF {
        return 2
    }
    return 1
}

// lspChar is the character offset (LSP) of column col of line l.
func lspChar(v *View, l, col int, enc string) int {
    text := ""
    if l >= 1 && l <= v.nl() {
        text = v.lt(l)
    }
    n := 0
    for i := 0; i < imin(col-1, len(text)); i++ {
        c := text[i]
        if c == 0xFF && v.fd.tabsin != 0 {
            continue
        }
        n += lspUnits(v, c, enc)
    }
    if len(text) < col-1 {
        n += col - 1 - len(text)
    }
    return n
}

// lspCol is the column of character offset ch (LSP) on line l.
func lspCol(v *View, l, ch int, enc string) (int, bool) {
    if l < 1 || l > v.nl() {
        return 0, false
    }
    text := v.lt(l)
    n := 0
    for col := 1; col <= len(text); col++ {
        c := text[col-1]
        if c == 0xFF && v.fd.tabsin != 0 {
            continue
        }
        if n >= ch {
            return col, true
        }
        n += lspUnits(v, c, enc)
    }
    return len(text) + 1 + imax(0, ch-n), true
}

// lspPos is the LSP position of line l, column c.
func lspPos(v *View, l, c int, enc string) JObj {
    return tbl("line", l-1, "character", lspChar(v, l, c, enc))
}

// The keyboard wait

// lspPoll: has a server sent something, with nothing typed on the
// screen, so it can be shown now?
func lspPoll() bool {
    if len(lsp.servers) == 0 {
        return false
    }
    for _, f := range scr.fields {
        if f.mdt {
            return false
        }
    }
    for _, s := range lsp.servers {
        if s.state != "dead" && lspReady(s) {
            return true
        }
    }
    return false
}

// The screen

// lspLineDiag is the worst diagnostic on line l of view v's file.
func lspLineDiag(v *View, l int) *LDiag {
    var best *LDiag
    for _, d := range v.fd.diags {
        if d.line <= l && l <= d.eline && (best == nil || d.sev < best.sev) {
            best = d
        }
    }
    return best
}

// lspMark is the mark beside line l for its worst diagnostic -- E, W, I
// or H (error, warning, information, hint) -- and its color area; false
// if it has none.
func lspMark(v *View, l int) (string, string, bool) {
    d := lspLineDiag(v, l)
    if d == nil {
        return "", "", false
    }
    return "EWIH"[d.sev-1 : d.sev], lspArea(d.sev), true
}

// qDiagnostics: QUERY DIAGnostics [line|*] -- a language server's
// diagnostics on the current line, line n, or (*) every line: for each,
// "line col S text", S being E, W, I or H as the mark beside the line.
// EXTRACT /DIAGNOSTICS/ gives diagnostics.0 (how many), then each.
func qDiagnostics(v *View, a string) (*QRes, bool) {
    a = trimBoth(a)
    lo, hi := v.cur, v.cur
    switch {
    case a == "*":
        lo, hi = 1, v.nl()
    case a != "":
        n, ok := number(a)
        if !ok || n < 1 || n > v.nl() {
            emsg(v, "Invalid operand: "+a)
            return nil, false
        }
        lo, hi = n, n
    }
    var l []string
    for _, d := range v.fd.diags {
        if d.eline < lo || d.line > hi || d.sev < 1 || d.sev > 4 {
            continue
        }
        text := strings.Join(strings.Fields(d.text), " ")
        l = append(l, itoa(d.line)+" "+itoa(d.col)+" "+"EWIH"[d.sev-1:d.sev]+" "+text)
    }
    return qrLines("DIAGNOSTICS", l)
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

// lspRuns is color runs for the diagnostics on the part of line l a
// field shows.
func lspRuns(v *View, l, col, ln int) []Run {
    var out []Run
    for _, d := range v.fd.diags {
        if !(d.line <= l && l <= d.eline) {
            continue
        }
        a, b := 1, col+ln
        if l == d.line {
            a = d.col
        }
        if l == d.eline {
            b = d.ecol
        }
        if a == b {
            b++
        }
        a = imax(a, col)
        b = imin(b, col+ln)
        if a < b {
            out = append(out, Run{a - col + 1, b - a, areaAttr(v, lspArea(d.sev), false)})
        }
    }
    return out
}

// lspLineMsgs: with no other messages, the diagnostics of the current
// line go in the message area.
func lspLineMsgs(v *View) {
    if len(v.msgs) > 0 || v.fd.diags == nil {
        return
    }
    for _, d := range v.fd.diags {
        if d.line <= v.cur && v.cur <= d.eline {
            lspMsg(v, "EWIH"[d.sev-1:d.sev]+" "+d.text)
            lsp.diagmsgs = v
        }
    }
}

// lspMsg is a message from a server (UTF-8) in view v.
func lspMsg(v *View, s string) {
    msgUTF8(v, s)
}

// SET LSP, QUERY LSP and the LSP command

// setLsp: SET LSP ON|OFF -- language servers used (started as a file
// needs one), or stopped.
func setLsp(v *View, s string) (string, bool) {
    return setOnoffDo(v, s, func(on bool) {
        lsp.on = on
        if on {
            for _, x := range ring {
                x.fd.lspTried = false
            }
            return
        }
        for _, x := range append([]*LspSrv(nil), lsp.servers...) {
            if x.state != "dead" {
                lspStop(x)
            }
        }
    })
}

func qLsp(v *View, a string) (*QRes, bool) {
    s := v.fd.lsp
    if s != nil {
        return qr("LSP", onOff(lsp.on), s.conf.name+" ("+s.state+")")
    }
    return qr("LSP", onOff(lsp.on), "(no server for this file)")
}

// cmdLsp: LSP subcommand ...
func cmdLsp(v *View, s string) (string, bool) {
    w := wordList(s)
    a := "STATUS"
    if len(w) > 0 {
        a = upper(w[0])
        w = w[1:]
    }
    if a == "ON" || a == "OFF" {
        return setLsp(v, s)
    }
    if abbrev(a, "STATUS", 1) {
        return lspStatus(v)
    }
    if abbrev(a, "NEXT", 1) {
        return lspGotoDiag(v, 1)
    }
    if abbrev(a, "PREV", 1) || abbrev(a, "PREVIOUS", 1) {
        return lspGotoDiag(v, -1)
    }
    if abbrev(a, "DIAGNOSTICS", 1) {
        return lspListDiags(v)
    }
    srv := v.fd.lsp
    if abbrev(a, "RESTART", 7) {
        // (every file the server had is given one again, not only this)
        var fds []*FData
        if srv != nil {
            seen := map[*FData]bool{}
            add := func(fd *FData) {
                if !seen[fd] {
                    seen[fd] = true
                    fds = append(fds, fd)
                }
            }
            for _, fd := range srv.docs {
                add(fd)
            }
            for _, w := range ring {
                if w.fd.lsp == srv {
                    add(w.fd)
                }
            }
        }
        lspStop(srv)
        for _, fd := range fds {
            fd.lspTried = false
        }
        v.fd.lspTried = false
        if !lsp.on {
            return emsg(v, "LSP is OFF")
        }
        lspSync(v)
        return succeed()
    }
    if abbrev(a, "STOP", 4) {
        if !lspStop(srv) {
            return emsg(v, "No language server for this file")
        }
        v.fd.lspTried = true
        return succeed()
    }
    if srv != nil && srv.state != "ready" {
        if srv.state == "dead" {
            lspClearDocs(srv)
            lspStop(srv)
            srv = nil
        } else {
            return emsg(v, "The language server is starting")
        }
    }
    if srv == nil {
        return emsg(v, "No language server for this file")
    }
    lsp.view = v
    switch {
    case abbrev(a, "COMPLETE", 5):
        return lspComplete(v)
    case abbrev(a, "FIX", 3):
        return lspFix(v)
    case abbrev(a, "RENAME", 3):
        if len(w) == 0 {
            return missingOperand(v)
        }
        if len(w) > 1 {
            return badOperand(v, w[1])
        }
        return lspRename(v, w[0])
    case abbrev(a, "FORMAT", 3):
        sc := scan(s)
        sc.Blanks()
        sc.Many(csLetters)
        return lspFormat(v, sc.TabEnd())
    case abbrev(a, "SIGNATURE", 3):
        return lspSignature(v, nil, false)
    case abbrev(a, "HOVER", 1):
        return lspHover(v)
    case abbrev(a, "DEFINITION", 3):
        return lspDefinition(v)
    case abbrev(a, "REFERENCES", 3):
        return lspReferences(v)
    }
    return badOperand(v, s)
}

func lspStatus(v *View) (string, bool) {
    msg(v, "LSP "+onOff(lsp.on))
    for _, s := range lsp.servers {
        if s.state != "dead" {
            msgUTF8(v, s.conf.name+" "+s.state+" in "+s.root+" ("+itoa(len(s.docs))+" file(s), "+s.enc+")")
        }
    }
    return succeed()
}

// lspGotoDiag: LSP NEXT (dir 1) and PREV (-1).
func lspGotoDiag(v *View, dir int) (string, bool) {
    lo, hi := firstl(v), lastl(v)
    var best *LDiag
    for _, d := range v.fd.diags {
        if d.line < lo || d.line > hi || !inScope(v, d.line) {
            continue
        }
        if (dir > 0 && d.line > v.cur) || (dir < 0 && d.line < v.cur) {
            if best == nil || (dir > 0 && d.line < best.line) || (dir < 0 && d.line > best.line) {
                best = d
            }
        }
    }
    if best == nil {
        return emsg(v, "No more diagnostics")
    }
    return lspMoveto(v, best.line, best.col)
}

// lspMoveto makes line l current and column c the column pointer.
func lspMoveto(v *View, l, c int) (string, bool) {
    v.cur = l
    v.colptr = c
    showSpan(v, c, 1)
    if v.bykey && v.aidpos != nil {
        v.cursor = dataCursor(v, l, c)
    }
    return succeed()
}

// lspListDiags: LSP DIAGNOSTICS.
func lspListDiags(v *View) (string, bool) {
    if len(v.fd.diags) == 0 {
        msg(v, "No diagnostics")
        return succeed()
    }
    for _, d := range v.fd.diags {
        lspMsg(v, itoa(d.line)+":"+itoa(d.col)+" "+"EWIH"[d.sev-1:d.sev]+" "+d.text)
    }
    return succeed()
}

// lspHere is the params of a request about the text at the cursor.
func lspHere(v *View) (JObj, bool) {
    lspSync(v)
    l, c := v.cur, v.colptr
    if v.aidpos != nil {
        l = v.aidpos[0]
        if v.aidpos[1] != 0 {
            c = v.aidpos[1]
        }
    }
    if !(1 <= l && l <= v.nl()) || v.fd.lsp == nil {
        return nil, false
    }
    return tbl("textDocument", tbl("uri", v.fd.lspURI), "position", lspPos(v, l, c, v.fd.lsp.enc)), true
}

// lspHover: LSP HOVER.
func lspHover(v *View) (string, bool) {
    p, ok := lspHere(v)
    if !ok {
        return emsg(v, "The cursor is not on a line")
    }
    r, ok := lspRequest(v.fd.lsp, "textDocument/hover", p, 0)
    if !ok {
        return emsgUTF8(v, "LSP: "+lsp.lastError)
    }
    if r == nil {
        msg(v, "Nothing to show")
        return succeed()
    }
    s := ""
    switch c := jGet(r, "contents").(type) {
    case string:
        s = c
    case JObj:
        s, _ = jStr(c["value"])
    case JArr:
        s = lspJoin(c)
    }
    for _, line := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
        if s == "" || strings.HasPrefix(line, "```") {
            continue
        }
        lspMsg(v, line)
    }
    return succeed()
}

// lspJoin is MarkedString[] as text.
func lspJoin(l JArr) string {
    var parts []string
    for _, x := range l {
        if o, ok := x.(JObj); ok {
            s, _ := jStr(o["value"])
            parts = append(parts, s)
        } else {
            s, _ := jStr(x)
            parts = append(parts, s)
        }
    }
    return strings.Join(parts, "\n")
}

// lspDefinition: LSP DEFINITION.
func lspDefinition(v *View) (string, bool) {
    p, ok := lspHere(v)
    if !ok {
        return emsg(v, "The cursor is not on a line")
    }
    r, ok := lspRequest(v.fd.lsp, "textDocument/definition", p, 0)
    if !ok {
        return emsgUTF8(v, "LSP: "+lsp.lastError)
    }
    loc := r
    if a, ok := r.(JArr); ok {
        if len(a) == 0 {
            return emsg(v, "No definition found")
        }
        loc = a[0]
    }
    if jObj(loc) == nil {
        return emsg(v, "No definition found")
    }
    uri, ok := jGetStr(loc, "uri")
    if !ok {
        uri, _ = jGetStr(loc, "targetUri")
    }
    rg := jGet(loc, "targetSelectionRange")
    if rg == nil {
        rg = jGet(loc, "range")
    }
    return lspGoto(v, uri, rg)
}

// lspGoto goes to range rg of the file at uri.
func lspGoto(v *View, uri string, rg interface{}) (string, bool) {
    path, ok := uriPath(uri)
    if !ok {
        return emsgUTF8(v, "Not a file: "+uri)
    }
    enc := v.fd.lsp.enc
    nv := v
    if uri != v.fd.lspURI {
        if _, ok := ieditPath(v, fileidQuote(path)); !ok {
            return failed()
        }
        if ringSwitch != nil {
            nv = ringSwitch
        }
    }
    l := jGetInt(rg, "start", "line") + 1
    if !(1 <= l && l <= nv.nl()) {
        return succeed()
    }
    c, _ := lspCol(nv, l, jGetInt(rg, "start", "character"), enc)
    return lspMoveto(nv, l, c)
}

// lspReferences: LSP REFERENCES.
func lspReferences(v *View) (string, bool) {
    p, ok := lspHere(v)
    if !ok {
        return emsg(v, "The cursor is not on a line")
    }
    p["context"] = tbl("includeDeclaration", JBool(true))
    r, ok := lspRequest(v.fd.lsp, "textDocument/references", p, 0)
    if !ok {
        return emsgUTF8(v, "LSP: "+lsp.lastError)
    }
    locs := jArr(r)
    if len(locs) == 0 {
        msg(v, "No references found")
        return succeed()
    }
    here := dirOf(lspPath(v.fname)) + "/"
    for _, loc := range locs {
        u, _ := jGetStr(loc, "uri")
        path, ok := uriPath(u)
        if !ok {
            continue
        }
        l := jGetInt(loc, "range", "start", "line") + 1
        text := ""
        for _, fv := range ring {
            if lspPath(fv.fname) == path {
                if l >= 1 && l <= fv.nl() {
                    text = ": " + trimCBoth(toUTF8(fv, fv.lt(l)), cs(" \t"))
                } else {
                    text = ""
                }
            }
        }
        shown := path
        if strings.HasPrefix(path, here) {
            shown = path[len(here):]
        }
        lspMsg(v, shown+" "+itoa(l)+text)
    }
    return succeed()
}

// Changing files: TextEdits and WorkspaceEdits

// lspApplyEdits applies the TextEdits in edits to view v's file, from the
// end backwards.  Returns the number of changes.
func lspApplyEdits(v *View, edits JArr, enc string) int {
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
        lspApplyEdit(v, ks[i].e, enc)
    }
    if len(ks) > 0 {
        v.fd.alt++
    }
    return len(ks)
}

// lspApplyEdit applies one TextEdit e to view v's file.
func lspApplyEdit(v *View, e interface{}, enc string) int {
    r := jGet(e, "range")
    n := v.nl()
    a := imin(jGetInt(r, "start", "line")+1, n+1)
    b := imin(jGetInt(r, "end", "line")+1, n+1)
    pre, post := "", ""
    if a <= n {
        t := v.lt(a)
        c, _ := lspCol(v, a, jGetInt(r, "start", "character"), enc)
        // (a character past the line's end is its end, as the protocol
        // has it: a server's 2147483647 is not padded out to)
        pre = sub(t, 1, imin(c, len(t)+1))
    }
    if b <= n {
        t := v.lt(b)
        c, _ := lspCol(v, b, jGetInt(r, "end", "character"), enc)
        post = from(t, imin(c, len(t)+1))
    }
    nw, _ := jGetStr(e, "newText")
    nw = fromUTF8Or(v, nw)
    var parts []string
    for _, p := range strings.Split(pre+nw+post, "\n") {
        parts = append(parts, strings.TrimRight(p, "\r"))
    }
    if b > n && parts[len(parts)-1] == "" {
        parts = parts[:len(parts)-1]
    }
    old := imin(b, n) - a + 1
    for i := 1; i <= imin(old, len(parts)); i++ {
        replaceLine(v, a+i-1, parts[i-1])
    }
    if len(parts) > old {
        insertLines(v, a+old-1, parts[old:], nil)
    } else if len(parts) < old {
        deleteLines(v, a+len(parts), old-len(parts))
    }
    return len(parts) - old
}

// lspApplyWsedit applies WorkspaceEdit we from server s; view v gets the
// messages.  Returns the changes and the files changed.
func lspApplyWsedit(v *View, s *LspSrv, we JObj) (int, int, bool) {
    type per struct {
        uri   string
        edits JArr
    }
    var pers []per
    if dcs := jArr(we["documentChanges"]); we["documentChanges"] != nil {
        for _, dc := range dcs {
            if ed := jArr(jGet(dc, "edits")); jGet(dc, "edits") != nil {
                u, _ := jGetStr(dc, "textDocument", "uri")
                pers = append(pers, per{u, ed})
            } else {
                k, ok := jGetStr(dc, "kind")
                if !ok {
                    k = "?"
                }
                msgUTF8(v, "LSP: a change to files themselves ("+k+") is not done")
            }
        }
    } else if ch := jObj(we["changes"]); ch != nil {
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
        v     *View
        edits JArr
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
        if fv.fd.readonly {
            msgUTF8(v, "LSP: "+fv.fname+" is read-only; the change is not made")
            return 0, 0, false
        }
        fes = append(fes, fe{fv, p.edits})
    }
    n, nf := 0, 0
    for _, p := range fes {
        fv := p.v
        opened := false
        if fv.step == nil {
            beginStep(fv)
            opened = true
        }
        n += lspApplyEdits(fv, p.edits, s.enc)
        nf++
        if opened {
            endStep(fv)
        }
    }
    if nf == 0 && len(pers) > 0 {
        return 0, 0, false
    }
    return n, nf, true
}

// lspViewFor is the view of the file at uri: v's own, one in the ring, or
// the file read into the ring.
func lspViewFor(v *View, uri string) (*View, bool) {
    if uri == v.fd.lspURI && v.fd.lspURI != "" {
        return v, true
    }
    path, ok := uriPath(uri)
    if !ok {
        emsgUTF8(v, "Not a file: "+uri)
        return nil, false
    }
    for _, fv := range ring {
        if !fv.fd.memory && lspPath(fv.fname) == path {
            return fv, true
        }
    }
    sw, sp := ringSwitch, ringSwitchPos
    ringSwitchPos = nil
    here, _ := os.Getwd()
    here += "/"
    name := path
    if strings.HasPrefix(path, here) {
        name = path[len(here):]
    }
    if _, ok := ieditPath(v, fileidQuote(name)); !ok {
        ringSwitch, ringSwitchPos = sw, sp
        return nil, false
    }
    fv := ringSwitch
    if fv == nil {
        ringSwitch, ringSwitchPos = sw, sp
        return nil, false
    }
    ringSwitch, ringSwitchPos = sw, sp
    return fv, true
}

// COMPLETE, FIX, RENAME and FORMAT

// lspComplete: LSP COMPLETE.
func lspComplete(v *View) (string, bool) {
    if v.fd.lsp.caps["completionProvider"] == nil {
        return emsg(v, "The language server does not complete words")
    }
    p, ok := lspHere(v)
    if !ok {
        return emsg(v, "The cursor is not on a line")
    }
    p["context"] = tbl("triggerKind", 1)
    r, ok := lspRequest(v.fd.lsp, "textDocument/completion", p, 0)
    if !ok {
        return emsgUTF8(v, "LSP: "+lsp.lastError)
    }
    items, isArr := r.(JArr)
    if !isArr {
        items = jArr(jGet(r, "items"))
    }
    if len(items) == 0 {
        msg(v, "No completions")
        return succeed()
    }
    l, c := v.cur, v.colptr
    if v.aidpos != nil {
        l = v.aidpos[0]
        if v.aidpos[1] != 0 {
            c = v.aidpos[1]
        }
    }
    text := v.lt(l)
    ws := c
    wc := csWord
    for ws > 1 && wc.Has(ch(text, ws-1)) {
        ws--
    }
    prefix := toUTF8(v, sub(text, ws, imin(c, len(text)+1)))
    lsp.items = items
    chs := lspCompleteItems(prefix)
    var it interface{}
    if len(chs) == 1 {
        k, _ := integer(chs[0].value)
        it = items[k]
    } else {
        title := "Complete "
        if prefix == "" {
            title += "here"
        } else {
            title += prefix
        }
        r, ok := scrPicker(title, prefix, lspCompleteItems, nil, "put it in")
        if !ok {
            return succeed()
        }
        k, _ := integer(r)
        it = items[k]
    }
    return lspCompleteWith(v, jObj(it), l, ws, c)
}

var lspKinds = []string{"text", "meth", "func", "ctor", "fld", "var",
    "class", "intf", "mod", "prop", "unit", "val",
    "enum", "kw", "snip", "colr", "file", "ref", "dir",
    "enmb", "cnst", "strc", "evnt", "op", "type"}

// lspCompleteItems is the pick list items for completion query q (UTF-8).
func lspCompleteItems(q string) []PickItem {
    fold := !hasUpperUTF8(q)
    type ci struct {
        key string
        it  PickItem
    }
    var out []ci
    for i, itv := range lsp.items {
        it := jObj(itv)
        lab, _ := jStr(it["label"])
        ft, hasFt := jStr(it["filterText"])
        f := lab
        if hasFt {
            f = ft
        }
        score, pos := 0, []int(nil)
        if q != "" {
            sc, ps, ok := fuzzyMatchUTF8(q, f, fold)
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
        det, _ := jStr(it["detail"])
        st, ok := jStr(it["sortText"])
        if !ok {
            st = lab
        }
        kind := ""
        if k, ok := jInt(it["kind"]); ok && k >= 1 && k <= len(lspKinds) {
            kind = lspKinds[k-1]
        }
        text := lab
        if det != "" {
            text += "  " + det
        }
        if hasFt {
            pos = nil
        }
        out = append(out, ci{rightP(itoa(imax(0, 100000000-score)), 12, "0") + "\x00" + st,
            PickItem{left(kind, 5), text, pos, itoa(i)}})
    }
    sort.SliceStable(out, func(i, j int) bool { return out[i].key < out[j].key })
    var r []PickItem
    for _, x := range out {
        r = append(r, x.it)
    }
    return r
}

// lspCompleteWith puts completion item it in on line l of view v.
func lspCompleteWith(v *View, it JObj, l, ws, c int) (string, bool) {
    enc := v.fd.lsp.enc
    var rg interface{}
    nw := ""
    if e := jObj(it["textEdit"]); e != nil {
        rg = e["range"]
        if rg == nil {
            rg = e["insert"]
        }
        nw, _ = jStr(e["newText"])
    } else {
        rg = tbl("start", lspPos(v, l, ws, enc), "end", lspPos(v, l, c, enc))
        var ok bool
        nw, ok = jStr(it["insertText"])
        if !ok {
            nw, _ = jStr(it["label"])
        }
    }
    text, cur := nw, len(nw)
    if n, ok := jInt(it["insertTextFormat"]); ok && n == 2 {
        text, cur = lspSnippet(nw)
    }
    if cur == len(text) && strings.HasSuffix(text, "()") {
        cur--
    }
    e := tbl("range", rg, "newText", text)
    a := jGetInt(rg, "start", "line") + 1
    a0 := a
    col, _ := lspCol(v, a, jGetInt(rg, "start", "character"), enc)
    before := text[:cur]
    if k := strings.LastIndex(before, "\n"); k >= 0 {
        a += strings.Count(before, "\n")
        tail := before[k+1:]
        tail = fromUTF8Or(v, tail)
        col = 1 + len(tail)
    } else {
        b := before
        b = fromUTF8Or(v, b)
        col += len(b)
    }
    all := JArr{e}
    delta := 0
    for _, x := range jArr(it["additionalTextEdits"]) {
        all = append(all, x)
        if jGetInt(x, "range", "start", "line")+1 < a0 {
            t, _ := jGetStr(x, "newText")
            delta += strings.Count(t, "\n") - (jGetInt(x, "range", "end", "line") - jGetInt(x, "range", "start", "line"))
        }
    }
    lspApplyEdits(v, all, enc)
    a += delta
    showSpan(v, col, 1)
    if v.bykey && v.aidpos != nil {
        v.cursor = dataCursor(v, a, col)
    } else {
        v.cur = a
        v.colptr = col
    }
    if strings.Contains(text, "(") && v.fd.lsp.caps["signatureHelpProvider"] != nil {
        lspSignature(v, []int{a, col}, true)
    }
    return succeed()
}

// lspSnippet is the text of snippet s, and the offset of its first tab
// stop (else the end).
func lspSnippet(s string) (string, int) {
    var out strings.Builder
    first, zero := -1, -1
    sc := scan(s)
    for !sc.AtEnd() {
        out.WriteString(sc.UptoOrEnd(cs("$\\")))
        if sc.Match("\\") {
            if c, ok := sc.Move(1); ok {
                out.WriteString(c)
            } else {
                out.WriteString("\\")
            }
        } else if sc.Match("$") {
            if sc.Match("{") {
                n, _ := sc.Many(csDigits)
                if n == "0" {
                    if zero < 0 {
                        zero = out.Len()
                    }
                } else if n != "" && first < 0 {
                    first = out.Len()
                }
                if sc.Match(":") {
                    out.WriteString(sc.UptoOrEnd(cs("}")))
                } else if sc.Match("|") {
                    out.WriteString(sc.UptoOrEnd(cs(",|")))
                    sc.UptoOrEnd(cs("}"))
                } else {
                    sc.UptoOrEnd(cs("}"))
                }
                sc.Match("}")
            } else if n, ok := sc.Many(csDigits); ok {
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
func lspFix(v *View) (string, bool) {
    if v.fd.lsp.caps["codeActionProvider"] == nil {
        return emsg(v, "The language server has no fixes")
    }
    p, ok := lspHere(v)
    if !ok {
        return emsg(v, "The cursor is not on a line")
    }
    l := jGetInt(p, "position", "line") + 1
    delete(p, "position")
    enc := v.fd.lsp.enc
    p["range"] = tbl("start", lspPos(v, l, 1, enc), "end", lspPos(v, l, len(v.lt(l))+1, enc))
    ds := JArr{}
    for _, d := range v.fd.diags {
        if d.line <= l && l <= d.eline && d.raw != nil {
            ds = append(ds, d.raw)
        }
    }
    p["context"] = tbl("diagnostics", ds)
    r, ok := lspRequest(v.fd.lsp, "textDocument/codeAction", p, 0)
    if !ok {
        return emsgUTF8(v, "LSP: "+lsp.lastError)
    }
    var acts JArr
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
        if isTrue(jGet(a, "isPreferred")) {
            acts = append(JArr{a}, acts...)
        } else {
            acts = append(acts, a)
        }
    }
    if len(acts) == 0 {
        msg(v, "No fixes for this line")
        return succeed()
    }
    var a interface{}
    k, _ := jGetStr(acts[0], "kind")
    if len(acts) == 1 && (isTrue(jGet(acts[0], "isPreferred")) || strings.HasPrefix(k, "quickfix")) {
        a = acts[0]
    } else {
        lsp.items = acts
        r, ok := scrPicker("Fixes for line "+itoa(l), "", lspFixItems, nil, "do it")
        if !ok {
            return succeed()
        }
        i, _ := integer(r)
        a = acts[i-1]
    }
    return lspDoAction(v, jObj(a))
}

// lspFixItems is the pick list items for fix query q (UTF-8).
func lspFixItems(q string) []PickItem {
    fold := !hasUpperUTF8(q)
    var out []PickItem
    for i, a := range lsp.items {
        t, _ := jGetStr(a, "title")
        var pos []int
        if q != "" {
            _, ps, ok := fuzzyMatchUTF8(q, t, fold)
            if !ok {
                continue
            }
            pos = ps
        }
        out = append(out, PickItem{right(itoa(i+1), 2), t, pos, itoa(i + 1)})
    }
    return out
}

// lspDoAction does code action (or command) a.
func lspDoAction(v *View, a JObj) (string, bool) {
    s := v.fd.lsp
    var c JObj
    if _, ok := a["command"].(string); ok {
        c = a
    } else {
        x := s.caps["codeActionProvider"]
        if a["edit"] == nil && a["command"] == nil && jObj(x) != nil && isTrue(jGet(x, "resolveProvider")) {
            r, ok := lspRequest(s, "codeAction/resolve", a, 0)
            if !ok {
                return emsgUTF8(v, "LSP: "+lsp.lastError)
            }
            a = jObj(r)
        }
        if e := jObj(a["edit"]); e != nil {
            if _, _, ok := lspApplyWsedit(v, s, e); !ok {
                return emsg(v, "Nothing changed")
            }
        }
        c = jObj(a["command"])
    }
    if c != nil {
        x := tbl("command", c["command"])
        if c["arguments"] != nil {
            x["arguments"] = c["arguments"]
        }
        if _, ok := lspRequest(s, "workspace/executeCommand", x, 0); !ok {
            return emsgUTF8(v, "LSP: "+lsp.lastError)
        }
    }
    return succeed()
}

// lspSignature: LSP SIGNATURE.
func lspSignature(v *View, here []int, quiet bool) (string, bool) {
    if v.fd.lsp.caps["signatureHelpProvider"] == nil {
        return emsg(v, "The language server does not give signatures")
    }
    p, ok := lspHere(v)
    if !ok {
        return emsg(v, "The cursor is not on a line")
    }
    if here != nil {
        p["position"] = lspPos(v, here[0], here[1], v.fd.lsp.enc)
    }
    r, ok := lspRequest(v.fd.lsp, "textDocument/signatureHelp", p, 0)
    if !ok {
        if quiet {
            return succeed()
        }
        return emsgUTF8(v, "LSP: "+lsp.lastError)
    }
    sigs := jArr(jGet(r, "signatures"))
    if len(sigs) == 0 {
        if !quiet {
            msg(v, "No signature here")
        }
        return succeed()
    }
    act := 1
    if n, ok := jInt(jGet(r, "activeSignature")); ok {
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
        if n, ok := jInt(jGet(s, "activeParameter")); ok {
            ap = n + 1
        } else if n, ok := jInt(jGet(r, "activeParameter")); ok {
            ap = n + 1
        }
        extra := ""
        if len(sigs) > 1 && k == act {
            extra = "  (" + itoa(len(sigs)) + " forms)"
        }
        lspMsg(v, lspSigLabel(s, ap, v.fd.lsp.enc)+extra)
        if k == act && !quiet && ap > 0 {
            ps := jArr(jGet(s, "parameters"))
            if ap <= len(ps) {
                if d := jGet(ps[ap-1], "documentation"); d != nil {
                    for _, line := range lspDocLines(d) {
                        lspMsg(v, "   "+line)
                    }
                }
            }
        }
    }
    return succeed()
}

// lspSigLabel is the label of signature s, with parameter ap between >>
// and <<.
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

// lspSigLabel is signature s's label with its active parameter (ap, 1 for
// the first) marked, the parameter's place given as a string or as offsets
// in encoding enc.
func lspSigLabel(s interface{}, ap int, enc string) string {
    l, _ := jGetStr(s, "label")
    ps := jArr(jGet(s, "parameters"))
    if ap < 1 || ap > len(ps) {
        return l
    }
    pl := jGet(ps[ap-1], "label")
    var a, b int
    if arr, ok := pl.(JArr); ok {
        if len(arr) < 2 {
            return l
        }
        x, ok1 := jInt(arr[0])
        y, ok2 := jInt(arr[1])
        if !ok1 || !ok2 {
            return l
        }
        // (offsets in the label as the server counts: UTF-16 units
        // unless UTF-8 was agreed)
        a, b = lspUnitsToByte(l, x, enc)+1, lspUnitsToByte(l, y, enc)+1
    } else {
        t, ok := jStr(pl)
        if !ok {
            return l
        }
        st := upto(cs("("), l, 1)
        if st == 0 {
            st = 1
        }
        a = find(t, l, st)
        if a == 0 {
            a = find(t, l, 1)
        }
        if a == 0 {
            return l
        }
        b = a + len(t)
    }
    if !(1 <= a && a <= b && b <= len(l)+1) {
        return l
    }
    return sub(l, 1, a) + ">>" + sub(l, a, b) + "<<" + from(l, b)
}

// lspDocLines is the lines of documentation d, up to 3.
func lspDocLines(d interface{}) []string {
    s, ok := jStr(d)
    if !ok {
        s, _ = jGetStr(d, "value")
    }
    var out []string
    for _, line := range strings.Split(s, "\n") {
        if len(out) >= 3 {
            break
        }
        if strings.HasPrefix(line, "```") || trim(line) == "" {
            continue
        }
        out = append(out, line)
    }
    return out
}

// lspRename: LSP RENAME newname.
func lspRename(v *View, name string) (string, bool) {
    if v.fd.lsp.caps["renameProvider"] == nil {
        return emsg(v, "The language server does not rename")
    }
    p, ok := lspHere(v)
    if !ok {
        return emsg(v, "The cursor is not on a line")
    }
    p["newName"] = toUTF8(v, name)
    r, ok := lspRequest(v.fd.lsp, "textDocument/rename", p, 0)
    if !ok {
        return emsgUTF8(v, "LSP: "+lsp.lastError)
    }
    if r == nil {
        return emsg(v, "Nothing to rename here")
    }
    n, nf, ok := lspApplyWsedit(v, v.fd.lsp, jObj(r))
    if !ok {
        return emsg(v, "Nothing to rename here")
    }
    msg(v, "Renamed: "+itoa(n)+" change(s) in "+itoa(nf)+" file(s)")
    return succeed()
}

// lspFormat: LSP FORMAT [target|BLOCK].
func lspFormat(v *View, s string) (string, bool) {
    a, b := 0, 0
    meth := ""
    caps := v.fd.lsp.caps
    if trimBoth(s) != "" {
        if r, ok := blockOperand(s); ok {
            if r != "" {
                return badOperand(v, r)
            }
            e, ok := blockEndsIn(v.fd)
            if !ok {
                return emsg(v, "There is no block here")
            }
            a, b = e[0], e[2]
        } else {
            t, ok := optTarget(v, s)
            if !ok {
                return failed()
            }
            rg, ok := rangeOf(v, t)
            if !ok {
                return failed()
            }
            a, b = rg.first, rg.last
        }
        if a > b {
            msg(v, "No lines to format")
            return succeed()
        }
        if caps["documentRangeFormattingProvider"] == nil {
            return emsg(v, "The language server does not format part of a file")
        }
        meth = "textDocument/rangeFormatting"
    } else {
        if caps["documentFormattingProvider"] == nil {
            return emsg(v, "The language server does not format")
        }
        meth = "textDocument/formatting"
    }
    lspSync(v)
    p := tbl("textDocument", tbl("uri", v.fd.lspURI))
    enc := v.fd.lsp.enc
    if a != 0 {
        p["range"] = tbl("start", lspPos(v, a, 1, enc), "end", lspPos(v, b, len(v.lt(b))+1, enc))
    }
    ts := v.fd.tabsin
    if ts == 0 {
        ts = 8
    }
    spaces := true
    for _, l := range v.fd.lines {
        if strings.Contains(l.text, "\t") {
            spaces = false
            break
        }
    }
    p["options"] = tbl("tabSize", ts, "insertSpaces", JBool(spaces))
    r, ok := lspRequest(v.fd.lsp, meth, p, 0)
    if !ok {
        return emsgUTF8(v, "LSP: "+lsp.lastError)
    }
    if len(jArr(r)) == 0 {
        msg(v, "Nothing to change")
        return succeed()
    }
    n := lspApplyEdits(v, jArr(r), enc)
    v.cur = imin(v.cur, v.nl())
    msg(v, "Formatted: "+itoa(n)+" change(s)")
    return succeed()
}
