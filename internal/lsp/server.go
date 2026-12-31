// Starting, finding and stopping language servers.

package lsp

import (
    "bufio"
    "io"
    "os"
    "os/exec"
    "path/filepath"
    "strconv"
    "strings"
    "syscall"
    "time"

    "iedit/internal/editor"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

// Servers

// lspServerFor is the server for file view v (starting it if need be).
func lspServerFor(v *editor.View) (*Server, bool) {
    c, ok := lspConfFor(v.Fname)
    if !ok {
        return nil, false
    }
    root := Root(lspPath(v.Fname), c.roots)
    for _, s := range Lsp.Servers {
        if s.Conf.Name == c.Name && s.Root == root && s.State != "dead" {
            return s, true
        }
    }
    return lspStart(c, root)
}

// Root is the project top for the file at path.
func Root(path string, markers []string) string {
    d := utils.DirOf(path)
    for {
        for _, m := range markers {
            if _, err := os.Stat(d + "/" + m); err == nil {
                return d
            }
        }
        // (to the top: "/", or "." for a relative path)
        up := utils.DirOf(d)
        if d == "" || d == "/" || up == d {
            break
        }
        d = up
    }
    return utils.DirOf(path)
}

// lspPath is the absolute path of file name.
func lspPath(name string) string {
    if p, err := filepath.Abs(name); err == nil {
        return p
    }
    return name
}

// Tbl is a JSON object from its keys and values in turn: tbl("a", 1).
func Tbl(kv ...interface{}) utils.JObj {
    o := utils.JObj{}
    for i := 0; i+1 < len(kv); i += 2 {
        o[kv[i].(string)] = kv[i+1]
    }
    return o
}

// strArr is a JSON array of strings s.
func strArr(s ...string) utils.JArr {
    a := utils.JArr{}
    for _, x := range s {
        a = append(a, x)
    }
    return a
}

// lspStart starts a server for configuration c and project directory
// root, and sends initialize.
func lspStart(c *Conf, root string) (*Server, bool) {
    prog := c.Command[0]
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
    cmd := exec.Command(prog, c.Command[1:]...)
    cmd.Dir = root
    cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
    // what it writes on its standard error, shown if it ends
    errs := &macro.TailBuffer{}
    cmd.Stderr = errs
    cmd.WaitDelay = time.Second
    in, err1 := cmd.StdinPipe()
    outp, childOut, err2 := os.Pipe()
    if err1 != nil || err2 != nil {
        if err1 == nil {
            in.Close()
        }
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
    s := &Server{Conf: c, Root: root, Cmd: cmd, Pid: cmd.Process.Pid, Out: macro.NewPipeWriter(in),
        Msgs: make(chan []byte, 256), Errs: errs, nextid: 1, State: "starting",
        Enc: "utf-16", Caps: utils.JObj{}, Docs: map[string]*editor.FData{}, Semreqs: map[int]*editor.FData{},
        Occreqs: map[int]OccReq{}}
    go func() {
        defer editor.CrashGuard()
        defer outp.Close()
        Reader(outp, s.Msgs)
    }()
    Lsp.Servers = append(Lsp.Servers, s)

    t := utils.JObj{}
    caps := Tbl("general", Tbl("positionEncodings", strArr("utf-8", "utf-16")),
        "offsetEncoding", strArr("utf-8", "utf-16"),
        "textDocument", t,
        "workspace", Tbl("semanticTokens", Tbl("refreshSupport", utils.JBool(true)),
            "applyEdit", utils.JBool(true),
            "workspaceEdit", Tbl("documentChanges", utils.JBool(true)),
            "configuration", utils.JBool(true),
            "workspaceFolders", utils.JBool(true)))
    t["synchronization"] = Tbl("didSave", utils.JBool(true))
    t["publishDiagnostics"] = Tbl("relatedInformation", utils.JBool(true))
    t["hover"] = Tbl("contentFormat", strArr("plaintext", "markdown"))
    t["definition"] = utils.JObj{}
    t["references"] = utils.JObj{}
    t["completion"] = Tbl("completionItem", Tbl("snippetSupport", utils.JBool(false)))
    t["codeAction"] = Tbl("codeActionLiteralSupport", Tbl("codeActionKind", Tbl("valueSet",
        strArr("", "quickfix", "refactor", "refactor.extract", "refactor.inline",
            "refactor.rewrite", "source", "source.organizeImports"))),
        "resolveSupport", Tbl("properties", strArr("edit")))
    t["signatureHelp"] = Tbl("signatureInformation", Tbl(
        "documentationFormat", strArr("plaintext", "markdown"),
        "parameterInformation", Tbl("labelOffsetSupport", utils.JBool(true)),
        "activeParameterSupport", utils.JBool(true)))
    t["rename"] = utils.JObj{}
    t["formatting"] = utils.JObj{}
    t["rangeFormatting"] = utils.JObj{}
    t["semanticTokens"] = Tbl("requests", Tbl("full", utils.JBool(true)),
        "tokenTypes", strArr("namespace", "type", "class", "enum", "interface",
            "struct", "typeParameter", "parameter", "variable",
            "property", "enumMember", "event", "function",
            "method", "macro", "keyword", "modifier", "comment",
            "string", "number", "regexp", "operator", "decorator"),
        "tokenModifiers", strArr("declaration", "definition", "readonly", "static",
            "deprecated", "abstract", "async", "modification",
            "documentation", "defaultLibrary"),
        "formats", strArr("relative"),
        "multilineTokenSupport", utils.JBool(false),
        "overlappingTokenSupport", utils.JBool(false))
    t["documentHighlight"] = utils.JObj{}
    t["inactiveRegionsCapabilities"] = Tbl("inactiveRegions", utils.JBool(true))

    params := Tbl("processId", os.Getpid(),
        "clientInfo", Tbl("name", "iedit"),
        "rootUri", URI(root),
        "rootPath", root,
        "workspaceFolders", utils.JArr{Tbl("uri", URI(root), "name", root)},
        "capabilities", caps)
    if c.initopts != nil {
        params["initializationOptions"] = c.initopts
    }
    s.initid, _ = lspSendRequest(s, "initialize", params)
    return s, true
}

// Reader reads the messages a server sends, handing each body to the
// editor; the channel is closed at end of file.
func Reader(r io.Reader, ch chan []byte) {
    defer screen.LspNotify()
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
        screen.LspNotify()
    }
}

// lspReap waits for server s's process, sending SIGTERM / SIGKILL if it
// lingers.
func lspReap(s *Server, termFirst bool) {
    if s.Cmd == nil {
        return
    }
    if termFirst {
        syscall.Kill(-s.Pid, syscall.SIGTERM)
    }
    done := make(chan struct{})
    go func() {
        defer editor.CrashGuard()
        s.Cmd.Wait()
        close(done)
    }()
    waitKill := func(wait time.Duration, sig syscall.Signal) bool {
        select {
        case <-done:
            return true
        case <-time.After(wait):
            syscall.Kill(-s.Pid, sig)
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
func lspClearDocs(s *Server) {
    clear := func(fd *editor.FData) {
        fd.Lsp = nil
        fd.LspOpen = false
        fd.Diags = nil
        lspSemClear(fd) // (a request outstanding would stop the next server's)
    }
    for _, fd := range s.Docs {
        clear(fd)
    }
    for _, v := range editor.Ring {
        if Of(v.Fd) == s {
            clear(v.Fd)
        }
    }
    for _, sc := range editor.Screens {
        if sc.View != nil && Of(sc.View.Fd) == s {
            clear(sc.View.Fd)
        }
    }
}

func lspRemoveServer(s *Server) {
    for i, x := range Lsp.Servers {
        if x == s {
            Lsp.Servers = append(Lsp.Servers[:i:i], Lsp.Servers[i+1:]...)
            return
        }
    }
}

// Stop stops server s: shutdown and exit, then end its process.
func Stop(s *Server) bool {
    if s == nil {
        return false
    }
    if s.State == "ready" {
        lspRequest(s, "shutdown", nil, 1000)
        if s.State != "dead" {
            lspSendNote(s, "exit", nil)
        }
    }
    if s.State != "dead" {
        s.State = "dead"
        s.Out.Close()
        // (what its reader still hands over is let go, so the reader ends
        // -- before the wait for the server: a reader stuck on a full
        // channel would keep it from ending)
        go func() {
            defer editor.CrashGuard()
            for range s.Msgs {
            }
        }()
        lspReap(s, true)
    }
    lspClearDocs(s)
    s.Docs = map[string]*editor.FData{}
    lspRemoveServer(s)
    return true
}

// Shutdown stops every server (when the editor ends).
func Shutdown() {
    for _, s := range append([]*Server(nil), Lsp.Servers...) {
        if s.State != "dead" {
            Stop(s)
        }
    }
}
