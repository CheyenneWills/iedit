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

package main

import (
    "bytes"
    "context"
    "os"
    "os/exec"
    "sort"
    "strings"
    "sync"
    "syscall"
    "time"
    "unicode"
    "unicode/utf8"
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
    view     *View
    folded   []string
    last     *fzLastT
    lastfold bool
    root     string
    files    []string
    cands    []string
    exclude  []string
    exclSet  bool
    new      bool
}

var fz fzState

type fzLastT struct {
    q     string
    cands []int
}

// cmdFuzzy: FUZZY [text].
func cmdFuzzy(v *View, s string) (string, bool) {
    // (EXCLUDE in full: FUZZY EX looks for "EX", as FUZZY text does --
    // SET FUZZY, which takes no text, takes EX)
    if w := wordList(s); len(w) > 0 && upper(w[0]) == "EXCLUDE" {
        return setFuzzy(v, s)
    }
    fz.view = v
    fz.folded = nil
    fz.last = nil
    // (the title goes to the terminal as it is: the name is UTF-8 already)
    title := "Fuzzy: " + basePart(v.fname)
    r, ok := scrPicker(title, trimBoth(s), fuzzyItems, v.codec, "")
    if !ok {
        return succeed()
    }
    var l, c int
    sc := scan(r)
    d, _ := sc.Many(csDigits)
    l, _ = integer(d)
    sc.Match(",")
    c, _ = integer(sc.TabEnd())
    v.cur = l
    showSpan(v, c, 1) // (scrolled sideways to it if need be)
    v.cursor = dataCursor(v, l, c)
    return succeed()
}

type fzMatch struct {
    key int
    i   int
    pos []int
}

// fuzzyItems is the pick list items for query q.
func fuzzyItems(q string) []PickItem {
    v := fz.view
    lines := v.fd.lines
    width := len(itoa(len(lines))) + 1
    var res []PickItem
    if q == "" {
        for l := 1; l <= len(lines); l++ {
            res = append(res, PickItem{right(itoa(l), width), lines[l-1].text, nil, itoa(l) + ",1"})
        }
        return res
    }
    fold := !hasAny(csUcase, q)
    if fold && fz.folded == nil {
        fz.folded = make([]string, len(lines))
        for i, l := range lines {
            fz.folded[i] = lower(l.text)
        }
    }
    var cands []int
    useCands := fz.last != nil && strings.HasPrefix(q, fz.last.q) && fold == fz.lastfold
    if useCands {
        cands = fz.last.cands
    } else {
        for l := 1; l <= len(lines); l++ {
            cands = append(cands, l)
        }
    }
    var x []fzMatch
    for _, l := range cands {
        s := lines[l-1].text
        if fold {
            s = fz.folded[l-1]
        }
        if sc, pos, ok := fuzzyMatch(q, s, lines[l-1].text); ok {
            x = append(x, fzMatch{-sc*10000000 + l, l, pos})
        }
    }
    nl := []int{}
    for _, m := range x {
        nl = append(nl, m.i)
    }
    fz.last = &fzLastT{q, nl}
    fz.lastfold = fold
    sort.SliceStable(x, func(i, j int) bool { return x[i].key < x[j].key })
    for _, k := range x {
        res = append(res, PickItem{right(itoa(k.i), width), lines[k.i-1].text, k.pos,
            itoa(k.i) + "," + itoa(k.pos[0])})
    }
    return res
}

var fzWord = csLetters.Union(csDigits)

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
            score -= imin(i-pos[k-2]-1, 8)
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

func hasUpperUTF8(s string) bool {
    for _, r := range s {
        if unicode.IsUpper(r) {
            return true
        }
    }
    return false
}

// fuzzyMatchUTF8: does UTF-8 query q match UTF-8 text orig?  Returns the
// score and 1-based rune positions.
func fuzzyMatchUTF8(q, orig string, fold bool) (int, []int, bool) {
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
        k := upto(cs(q[i:i+1]), s, p)
        if k == 0 {
            return 0, nil, false
        }
        p = k + 1
    }
    i := p - 1
    pos := make([]int, len(q))
    for k := len(q); k >= 1; k-- {
        for ch(s, i) != q[k-1] {
            i--
        }
        pos[k-1] = i
        i--
    }
    score := fuzzyScore(pos, func(idx int) bool {
        return !fzWord.Has(ch(orig, idx-1)) ||
            (csUcase.Has(ch(orig, idx)) && csLcase.Has(ch(orig, idx-1)))
    })
    return score, pos, true
}

// IEDIT (PICK: choosing a file

// fuzzyFiles: IEDIT [pattern ...] (PICK.
func fuzzyFiles(v *View, s, opts, root string) (string, bool) {
    fz.view = v
    fz.new = false
    r, dropped, ok := fuzzyChoose(s, root)
    if !ok {
        return succeed()
    }
    if len(dropped) > 0 {
        return openDroppedFiles(v, dropped)
    }
    o := ""
    if opts != "" {
        o = " (" + opts
    }
    return ieditPath(v, fileidQuote(r)+o)
}

// fuzzyStart: the editor started with no file named, a directory, or
// -pick (patterns pats, as IEDIT's PICK has them: *.c, !*.o).
func fuzzyStart(pats, root string, nw bool) (string, []fileSpec, bool) {
    fz.view = nil
    fz.new = nw
    return fuzzyChoose(pats, root)
}

// fuzzyChoose is the pick list of the files below directory root.
func fuzzyChoose(s, root string) (string, []fileSpec, bool) {
    if root == "" || root == "." {
        fz.root = ""
    } else {
        fz.root = strings.TrimRight(root, "/") + "/"
    }
    for {
        fuzzyFind(s)
        r, dropped, ok := scrPickerWithDrop(fuzzyTitle(), "", fuzzyFileItems, nil, "edit it", true)
        if !ok {
            return "", nil, false
        }
        if len(dropped) > 0 {
            return "", dropped, true
        }
        if r == FZ_PARENT {
            fz.root = fuzzyParent(fz.root)
            continue
        }
        if r == "" {
            return r, nil, true
        }
        r = fz.root + r
        cwd, _ := os.Getwd()
        cwd += "/"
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
    d := canonical(r)
    if d == "/" {
        return "/"
    }
    d = dirOf(d)
    if d == "" || d == "/" {
        return fuzzyRel("/")
    }
    return fuzzyRel(d + "/")
}

// fuzzyRel is directory d (absolute, ending in /) from the current
// directory.
func fuzzyRel(d string) string {
    cwd, _ := os.Getwd()
    cwd += "/"
    if d == cwd {
        return ""
    }
    if strings.HasPrefix(d, cwd) {
        return d[len(cwd):]
    }
    if strings.HasPrefix(cwd, d) {
        n := strings.Count(cwd[len(d):], "/")
        return repl("../", n)
    }
    return d
}

// fuzzyFind finds the files below fz.root for patterns s.
func fuzzyFind(s string) {
    var inc []string
    exc := append([]string(nil), fuzzyExcludes()...)
    for _, p := range wordList(s) {
        if p[0] == '!' {
            exc = append(exc, p[1:])
        } else {
            inc = append(inc, p)
        }
    }
    fz.files = nil
    fz.last = nil
    // the files wanted: git's list in a git repository (what it tracks,
    // and the files it does not that it is not told to ignore), else the
    // directories walked; then the ones that are text
    cands, ok := fuzzyGitFiles(inc, exc)
    if !ok {
        fz.cands = nil
        fuzzyWalk("", inc, exc, 0, map[[2]uint64]bool{})
        cands = fz.cands
    }
    fz.files = fuzzyText(cands)
    if len(fz.files) > FZ_MAX_FILES {
        fz.files = fz.files[:FZ_MAX_FILES]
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
    name := basePart(path)
    return name != "" && name[0] != '.' && !fuzzyAnyPattern(exc, path+"/", name+"/")
}

// fuzzyAnyPattern: does one of patterns ps match the file at path (whose
// name is name)?
func fuzzyAnyPattern(ps []string, path, name string) bool {
    for _, p := range ps {
        if fuzzyPattern(p, path, name) {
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
    d := fz.root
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
    // each part of the path in turn)
    sort.Slice(l, func(i, j int) bool {
        a, b := strings.Split(l[i], "/"), strings.Split(l[j], "/")
        for k := 0; k < len(a) && k < len(b); k++ {
            if a[k] != b[k] {
                return a[k] < b[k]
            }
        }
        return len(a) < len(b)
    })
    if len(l) > FZ_MAX_FILES*4 {
        l = l[:FZ_MAX_FILES*4]
    }
    return l, true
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
            defer crashGuard()
            for i := range next {
                fi, err := os.Stat(fz.root + l[i])
                // (plain files only: opening a FIFO would wait for ever)
                ok[i] = err == nil && fi.Mode().IsRegular() && !fuzzyBinary(fz.root+l[i])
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
    if fz.root != "" {
        t += " in " + fz.root
    }
    if len(fz.files) >= FZ_MAX_FILES {
        t += " (the first " + itoa(FZ_MAX_FILES) + ")"
    }
    return t
}

// fuzzyExcludes is the SET FUZZY EXCLUDE patterns.
func fuzzyExcludes() []string {
    if !fz.exclSet {
        fz.exclude = []string{"*.o", "*.u", "*.so", "*.a", "*.pyc", "__pycache__/", "node_modules/"}
        fz.exclSet = true
    }
    return fz.exclude
}

// fuzzyWalk adds to fz.cands the files in directory dir below fz.root and
// those below it that are wanted (a link to a directory is followed, once:
// seen holds the directories walked, by device and inode).  False when
// there are as many as can be listed.
func fuzzyWalk(dir string, inc, exc []string, depth int, seen map[[2]uint64]bool) bool {
    d := fz.root + dir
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
            isd = isDir(fz.root + path)
        }
        if isd {
            if depth >= FZ_MAX_DEPTH || !fuzzyDirWanted(path, exc) {
                continue
            }
            if !fuzzyWalk(path+"/", inc, exc, depth+1, seen) {
                return false
            }
        } else if fuzzyWanted(path, inc, exc) {
            fz.cands = append(fz.cands, path)
            if len(fz.cands) >= FZ_MAX_FILES*4 {
                return false
            }
        }
    }
    return true
}

// fuzzyPattern: does wildcard pattern p match the file at path?
func fuzzyPattern(p, path, name string) bool {
    // (a directory's path ends in /, as a pattern for one does: src/build/)
    if strings.Contains(sub(p, 1, -1), "/") {
        return globMatch(p, path)
    }
    return globMatch(p, name)
}

// fuzzyBinary: does the file at path look binary?
func fuzzyBinary(path string) bool {
    f, err := os.Open(path)
    if err != nil {
        return true
    }
    b := make([]byte, 1024)
    n, _ := f.Read(b)
    f.Close()
    return bytes.IndexByte(b[:n], 0) >= 0
}

// fuzzyFileItems is the pick list items for file query q (UTF-8).
func fuzzyFileItems(q string) []PickItem {
    var res []PickItem
    newItem := PickItem{"", "(a new file, with no name)", nil, ""}
    if q == "" {
        if fz.new {
            res = append(res, newItem)
        }
        if it, ok := fuzzyParentItem(); ok {
            res = append(res, it)
        }
        for _, p := range fz.files {
            res = append(res, PickItem{"", p, nil, p})
        }
        return res
    }
    fold := !hasUpperUTF8(q)
    var cands []int
    if fz.last != nil && strings.HasPrefix(q, fz.last.q) && fold == fz.lastfold {
        cands = fz.last.cands
    } else {
        for i := 1; i <= len(fz.files); i++ {
            cands = append(cands, i)
        }
    }
    var x []fzMatch
    for _, i := range cands {
        p := fz.files[i-1]
        sc, pos, ok := fuzzyMatchUTF8(q, p, fold)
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
    fz.last = &fzLastT{q, nl}
    fz.lastfold = fold
    sort.SliceStable(x, func(i, j int) bool { return x[i].key < x[j].key })
    for _, k := range x {
        res = append(res, PickItem{"", fz.files[k.i-1], k.pos, fz.files[k.i-1]})
    }
    if fz.new {
        res = append(res, newItem)
    }
    if it, ok := fuzzyParentItem(); ok {
        res = append(res, it)
    }
    return res
}

// fuzzyParentItem is the pick list item for the directory above fz.root.
func fuzzyParentItem() (PickItem, bool) {
    r := fz.root
    if r == "" {
        r = "."
    }
    if fz.root == "/" || canonical(r) == "/" {
        return PickItem{}, false
    }
    p := fuzzyParent(fz.root)
    if p == "" {
        p = "."
    }
    return PickItem{"", "(the directory above: " + p + ")", nil, FZ_PARENT}, true
}

// Wildcards

// globMatch: does s match wildcard pattern p?
func globMatch(p, s string) bool { return globScan(p, s, 0) }

// globScan: does wildcard pattern p match all of s[i:]?
func globScan(p, s string, i int) bool {
    if p == "" {
        return i == len(s)
    }
    if strings.HasPrefix(p, "**") {
        for j := i; j <= len(s); j++ {
            if globScan(p[2:], s, j) {
                return true
            }
        }
        return false
    }
    switch p[0] {
    case '*':
        end := len(s)
        if k := strings.IndexByte(s[i:], '/'); k >= 0 {
            end = i + k
        }
        for j := i; j <= end; j++ {
            if globScan(p[1:], s, j) {
                return true
            }
        }
        return false
    case '?':
        if i < len(s) && s[i] != '/' {
            return globScan(p[1:], s, i+1)
        }
        return false
    case '[':
        if n := find("]", p, 3); n > 0 {
            set := globSet(p[1 : n-1])
            if i < len(s) && set.Has(s[i]) {
                return globScan(p[n:], s, i+1)
            }
            return false
        }
    }
    if i < len(s) && s[i] == p[0] {
        return globScan(p[1:], s, i+1)
    }
    return false
}

// globSet is the characters of a wildcard [set].
func globSet(s string) Cset {
    var c Cset
    neg := false
    if strings.HasPrefix(s, "!") || strings.HasPrefix(s, "^") {
        neg = true
        s = s[1:]
    }
    for i := 0; i < len(s); i++ {
        a := s[i]
        if i+2 < len(s)+0 && s[i+1] == '-' && i+2 < len(s) {
            c = c.Union(csRange(int(a), int(s[i+2])))
            i += 2
        } else {
            c = c.Union(cs(string([]byte{a})))
        }
    }
    if neg {
        return c.Not()
    }
    return c
}

// setFuzzy: FUZZY EXCLUDE [pattern ...].
func setFuzzy(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    if !abbrev(upper(w[0]), "EXCLUDE", 2) {
        return badOperand(v, s)
    }
    // (patterns for file names: UTF-8, as the names are)
    fz.exclude = nil
    for _, x := range w[1:] {
        fz.exclude = append(fz.exclude, toUTF8(v, x))
    }
    fz.exclSet = true
    return succeed()
}

func qFuzzy(v *View, a string) (*QRes, bool) {
    return qr("FUZZY", "EXCLUDE", strings.Join(fuzzyExcludes(), " "))
}

// dirFiles is the names of the files in directory d (not . or ..).
func dirFiles(d string) []string {
    es, err := os.ReadDir(d)
    if err != nil {
        return nil
    }
    var r []string
    for _, e := range es {
        r = append(r, e.Name())
    }
    return r
}
