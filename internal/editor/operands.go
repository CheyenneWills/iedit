// Operands commands share: file ids, names typed, quoting, targets
// given as options, and synonyms.

package editor

import (
    "os"
    "path/filepath"
    "sort"
    "strings"
    "unicode/utf8"

    "iedit/internal/config"
    "iedit/internal/utils"
)

// SCHANGE

// SChange is a selective change in progress.
type SChange struct {
    S1     string
    S2     string
    HasS2  bool
    Line   int
    Col    int
    Len    int
    Chgkey string
}

func NoCloseQuote(v *View) (string, bool) {
    return Emsg(v, "No closing quote in the file name")
}

// RingIndex is where view v's file is in the ring, or -1.  (A file has
// one view in the ring; another screen showing it has a view of its own,
// so the file, not the view, is looked for.)
func RingIndex(v *View) int {
    for i, w := range Ring {
        if w.Fd == v.Fd {
            return i
        }
    }
    return -1
}

func RingFind(name string) *View {
    c := Canonical(name)
    for _, v := range Ring {
        if !v.Fd.Memory && Canonical(v.Fname) == c {
            return v
        }
    }
    return nil
}

// TypedName is file name s, typed in view v's character set, as the
// file system has it: UTF-8.  (Not the editor's own codes for the
// characters: SAVE zé.txt was written as z\200.txt.)
func TypedName(v *View, s string) string {
    return ToUTF8(v, s)
}

// FileidArg scans a file name operand to the end.
func FileidArg(sc *utils.Scanner) (string, bool) { return FileidArgStop(sc, utils.Cset{}) }

// FileidArgStop scans a file name at the scanner's position: in quotes,
// else up to a character in stop, without trailing blanks.
func FileidArgStop(sc *utils.Scanner, stop utils.Cset) (string, bool) {
    sc.Blanks()
    s := ""
    if q, ok := sc.Any(utils.Cs("'\"")); ok {
        qc := utils.Cs(q)
        for {
            t, ok := sc.Upto(qc.Union(utils.Cs("\\")))
            if !ok {
                return "", false
            }
            s += t
            if sc.Match("\\") {
                c, ok := sc.Move(1)
                if !ok {
                    return "", false
                }
                s += c
            } else {
                sc.Move(1)
                return s, true
            }
        }
    }
    p0 := sc.Pos
    lit := 0
    for {
        s += sc.UptoOrEnd(stop.Union(utils.Cs("\\")))
        if sc.Match("\\") {
            if c, ok := sc.Move(1); ok {
                s += c
            } else {
                s += "\\"
            }
            lit = len(s)
        } else {
            break
        }
    }
    // (trailing blanks off, unless escaped; leading ones are kept)
    s = s[:utils.Imin(len(s), utils.Imax(lit, len(utils.Trim(s))))]
    // (~, ~/..., ~user: a home directory, unless the ~ is escaped -- in
    // the command's characters, as the rest of the name is, for
    // typedName to make UTF-8 again)
    if strings.HasPrefix(utils.From(sc.S, p0), "~") {
        k := strings.IndexByte(s, '/')
        if k < 0 {
            k = len(s)
        }
        if h := config.HomePath(s[:k]); h != s[:k] {
            if t, ok := FromUTF8(&View{Codec: TgtCodec}, h); ok {
                h = t
            }
            s = h + s[k:]
        }
    }
    return s, true
}

// canonical is an absolute, tidied form of a file name.
var CanonCache = map[string]string{}

// Canonical is file name made absolute and resolved (pathResolve), kept
// for the next time: a file's one name, to tell files apart by.
func Canonical(name string) string {
    // (not through the cache when an emergency exit is being made from
    // another goroutine: the main one may be using it -- crash.go)
    if ExitOffMain.Load() {
        return PathResolve(name)
    }
    if s, ok := CanonCache[name]; ok {
        return s
    }
    s := PathResolve(name)
    // (kept from growing without end -- a pick list's thousands of names
    // -- and, started again, a link changed since followed anew)
    if len(CanonCache) >= 10000 {
        CanonCache = map[string]string{}
    }
    CanonCache[name] = s
    return s
}

// PathResolve makes a file name absolute, with . and .. taken out and
// symbolic links followed as far as the parts of it exist.
func PathResolve(name string) string {
    if !filepath.IsAbs(name) {
        d, err := os.Getwd()
        if err != nil {
            d = "."
        }
        name = d + "/" + name
    }
    // the longest part of it that exists, with the links in it followed
    // (EvalSymlinks takes .. after a link as the target's parent), then
    // the parts that do not exist yet
    p, rest := name, ""
    for {
        if r, err := filepath.EvalSymlinks(p); err == nil {
            return filepath.Join(r, rest)
        }
        d, b := filepath.Split(strings.TrimRight(p, "/"))
        if d == "" || b == "" {
            return filepath.Clean(name)
        }
        rest = filepath.Join(b, rest)
        p = d
    }
}

// SYNONYM, MACRO, PRESERVE and RESTORE

// Synonym is a SET SYNONYM.
type Synonym struct {
    Name   string
    Min    int
    Def    string
    Linend string
}

// (SET SYNONYM ON|OFF is the view's: View.synonymOff)
var Synonyms []*Synonym // in the order they were made (a table in Icon)

// SynonymLookupView is synonymLookup for word encoded in view v's codec.
func SynonymLookupView(v *View, word string) *Synonym {
    return SynonymLookup(ToUTF8(v, word))
}

// SynonymLookup is the synonym UTF-8 word stands for, or nil.
func SynonymLookup(word string) *Synonym {
    word = strings.ToUpper(word)
    wn := utf8.RuneCountInString(word)
    ss := append([]*Synonym(nil), Synonyms...)
    sort.Slice(ss, func(i, j int) bool { return ss[i].Name < ss[j].Name })
    for _, s := range ss {
        if wn >= s.Min && wn <= utf8.RuneCountInString(s.Name) && strings.HasPrefix(s.Name, word) {
            return s
        }
    }
    return nil
}

// runSynonym runs synonym s with operands rest.
func runSynonym(v *View, s *Synonym, rest string) (string, bool) {
    if s == nil {
        return Failed()
    }
    def := FromUTF8Or(v, s.Def)
    linend := FromUTF8Or(v, s.Linend)
    var cmds []string
    if linend != "" {
        sc := utils.Scan(def)
        for !sc.AtEnd() {
            cmds = append(cmds, sc.FindOrEnd(linend))
            sc.Move(1)
        }
    } else {
        cmds = []string{def}
    }
    if utils.Trim(rest) != "" && len(cmds) > 0 {
        cmds[len(cmds)-1] += " " + rest
    }
    r := ""
    for _, c := range cmds {
        var ok bool
        r, ok = Command(v, c, false, "1")
        if !ok {
            return Failed()
        }
        if EndsEditing(r) {
            return r, true
        }
    }
    return r, true
}

// UPPERCAS, LOWERCAS, SHIFT, REFRESH, REPEAT

// OptTarget parses "[target]" (default 1).
func OptTarget(v *View, s string) (*Target, bool) {
    return TgtOptional(v, utils.Scan(s))
}
