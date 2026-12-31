// FUZZY and IEDIT (PICK: choosing a line, or a file, from a pick list.
//
// FUZZY [text] shows a pick list over the screen of the lines
// that have the letters typed, in order but not necessarily together,
// best first.  Enter makes the chosen line current.  The case of letters
// is ignored unless the query has a capital letter.
//
// IEDIT [pattern ...] (PICK does the same with the names of the files in
// the current directory and those below it; Enter edits the one chosen.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package fuzzy

import (
    "bytes"
    "context"
    "io"
    "os"
    "os/exec"
    "sort"
    "strings"
    "sync"
    "syscall"
    "time"
    "unicode"
    "unicode/utf8"

    "iedit/internal/commands"
    "iedit/internal/config"
    "iedit/internal/editor"
    "iedit/internal/screen"
    "iedit/internal/utils"
)

const (
    FZ_MAX_FILES = 5000
    FZ_PARENT    = "\x00parent"
    FZ_MAX_DEPTH = 20
)

// fzState is what the fuzzy finder keeps: the view whose lines it is
// searching (nil choosing a file) and those lines folded to lower case,
// the last search (to narrow its matches as more is typed) and whether
// it ignored case; choosing a file: the directory searched, the files
// found below it (cands: before the binary ones are taken out), SET
// FUZZY EXCLUDE's patterns (and whether they are set yet), and whether
// a new file with no name is offered.
type fzState struct {
    View     *editor.View
    folded   []string
    Last     *fzLastT
    lastfold bool
    Root     string
    Files    []string
    cands    []string
    exclude  []string
    exclSet  bool
    new      bool
}

var Fz fzState

type fzLastT struct {
    q     string
    cands []int
}

// CmdFuzzy: FUZZY [text].
func CmdFuzzy(v *editor.View, s string) (string, bool) {
    // (EXCLUDE in full: FUZZY EX looks for "EX", as FUZZY text does --
    // SET FUZZY, which takes no text, takes EX)
    if w := editor.WordList(s); len(w) > 0 && utils.Upper(w[0]) == "EXCLUDE" {
        return SetFuzzy(v, s)
    }
    Fz.View = v
    Fz.folded = nil
    Fz.Last = nil
    // (the title goes to the terminal as it is: the name is UTF-8 already)
    title := "Fuzzy: " + editor.BasePart(v.Fname)
    r, ok := screen.Picker(title, utils.TrimBoth(s), fuzzyItems, v.Codec, "")
    if !ok {
        return editor.Succeed()
    }
    var l, c int
    sc := utils.Scan(r)
    d, _ := sc.Many(utils.CsDigits)
    l, _ = utils.Integer(d)
    sc.Match(",")
    c, _ = utils.Integer(sc.TabEnd())
    v.Cur = l
    editor.ShowSpan(v, c, 1) // (scrolled sideways to it if need be)
    v.Cursor = editor.DataCursor(v, l, c)
    return editor.Succeed()
}

type fzMatch struct {
    key int
    i   int
    pos []int
}

// fuzzyItems is the pick list items for query q.
func fuzzyItems(q string) []screen.PickItem {
    v := Fz.View
    lines := v.Fd.Lines
    width := len(utils.Itoa(len(lines))) + 1
    var res []screen.PickItem
    if q == "" {
        for l := 1; l <= len(lines); l++ {
            res = append(res, screen.PickItem{Label: utils.Right(utils.Itoa(l), width), Text: lines[l-1].Text, Pos: nil, Value: utils.Itoa(l) + ",1"})
        }
        return res
    }
    fold := !utils.HasAny(utils.CsUcase, q)
    if fold && Fz.folded == nil {
        Fz.folded = make([]string, len(lines))
        for i, l := range lines {
            Fz.folded[i] = utils.Lower(l.Text)
        }
    }
    var cands []int
    useCands := Fz.Last != nil && strings.HasPrefix(q, Fz.Last.q) && fold == Fz.lastfold
    if useCands {
        cands = Fz.Last.cands
    } else {
        for l := 1; l <= len(lines); l++ {
            cands = append(cands, l)
        }
    }
    var x []fzMatch
    for _, l := range cands {
        s := lines[l-1].Text
        if fold {
            s = Fz.folded[l-1]
        }
        if sc, pos, ok := fuzzyMatch(q, s, lines[l-1].Text); ok {
            x = append(x, fzMatch{-sc*10000000 + l, l, pos})
        }
    }
    nl := []int{}
    for _, m := range x {
        nl = append(nl, m.i)
    }
    Fz.Last = &fzLastT{q, nl}
    Fz.lastfold = fold
    sort.SliceStable(x, func(i, j int) bool { return x[i].key < x[j].key })
    for _, k := range x {
        res = append(res, screen.PickItem{Label: utils.Right(utils.Itoa(k.i), width), Text: lines[k.i-1].Text, Pos: k.pos,
            Value: utils.Itoa(k.i) + "," + utils.Itoa(k.pos[0])})
    }
    return res
}

var fzWord = utils.CsLetters.Union(utils.CsDigits)

// fuzzyScore is how good a fuzzy match is, its characters at positions
// pos: higher for characters next to each other and at word boundaries
// (isBoundary).
func fuzzyScore(pos []int, isBoundary func(int) bool) int {
    score := 0
    for k := 1; k <= len(pos); k++ {
        i := pos[k-1]
        score += 16
        if k > 1 && i == pos[k-2]+1 {
            score += 12
        } else if k > 1 {
            score -= utils.Imin(i-pos[k-2]-1, 8)
        }
        if i == 1 || isBoundary(i) {
            score += 10
        }
    }
    if len(pos) > 0 && pos[0] == 1 {
        score += 8
    }
    return score
}

func HasUpperUTF8(s string) bool {
    for _, r := range s {
        if unicode.IsUpper(r) {
            return true
        }
    }
    return false
}

// MatchUTF8: does UTF-8 query q match UTF-8 text orig?  Returns the
// score and 1-based rune positions.
func MatchUTF8(q, orig string, fold bool) (int, []int, bool) {
    qr := []rune(q)
    if len(qr) == 0 {
        return 0, nil, true
    }
    or := []rune(orig)
    sr := or
    if fold {
        for i, r := range qr {
            qr[i] = unicode.ToLower(r)
        }
        sr = make([]rune, len(or))
        for i, r := range or {
            sr[i] = unicode.ToLower(r)
        }
    }
    p := 0
    for _, rc := range qr {
        found := false
        for p < len(sr) {
            if sr[p] == rc {
                found = true
                p++
                break
            }
            p++
        }
        if !found {
            return 0, nil, false
        }
    }
    i := p - 1
    pos := make([]int, len(qr))
    for k := len(qr) - 1; k >= 0; k-- {
        for sr[i] != qr[k] {
            i--
        }
        pos[k] = i + 1
        i--
    }
    isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
    score := fuzzyScore(pos, func(idx int) bool {
        prev, cur := or[idx-2], or[idx-1]
        return !isWord(prev) || (unicode.IsUpper(cur) && unicode.IsLower(prev))
    })
    return score, pos, true
}

// fuzzyMatch: does query q match line text s?  Returns the score and the
// positions.
func fuzzyMatch(q, s, orig string) (int, []int, bool) {
    p := 1
    for i := 0; i < len(q); i++ {
        k := utils.Upto(utils.Cs(q[i:i+1]), s, p)
        if k == 0 {
            return 0, nil, false
        }
        p = k + 1
    }
    i := p - 1
    pos := make([]int, len(q))
    for k := len(q); k >= 1; k-- {
        for utils.Ch(s, i) != q[k-1] {
            i--
        }
        pos[k-1] = i
        i--
    }
    score := fuzzyScore(pos, func(idx int) bool {
        return !fzWord.Has(utils.Ch(orig, idx-1)) ||
            (utils.CsUcase.Has(utils.Ch(orig, idx)) && utils.CsLcase.Has(utils.Ch(orig, idx-1)))
    })
    return score, pos, true
}

// IEDIT (PICK: choosing a file

// Files: IEDIT [pattern ...] (PICK.
func Files(v *editor.View, s, opts, root string) (string, bool) {
    Fz.View = v
    Fz.new = false
    r, dropped, ok := fuzzyChoose(s, root)
    if !ok {
        return editor.Succeed()
    }
    if len(dropped) > 0 {
        return screen.OpenDroppedFiles(v, dropped)
    }
    o := ""
    if opts != "" {
        o = " (" + opts
    }
    return commands.IeditPath(v, commands.FileidQuote(r)+o)
}

// Start: the editor started with no file named, a directory, or
// -pick (patterns pats, as IEDIT's PICK has them: *.c, !*.o).
func Start(pats, root string, nw bool) (string, []editor.FileSpec, bool) {
    Fz.View = nil
    Fz.new = nw
    return fuzzyChoose(pats, root)
}

// fuzzyChoose is the pick list of the files below directory root.
func fuzzyChoose(s, root string) (string, []editor.FileSpec, bool) {
    if root == "" || root == "." {
        Fz.Root = ""
    } else {
        Fz.Root = strings.TrimRight(root, "/") + "/"
    }
    for {
        fuzzyFind(s)
        r, dropped, ok := screen.PickerWithDrop(fuzzyTitle(), "", FileItems, nil, "edit it", true)
        if !ok {
            return "", nil, false
        }
        if len(dropped) > 0 {
            return "", dropped, true
        }
        if r == FZ_PARENT {
            Fz.Root = fuzzyParent(Fz.Root)
            continue
        }
        if r == "" {
            return r, nil, true
        }
        r = Fz.Root + r
        cwd, _ := os.Getwd()
        cwd = strings.TrimSuffix(cwd, "/") + "/" // (not // at the root)
        if strings.HasPrefix(r, cwd) {
            return r[len(cwd):], nil, true
        }
        return r, nil, true
    }
}

// fuzzyParent is the directory above directory root.
func fuzzyParent(root string) string {
    r := root
    if r == "" {
        r = "."
    }
    d := editor.Canonical(r)
    if d == "/" {
        return "/"
    }
    d = utils.DirOf(d)
    if d == "" || d == "/" {
        return fuzzyRel("/")
    }
    return fuzzyRel(d + "/")
}

// fuzzyRel is directory d (absolute, ending in /) from the current
// directory.
func fuzzyRel(d string) string {
    cwd, _ := os.Getwd()
    cwd = strings.TrimSuffix(cwd, "/") + "/" // (not // at the root)
    if d == cwd {
        return ""
    }
    if strings.HasPrefix(d, cwd) {
        return d[len(cwd):]
    }
    if strings.HasPrefix(cwd, d) {
        n := strings.Count(cwd[len(d):], "/")
        return utils.Repl("../", n)
    }
    return d
}

// fuzzyFind finds the files below fz.root for patterns s.
func fuzzyFind(s string) {
    var inc []string
    exc := append([]string(nil), fuzzyExcludes()...)
    for _, p := range editor.WordList(s) {
        if p[0] == '!' {
            exc = append(exc, p[1:])
        } else {
            inc = append(inc, p)
        }
    }
    Fz.Files = nil
    Fz.Last = nil
    // the files wanted: git's list in a git repository (what it tracks,
    // and the files it does not that it is not told to ignore), else the
    // directories walked; then the ones that are text
    cands, ok := fuzzyGitFiles(inc, exc)
    if !ok {
        Fz.cands = nil
        fuzzyWalk("", inc, exc, 0, map[[2]uint64]bool{})
        cands = Fz.cands
    }
    Fz.Files = fuzzyText(cands)
    if len(Fz.Files) > FZ_MAX_FILES {
        Fz.Files = Fz.Files[:FZ_MAX_FILES]
    }
}

// fuzzyWanted: is the file at path (below fz.root; its parts are its
// directories and its name) wanted -- in no hidden directory, and none of
// its directories nor itself left out by exc, and (if there are any)
// taken in by inc?
func fuzzyWanted(path string, inc, exc []string) bool {
    parts := strings.Split(path, "/")
    for i := range parts[:len(parts)-1] {
        if !fuzzyDirWanted(strings.Join(parts[:i+1], "/"), exc) {
            return false
        }
    }
    name := parts[len(parts)-1]
    if fuzzyAnyPattern(exc, path, name) {
        return false
    }
    return len(inc) == 0 || fuzzyAnyPattern(inc, path, name)
}

// fuzzyDirWanted: is the directory at path (below fz.root) to be looked in
// -- not hidden, and not left out by exc?
func fuzzyDirWanted(path string, exc []string) bool {
    name := editor.BasePart(path)
    return name != "" && name[0] != '.' && !fuzzyAnyPattern(exc, path+"/", name+"/")
}

// fuzzyAnyPattern: does one of patterns ps match the file at path (whose
// name is name)?
func fuzzyAnyPattern(ps []string, path, name string) bool {
    for _, p := range ps {
        if Pattern(p, path, name) {
            return true
        }
    }
    return false
}

// fzGitWait is how long git ls-files is waited for.
const fzGitWait = 10 * time.Second

// fuzzyGitFiles is the files below fz.root git knows of -- tracked, and not
// tracked but not ignored -- that are wanted, in the order walking the
// directories gives; false if fz.root is not in a git repository.
func fuzzyGitFiles(inc, exc []string) ([]string, bool) {
    d := Fz.Root
    if d == "" {
        d = "."
    }
    // (not waited for for ever: a slow file system or a huge tree falls
    // back to walking the directories)
    ctx, cancel := context.WithTimeout(context.Background(), fzGitWait)
    defer cancel()
    out, err := exec.CommandContext(ctx, "git", "-C", d, "ls-files", "-z", "--cached", "--others",
        "--exclude-standard").Output()
    if err != nil {
        return nil, false
    }
    var l []string
    seen := map[string]bool{}
    for _, p := range strings.Split(string(out), "\x00") {
        if p != "" && !seen[p] && fuzzyWanted(p, inc, exc) {
            seen[p] = true
            l = append(l, p)
        }
    }
    // (a directory's files where the directory comes in its own one: by
    // each part of the path in turn -- as the paths with / made NUL,
    // below every other byte, compare; git's names have no NUL)
    l = PathSort(l)
    if len(l) > FZ_MAX_FILES*4 {
        l = l[:FZ_MAX_FILES*4]
    }
    return l, true
}

// PathSort is paths l sorted by each part of the path in turn (a/b
// before a.b, a before a/b).
func PathSort(l []string) []string {
    keys := make(map[string]string, len(l))
    for _, p := range l {
        keys[p] = strings.ReplaceAll(p, "/", "\x00")
    }
    sort.Slice(l, func(i, j int) bool { return keys[l[i]] < keys[l[j]] })
    return l
}

// fuzzyText is the files of l (below fz.root) that are text files: not
// binary, not directories, still there.  Several at once, in l's order.
func fuzzyText(l []string) []string {
    ok := make([]bool, len(l))
    next := make(chan int)
    var wg sync.WaitGroup
    for w := 0; w < 8; w++ {
        wg.Add(1)
        go func() {
            defer wg.Done()
            defer editor.CrashGuard()
            for i := range next {
                ok[i] = !Binary(Fz.Root + l[i])
            }
        }()
    }
    for i := range l {
        next <- i
    }
    close(next)
    wg.Wait()
    var r []string
    for i, x := range ok {
        if x {
            r = append(r, l[i])
        }
    }
    return r
}

func fuzzyTitle() string {
    t := "Files"
    if Fz.Root != "" {
        t += " in " + Fz.Root
    }
    if len(Fz.Files) >= FZ_MAX_FILES {
        t += " (the first " + utils.Itoa(FZ_MAX_FILES) + ")"
    }
    return t
}

// fuzzyExcludes is the SET FUZZY EXCLUDE patterns.
func fuzzyExcludes() []string {
    if !Fz.exclSet {
        Fz.exclude = []string{"*.o", "*.u", "*.so", "*.a", "*.pyc", "__pycache__/", "node_modules/"}
        Fz.exclSet = true
    }
    return Fz.exclude
}

// fuzzyWalk adds to fz.cands the files in directory dir below fz.root and
// those below it that are wanted (a link to a directory is followed, once:
// seen holds the directories walked, by device and inode).  False when
// there are as many as can be listed.
func fuzzyWalk(dir string, inc, exc []string, depth int, seen map[[2]uint64]bool) bool {
    d := Fz.Root + dir
    if d == "" {
        d = "."
    }
    if fi, err := os.Stat(d); err == nil {
        if st, ok := fi.Sys().(*syscall.Stat_t); ok {
            k := [2]uint64{uint64(st.Dev), st.Ino}
            if seen[k] {
                return true
            }
            seen[k] = true
        }
    }
    es, err := os.ReadDir(d)
    if err != nil {
        return true
    }
    for _, e := range es { // (sorted by name)
        name := e.Name()
        path := dir + name
        isd := e.IsDir()
        if e.Type()&os.ModeSymlink != 0 {
            isd = config.IsDir(Fz.Root + path)
        }
        if isd {
            if depth >= FZ_MAX_DEPTH || !fuzzyDirWanted(path, exc) {
                continue
            }
            if !fuzzyWalk(path+"/", inc, exc, depth+1, seen) {
                return false
            }
        } else if fuzzyWanted(path, inc, exc) {
            Fz.cands = append(Fz.cands, path)
            if len(Fz.cands) >= FZ_MAX_FILES*4 {
                return false
            }
        }
    }
    return true
}

// Pattern: does wildcard pattern p match the file at path?
func Pattern(p, path, name string) bool {
    // (a directory's path ends in /, as a pattern for one does: src/build/)
    if strings.Contains(utils.Sub(p, 1, -1), "/") {
        return GlobMatch(p, path)
    }
    return GlobMatch(p, name)
}

// Binary: does the file at path look binary -- or is it not a plain
// file, or not readable?
func Binary(path string) bool {
    // (opened without waiting, and looked at once open: a FIFO, even one
    // put there since, would wait for ever)
    f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
    if err != nil {
        return true
    }
    defer f.Close()
    if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
        return true
    }
    b := make([]byte, 1024)
    n, err := f.Read(b)
    if err != nil && n == 0 && err != io.EOF {
        return true
    }
    return bytes.IndexByte(b[:n], 0) >= 0
}

// FileItems is the pick list items for file query q (UTF-8).
func FileItems(q string) []screen.PickItem {
    var res []screen.PickItem
    newItem := screen.PickItem{Label: "", Text: "(a new file, with no name)", Pos: nil, Value: ""}
    if q == "" {
        if Fz.new {
            res = append(res, newItem)
        }
        if it, ok := fuzzyParentItem(); ok {
            res = append(res, it)
        }
        for _, p := range Fz.Files {
            res = append(res, screen.PickItem{Label: "", Text: p, Pos: nil, Value: p})
        }
        return res
    }
    fold := !HasUpperUTF8(q)
    var cands []int
    if Fz.Last != nil && strings.HasPrefix(q, Fz.Last.q) && fold == Fz.lastfold {
        cands = Fz.Last.cands
    } else {
        for i := 1; i <= len(Fz.Files); i++ {
            cands = append(cands, i)
        }
    }
    var x []fzMatch
    for _, i := range cands {
        p := Fz.Files[i-1]
        sc, pos, ok := MatchUTF8(q, p, fold)
        if !ok {
            continue
        }
        base := 0
        if k := strings.LastIndex(p, "/"); k >= 0 {
            base = utf8.RuneCountInString(p[:k+1])
        }
        for _, k := range pos {
            if k > base {
                sc += 4
            }
        }
        x = append(x, fzMatch{-sc*10000000 + i, i, pos})
    }
    nl := []int{}
    for _, m := range x {
        nl = append(nl, m.i)
    }
    Fz.Last = &fzLastT{q, nl}
    Fz.lastfold = fold
    sort.SliceStable(x, func(i, j int) bool { return x[i].key < x[j].key })
    for _, k := range x {
        res = append(res, screen.PickItem{Label: "", Text: Fz.Files[k.i-1], Pos: k.pos, Value: Fz.Files[k.i-1]})
    }
    if Fz.new {
        res = append(res, newItem)
    }
    if it, ok := fuzzyParentItem(); ok {
        res = append(res, it)
    }
    return res
}

// fuzzyParentItem is the pick list item for the directory above fz.root.
func fuzzyParentItem() (screen.PickItem, bool) {
    r := Fz.Root
    if r == "" {
        r = "."
    }
    if Fz.Root == "/" || editor.Canonical(r) == "/" {
        return screen.PickItem{}, false
    }
    p := fuzzyParent(Fz.Root)
    if p == "" {
        p = "."
    }
    return screen.PickItem{Label: "", Text: "(the directory above: " + p + ")", Pos: nil, Value: FZ_PARENT}, true
}

// Wildcards

// GlobMatch: does s match wildcard pattern p?
func GlobMatch(p, s string) bool {
    g := globber{p: p, s: s, seen: map[[2]int]bool{}}
    return g.scan(0, 0)
}

// globber matches wildcard pattern p against s, remembering the places
// (pattern, string) found not to match: each * tries every place after
// it, and without that, *a*a*a... would try them all again and again.
type globber struct {
    p, s string
    seen map[[2]int]bool
}

// scan: does the pattern from k match all of s from i?
func (g *globber) scan(k, i int) bool {
    key := [2]int{k, i}
    if g.seen[key] {
        return false
    }
    ok := g.scan1(k, i)
    if !ok {
        g.seen[key] = true
    }
    return ok
}

// scan1 is scan without its memory of what failed: ** any run of
// characters, * any run but /, ? one character but /, [set] one of the
// set's, anything else itself.
func (g *globber) scan1(k, i int) bool {
    p, s := g.p[k:], g.s
    if p == "" {
        return i == len(s)
    }
    if strings.HasPrefix(p, "**") {
        for j := i; j <= len(s); j++ {
            if g.scan(k+2, j) {
                return true
            }
        }
        return false
    }
    switch p[0] {
    case '*':
        end := len(s)
        if n := strings.IndexByte(s[i:], '/'); n >= 0 {
            end = i + n
        }
        for j := i; j <= end; j++ {
            if g.scan(k+1, j) {
                return true
            }
        }
        return false
    case '?':
        return i < len(s) && s[i] != '/' && g.scan(k+1, i+1)
    case '[':
        // (a ] first in the set, or after its ! or ^, is one of its
        // characters; a set matches no /, as ? does not)
        from := 3
        if len(p) > 1 && (p[1] == '!' || p[1] == '^') {
            from = 4
        }
        if n := utils.Find("]", p, from); n > 0 {
            set := globSet(p[1 : n-1])
            return i < len(s) && s[i] != '/' && set.Has(s[i]) && g.scan(k+n, i+1)
        }
    }
    return i < len(s) && s[i] == p[0] && g.scan(k+1, i+1)
}

// globSet is the characters of a wildcard [set].
func globSet(s string) utils.Cset {
    var c utils.Cset
    neg := false
    if strings.HasPrefix(s, "!") || strings.HasPrefix(s, "^") {
        neg = true
        s = s[1:]
    }
    for i := 0; i < len(s); i++ {
        a := s[i]
        if i+2 < len(s)+0 && s[i+1] == '-' && i+2 < len(s) {
            c = c.Union(utils.CsRange(int(a), int(s[i+2])))
            i += 2
        } else {
            c = c.Union(utils.Cs(string([]byte{a})))
        }
    }
    if neg {
        return c.Not()
    }
    return c
}

// SetFuzzy: FUZZY EXCLUDE [pattern ...].
func SetFuzzy(v *editor.View, s string) (string, bool) {
    w := editor.WordList(s)
    if len(w) == 0 {
        return editor.MissingOperand(v)
    }
    if !utils.Abbrev(utils.Upper(w[0]), "EXCLUDE", 2) {
        return editor.BadOperand(v, s)
    }
    // (patterns for file names: UTF-8, as the names are)
    Fz.exclude = nil
    for _, x := range w[1:] {
        Fz.exclude = append(Fz.exclude, editor.ToUTF8(v, x))
    }
    Fz.exclSet = true
    return editor.Succeed()
}

func QFuzzy(v *editor.View, a string) (*editor.QRes, bool) {
    return editor.Qr("FUZZY", "EXCLUDE", strings.Join(fuzzyExcludes(), " "))
}

func init() { commands.FuzzyFiles = Files }
