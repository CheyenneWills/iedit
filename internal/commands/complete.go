// Completing file names on the command line with Tab.
//
// When the command line starts with a command that takes a file name --
// IEDIT (and its other name), GET, PUT, PUTD, FILE, FFILE, SAVE, SSAVE,
// SHELL (CMS) -- and the cursor is at the end of a word after it, Tab
// completes that word as a file name; elsewhere Tab does what it always
// does.  The screen asks completeWanted (scr.completeHook) and sends the
// COMPLETE attention; complete does the rest:
//
//   - one name matches: it goes in, with / after a directory;
//   - several: as much as they all share goes in; if that adds nothing,
//     they are listed in the message area;
//   - none: "No file matches".
//
// A name goes in as fileids are read (fileidArg): a blank, quote, ( or
// \ with a \ before it, or as it is inside quotes the word was begun
// with (and the quote closed after a whole file name).  ~ and ~/ stand
// for the home directory, as when the file is read.  Names starting with
// "." are offered only when the word does.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package commands

import (
    "os"
    "sort"
    "strings"

    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/utils"
)

// completeCmds is the commands whose operands are file names.
var completeCmds = []string{"XEDIT", "IEDIT", "GET", "PUT", "PUTD", "FILE", "FFILE",
    "SAVE", "SSAVE", "SHELL", "CMS"}

// CompleteWord finds the word ending at character off (1-based: the
// cursor is on character off) of command line text: its start (0-based
// byte index) and its text as typed; ok is false if Tab should not
// complete here.
func CompleteWord(text string, off int) (start int, word string, ok bool) {
    if off < 1 || off-1 > len(text) {
        return 0, "", false
    }
    before := text[:off-1]
    // the cursor at the end of a word: nothing but blanks after it
    if strings.TrimRight(text[off-1:], " ") != "" {
        return 0, "", false
    }
    sc := strings.TrimLeft(before, " ")
    n := 0
    for n < len(sc) && (sc[n] >= 'A' && sc[n] <= 'Z' || sc[n] >= 'a' && sc[n] <= 'z') {
        n++
    }
    verb := utils.Upper(sc[:n])
    if verb == "" || n == len(sc) || sc[n] != ' ' {
        return 0, "", false
    }
    c := editor.CmdLookup(verb)
    if c == nil {
        return 0, "", false
    }
    found := false
    for _, x := range completeCmds {
        if c.Name == x {
            found = true
        }
    }
    if !found {
        return 0, "", false
    }
    // the word: from the last blank before the cursor that has no \
    // before it and is not inside quotes
    inq := byte(0)
    start = len(before)
    for j := len(before) - len(sc) + n; j < len(before); j++ {
        ch := before[j]
        switch {
        case inq != 0:
            if ch == inq {
                inq = 0
            }
        case ch == '\\':
            j++
        case ch == '"' || ch == '\'':
            if j == 0 || before[j-1] == ' ' {
                inq = ch
            }
        case ch == ' ':
            start = j + 1
        case ch == '(':
            // options follow: not a file name
            return 0, "", false
        }
    }
    if start > len(before) {
        start = len(before)
    }
    return start, before[start:], true
}

// CompleteWanted is the screen's question: should Tab complete at
// character off of command line text?
func CompleteWanted(text string, off int) bool {
    _, _, ok := CompleteWord(completePad(text, off), off)
    return ok
}

// completePad is command line text with the blanks the cursor is past
// (the line is kept without trailing blanks: "iedit " is "iedit" with
// the cursor on character 7).
func completePad(text string, off int) string {
    if off-1 > len(text) {
        return text + utils.Repl(" ", off-1-len(text))
    }
    return text
}

// Complete: the COMPLETE attention -- complete the file name before the
// cursor on view v's command line (text, the cursor on character off).
func Complete(v *editor.View, text string, off int) {
    if off < 1 {
        return
    }
    // (worked on in UTF-8, as the file names are; the line is in the
    // file's own character set)
    text = completePad(text, off)
    off = len(editor.ToUTF8(v, text[:off-1])) + 1
    text = editor.ToUTF8(v, text)
    start, word, ok := CompleteWord(text, off)
    if !ok {
        return
    }
    quote := byte(0)
    raw := word
    if raw != "" && (raw[0] == '"' || raw[0] == '\'') {
        quote = raw[0]
        raw = raw[1:]
    } else {
        raw = completeUnescape(raw)
    }
    dir, prefix := editor.DirPart(raw), editor.BasePart(raw)
    look := config.HomePath(dir)
    if raw == "~" {
        dir, prefix, look = "~/", "", config.HomePath("~/")
    }
    if look == "" {
        look = "."
    }
    es, err := os.ReadDir(look)
    if err != nil {
        editor.Msg(v, "No file matches")
        return
    }
    type match struct {
        name string
        dir  bool
    }
    var ms []match
    for _, e := range es {
        n := e.Name()
        if !strings.HasPrefix(n, prefix) || (n[0] == '.' && !strings.HasPrefix(prefix, ".")) {
            continue
        }
        isd := e.IsDir()
        if e.Type()&os.ModeSymlink != 0 {
            isd = config.IsDir(look + "/" + n)
        }
        ms = append(ms, match{n, isd})
    }
    if len(ms) == 0 {
        editor.Msg(v, "No file matches")
        return
    }
    sort.Slice(ms, func(i, j int) bool { return ms[i].name < ms[j].name })
    common := ms[0].name
    for _, m := range ms[1:] {
        k := 0
        for k < len(common) && k < len(m.name) && common[k] == m.name[k] {
            k++
        }
        // (not part of a character)
        for k > 0 && k < len(common) && common[k]&0xC0 == 0x80 {
            k--
        }
        common = common[:k]
    }
    add := common
    whole := len(ms) == 1
    if whole && ms[0].dir {
        add += "/"
    }
    if add == prefix && !whole {
        // nothing more in common: list them
        var l []string
        for _, m := range ms {
            if m.dir {
                l = append(l, m.name+"/")
            } else {
                l = append(l, m.name)
            }
        }
        CompleteList(v, l)
        return
    }
    // the word again, with the name completed
    var w string
    if quote != 0 {
        w = string(quote) + dir + add
        if whole && !ms[0].dir {
            w += string(quote)
        }
    } else {
        w = FileidQuote(dir + add)
    }
    line, ok := editor.FromUTF8(v, text[:start]+w+strings.TrimRight(text[off-1:], " "))
    head, ok2 := editor.FromUTF8(v, text[:start]+w)
    if !ok || !ok2 {
        editor.Msg(v, "Too many different characters for this file")
        return
    }
    v.Cmdtext = line
    v.Cursor = editor.FieldCursor(editor.Fid(editor.FkCmd), len(head)+1)
}

// completeUnescape takes the \ escapes out of a word as typed.
func completeUnescape(s string) string {
    var b strings.Builder
    for i := 0; i < len(s); i++ {
        if s[i] == '\\' && i+1 < len(s) {
            i++
        }
        b.WriteByte(s[i])
    }
    return b.String()
}

// CompleteList shows the names l in columns in the message area.
func CompleteList(v *editor.View, l []string) {
    // (the names as the screen shows them: in the file's character set,
    // one column a character)
    for i := range l {
        l[i] = editor.DecodeExisting(v, l[i])
    }
    w := 0
    for _, s := range l {
        w = utils.Imax(w, len(s))
    }
    w += 2
    cols := utils.Imax(1, (utils.Imax(editor.Scr.Cols, 40)-2)/w)
    for i := 0; i < len(l); i += cols {
        var b strings.Builder
        for _, s := range l[i:utils.Imin(i+cols, len(l))] {
            b.WriteString(utils.Left(s, w))
        }
        editor.Msg(v, strings.TrimRight(b.String(), " "))
    }
}
