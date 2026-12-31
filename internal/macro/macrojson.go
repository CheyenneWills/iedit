// The macros' replies, and the JSON form of the protocol.
//
// A macro talks to the editor in lines (macro.go, HELP MACROS).  The
// helpers that come with the editor -- iedit.py and the REXX host --
// first send PROTOCOL JSON; from then on each request and each reply is
// one JSON object on a line:
//
//	{"cmd":"text"}       a command.  EXTRACT and READ (with COMMAND in
//	                     front or not, however written: extract/curline/)
//	                     are done as the requests below, as the line
//	                     protocol's CMD EXTRACT and CMD READ are
//	{"extract":"/a/b/"}  EXTRACT
//	{"msg":"text"}       a message
//	{"read":"[TAG]"}     READ
//	{"exit":n}           the end of the macro
//
// and the reply is {"rc":n} with, as they apply, "msgs" (the messages a
// command gave), "vars" ({"curline":["M","5","text",...]}, an item's
// values in order), "key" and "line" (what READ got) and "queue" (the
// lines READ stacks: REXX's PULL).  A byte that is not part of UTF-8 goes
// as \udc80..\udcff, as Python's surrogateescape has it.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package macro

import (
    "strings"
    "unicode/utf8"

    "iedit/internal/editor"
    "iedit/internal/utils"
)

// Reply is the editor's answer to one request.
type Reply struct {
    rc        int
    Msgs      []string
    vars      []*editor.QRes
    Read      bool // READ: key and line are set
    Key, Line string
    Queue     []string
}

// Lines is the reply in the line protocol.
func (r *Reply) Lines() []string {
    var l []string
    for _, m := range r.Msgs {
        l = append(l, "MSG "+m)
    }
    for _, e := range r.vars {
        nm := utils.Lower(e.Title)
        l = append(l, "VAR "+nm+".0 "+utils.Itoa(len(e.Vals)))
        for i, x := range e.Vals {
            l = append(l, "VAR "+nm+"."+utils.Itoa(i+1)+" "+strings.ReplaceAll(x, "\n", " "))
        }
    }
    if r.Read {
        // (the lines READ stacks, as JSON's "queue", one each)
        for _, x := range r.Queue {
            l = append(l, "QUEUE "+strings.ReplaceAll(x, "\n", " "))
        }
        l = append(l, "KEY "+r.Key, "LINE "+r.Line)
    }
    return append(l, "RC "+utils.Itoa(r.rc))
}

// json is the reply as one line of JSON.
func (r *Reply) json() string {
    var b strings.Builder
    b.WriteString(`{"rc":` + utils.Itoa(r.rc))
    list := func(l []string) {
        b.WriteString("[")
        for i, x := range l {
            if i > 0 {
                b.WriteString(",")
            }
            b.WriteString(macroJStr(x))
        }
        b.WriteString("]")
    }
    if len(r.Msgs) > 0 {
        b.WriteString(`,"msgs":`)
        list(r.Msgs)
    }
    if r.vars != nil {
        b.WriteString(`,"vars":{`)
        for i, e := range r.vars {
            if i > 0 {
                b.WriteString(",")
            }
            b.WriteString(macroJStr(utils.Lower(e.Title)) + ":")
            list(e.Vals)
        }
        b.WriteString("}")
    }
    if r.Read {
        b.WriteString(`,"key":` + macroJStr(r.Key) + `,"line":` + macroJStr(r.Line) + `,"queue":`)
        list(r.Queue)
    }
    b.WriteString("}")
    return b.String()
}

// macroJStr is s as a JSON string, its bytes that are not UTF-8 as
// \udc80..\udcff.
func macroJStr(s string) string {
    const hex = "0123456789abcdef"
    var b strings.Builder
    b.WriteByte('"')
    for i := 0; i < len(s); {
        c := s[i]
        if c >= 0x80 {
            if r, n := utf8.DecodeRuneInString(s[i:]); r != utf8.RuneError || n > 1 {
                b.WriteString(s[i : i+n])
                i += n
                continue
            }
            b.WriteString(`\udc` + string([]byte{hex[c>>4], hex[c&15]}))
            i++
            continue
        }
        switch {
        case c == '"':
            b.WriteString(`\"`)
        case c == '\\':
            b.WriteString(`\\`)
        case c == '\n':
            b.WriteString(`\n`)
        case c == '\r':
            b.WriteString(`\r`)
        case c == '\t':
            b.WriteString(`\t`)
        case c < 32 || c == 127:
            b.WriteString(`\u00` + string([]byte{hex[c>>4], hex[c&15]}))
        default:
            b.WriteByte(c)
        }
        i++
    }
    b.WriteByte('"')
    return b.String()
}

// macroJSONRequest is the request in JSON line s as the line protocol's
// verb and text, and for READ whether its lines are tagged.
func macroJSONRequest(s string) (verb, rest string, tag bool, ok bool) {
    x, ok := utils.JsonDecodeB(s, true)
    o, isObj := x.(utils.JObj)
    if !ok || !isObj {
        return "", "", false, false
    }
    str := func(k string) (string, bool) {
        v, ok := o[k]
        if !ok {
            return "", false
        }
        t, ok := v.(string)
        return t, ok
    }
    if t, ok := str("cmd"); ok {
        // (EXTRACT and READ sent as commands are the requests: request)
        return "CMD", t, false, true
    }
    if t, ok := str("extract"); ok {
        return "EXTRACT", t, false, true
    }
    if t, ok := str("msg"); ok {
        return "MSG", t, false, true
    }
    if t, ok := str("read"); ok {
        return "READ", t, false, true
    }
    if v, ok := o["exit"]; ok {
        n, _ := utils.JInt(v)
        return "EXIT", utils.Itoa(n), false, true
    }
    return "", "", false, false
}

// macroCmdRequest: is command s EXTRACT or READ (COMMAND in front or not,
// a delimiter right after the name or not)?  The request, and the rest
// of the command.
func macroCmdRequest(s string) (string, string, bool) {
    sc := utils.Scan(s)
    sc.Blanks()
    name, _ := sc.Many(utils.CsLetters)
    if utils.Abbrev(utils.Upper(name), "COMMAND", 7) {
        sc.Blanks()
        name, _ = sc.Many(utils.CsLetters)
    }
    u := utils.Upper(name)
    switch {
    case utils.Abbrev(u, "EXTRACT", 3):
        return "EXTRACT", sc.TabEnd(), true
    case utils.Abbrev(u, "READ", 4):
        return "READ", sc.TabEnd(), true
    }
    return "", "", false
}

// readOpts is READ's operands: CMDLINE (the default), ALL or NOCHANGE;
// NUMBER; TAG or NOTAG (the default).
type readOpts struct {
    mode   string
    number bool
    tag    bool
}

// readOptions is READ's operands s (words it does not know left be).
func readOptions(s string) readOpts {
    o := readOpts{mode: "CMDLINE"}
    for _, w := range editor.WordList(s) {
        u := utils.Upper(w)
        switch {
        case utils.Abbrev(u, "CMDLINE", 1):
            o.mode = "CMDLINE"
        case utils.Abbrev(u, "ALL", 1):
            o.mode = "ALL"
        case utils.Abbrev(u, "NOCHANGE", 1):
            o.mode = "NOCHANGE"
        case utils.Abbrev(u, "NUMBER", 2):
            o.number = true
        case utils.Abbrev(u, "TAG", 1):
            o.tag = true
        case utils.Abbrev(u, "NOTAG", 3):
            o.tag = false
        }
    }
    return o
}

// readField is a field READ ALL (NOCHANGE) found changed on the screen:
// FIL (a file line), PRF (a prefix area) or RES (a reserved line's
// field), its row and column on the screen, its file line, its text.
type readField struct {
    kind     string
    row, col int
    line     int
    text     string
}

// readQueue is what READ stacks, in the order PULL takes it, as XEDIT
// has it: key, PF or PA key pressed (its definition); line, the command
// line; fields, what else was changed on the screen (ALL, NOCHANGE).
func readQueue(v *editor.View, o readOpts, key, line string, fields []readField) []string {
    tagged := func(t, s string) string {
        if !o.tag {
            return s
        }
        if s == "" {
            return t
        }
        return t + " " + s
    }
    // the key's line: PFK n def, PAK n def, ETK def (none if undefined)
    d := editor.KeysOf(v)[key]
    keyLine := ""
    hasKey := d != nil && d.Str != ""
    if hasKey {
        def := editor.ToUTF8(v, d.Str)
        switch {
        case strings.HasPrefix(key, "PF"):
            keyLine = tagged("PFK "+key[2:], def)
        case strings.HasPrefix(key, "PA"):
            keyLine = tagged("PAK "+key[2:], def)
        default:
            keyLine = tagged("ETK", def)
        }
    }
    cmd := tagged("CMD", line)
    var q []string
    if o.mode != "CMDLINE" {
        // the key, the fields changed, top to bottom, then the command line
        if hasKey {
            q = append(q, keyLine)
        }
        for _, f := range fields {
            s := utils.Itoa(f.row) + " " + utils.Itoa(f.col)
            if o.number && f.kind != "RES" && (f.kind == "FIL" || o.tag) {
                s += " " + utils.Itoa(f.line)
            }
            if o.tag {
                q = append(q, f.kind+" "+s+" "+f.text)
            } else {
                q = append(q, f.text)
            }
        }
        if line != "" {
            q = append(q, cmd)
        }
        if len(q) == 0 {
            q = append(q, cmd)
        }
        return q
    }
    // CMDLINE: as the key's BEFORE, AFTER, IGNORE or ONLY has it
    switch {
    case line == "" && hasKey:
        return []string{keyLine}
    case line == "" || !hasKey:
        return []string{cmd}
    }
    switch d.Mode {
    case "AFTER":
        return []string{cmd, keyLine}
    case "IGNORE":
        return []string{cmd}
    case "ONLY":
        return []string{keyLine}
    }
    return []string{keyLine, cmd}
}
