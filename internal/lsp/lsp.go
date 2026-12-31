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

package lsp

import (
    "io"
    "os/exec"

    "iedit/internal/editor"
    "iedit/internal/macro"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

const (
    LSP_TIMEOUT = 10000    // milliseconds to wait for an answer
    lspMaxMsg   = 64 << 20 // the largest message from a server that is read
)

// Conf is a server configuration.
type Conf struct {
    Name     string
    Command  []string
    Exts     map[string]bool
    Langid   interface{} // a string, or an object ext -> id
    roots    []string
    initopts interface{}
    Settings interface{}
}

// Server is a running server.
type Server struct {
    Conf    *Conf
    Root    string
    Cmd     *exec.Cmd
    Pid     int
    Out     io.WriteCloser
    Msgs    chan []byte       // message bodies from the reader goroutine
    peek    []byte            // a message taken from msgs, not yet handled
    eof     bool              // msgs has been closed
    Errs    *macro.TailBuffer // the end of its standard error
    nextid  int
    initid  int
    State   string // "starting", "ready" or "dead"
    Enc     string // "utf-8" or "utf-16"
    Caps    utils.JObj
    Docs    map[string]*editor.FData
    Semreqs map[int]*editor.FData
    Occreqs map[int]OccReq
}

type OccReq struct {
    fd  *editor.FData
    ver int
}

// lspState is what the language servers' client keeps: SET LSP, the
// servers running, the answers to requests (by server: each numbers its
// requests from 1), the view of the last LSP command (where a server's
// edits go), the completions or fixes being chosen from, the view whose
// messages are the current line's diagnostics, SET SEMANTIC and SET
// OCCURRENCES OFF, and the last error (for the next LSP command to say);
// the requests no longer waited for, whose answers are let go.
type lspState struct {
    On        bool
    Servers   []*Server
    Answers   map[AnsKey]utils.JObj
    gaveUp    map[AnsKey]bool
    View      *editor.View
    Items     utils.JArr
    occOff    bool
    lastError string
}

var Lsp = lspState{Answers: map[AnsKey]utils.JObj{}, gaveUp: map[AnsKey]bool{}}

func Init() {
    Lsp.Servers = nil
    Lsp.Answers = map[AnsKey]utils.JObj{}
    Lsp.gaveUp = map[AnsKey]bool{}
    screen.Kbd.Poll = lspPoll
}

// JSON helpers

func JObj(x interface{}) utils.JObj { o, _ := x.(utils.JObj); return o }

func jArr(x interface{}) utils.JArr { a, _ := x.(utils.JArr); return a }

// JGet is x[k1][k2]... (nil if any is missing).
func JGet(x interface{}, ks ...string) interface{} {
    for _, k := range ks {
        o, ok := x.(utils.JObj)
        if !ok {
            return nil
        }
        x = o[k]
    }
    return x
}

func jGetInt(x interface{}, ks ...string) int {
    n, _ := utils.JInt(JGet(x, ks...))
    return n
}

func jGetStr(x interface{}, ks ...string) (string, bool) {
    return utils.JStr(JGet(x, ks...))
}

// isTrue: is x JSON true?
func isTrue(x interface{}) bool { b, ok := x.(utils.JBool); return ok && bool(b) }

// isFalse: is x JSON false?
func isFalse(x interface{}) bool { b, ok := x.(utils.JBool); return ok && !bool(b) }

// Has: does capability x say the server has it -- there, and not
// false (a server may say "renameProvider": false)?
func Has(x interface{}) bool { return x != nil && !isFalse(x) }

func init() { screen.LspLineMsgs = LineMsgs }

func init() { screen.LspMark = Mark }

func init() { screen.LspOccRuns = OccRuns }

func init() { editor.LspRenamed = Renamed }

func init() { screen.LspRuns = Runs }

func init() { editor.LspSaved = Saved }

func init() { screen.LspService = Service }
