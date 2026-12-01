// Spelling: SET SPELL and the SPELL command.
//
// With SET SPELL ON (or ALL) words spelled wrongly are marked in the SPELL
// color.  The words are checked by a spelling program of the system's --
// aspell, else hunspell, or the one $IEDIT_SPELLER names -- run in its
// pipe mode (-a, which both have from ispell): one word to a line, sent as
// "^word"; the answer is "*" (or "+ root", "-") for a word it knows, "&
// word n offset: suggestion, ..." or "# word offset" for one it does not,
// then an empty line.  No dictionary comes with the editor: the system's
// are used.
//
// A goroutine for each speller (one for each language) writes the words
// and reads the answers, so a speller that is slow or stuck never stops
// the editor; what it learns is kept for every word, and spellWake tells
// the event loop to show it.  The screen asks only for the words of the
// lines it shows: the first time, they are marked a moment later.
//
// Which words: with ON, the text of the classes the file's grammar lists
// on its "spell" line (TEXT for what no rule colors: Markdown's says
// TEXT COMMENT KEYWORD ..., leaving out its code), else its COMMENT and
// STRING; SET SPELLCLASS syntax class ... sets them instead.  A file of
// no language is checked throughout, and so is every file with ALL.  A word is letters (with ' inside it), and is passed over
// if it is in upper case or mixed case (HTTP, camelCase), next to a
// digit, or part of a path, address or file name (src/main.c, a@b,
// http://..., README.md).
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "bufio"
    "io"
    "os"
    "os/exec"
    "path/filepath"
    "strings"
    "sync"
    "syscall"
    "time"
    "unicode"
    "unicode/utf8"
)

// SPELL_WAIT is how long a command (SPELL NEXT ...) waits for the
// speller's answers, and SET SPELL ON for it to start.
const SPELL_WAIT = 3 * time.Second

var (
    spellWake    = make(chan struct{}, 1)
    spellers     = map[string]*Speller{} // by language ("": the speller's own default)
    spellIgnored = map[string]bool{}     // SPELL IGNORE: for this session
)

// Speller is a spelling program the editor talks to.
type Speller struct {
    lang  string
    prog  string
    cmd   *exec.Cmd
    in    io.WriteCloser
    out   *bufio.Reader
    errs  *tailBuffer
    req   chan []string
    ready chan bool // (one value: whether it started)

    mu      sync.Mutex
    known   map[string]*SpellWord
    pending map[string]bool
    dead    bool
    why     string

    stopped bool // (the main goroutine's: stop has been called)

    waited sync.Once // (cmd.Wait called once: by run or by stop)
}

// wait waits for the spelling program to end (once, whoever asks).
func (s *Speller) wait() { s.waited.Do(func() { s.cmd.Wait() }) }

// SpellWord is what the speller said of a word.
type SpellWord struct {
    bad  bool
    sugg []string
}

// spellNotify tells the event loop the speller has answered (from its
// goroutine).
func spellNotify() {
    select {
    case spellWake <- struct{}{}:
    default:
    }
}

// spellProgram is the spelling program to run: $IEDIT_SPELLER, else
// aspell, else hunspell; "" if there is none.
func spellProgram() string {
    if p := os.Getenv("IEDIT_SPELLER"); p != "" {
        return p
    }
    for _, p := range []string{"aspell", "hunspell"} {
        if _, err := exec.LookPath(p); err == nil {
            return p
        }
    }
    return ""
}

// spellArgs is the arguments for program prog, for language lang.
func spellArgs(prog, lang string) []string {
    if strings.Contains(filepath.Base(prog), "hunspell") {
        a := []string{"-a", "-i", "utf-8"}
        if lang != "" {
            a = append(a, "-d", lang)
        }
        return a
    }
    a := []string{"-a", "--encoding=utf-8"}
    if lang != "" {
        a = append(a, "--lang="+lang)
    }
    return a
}

// spellerFor is the running speller for language lang, started if need be;
// it fails (with why) if there is none.
func spellerFor(lang string) (*Speller, string, bool) {
    if s := spellers[lang]; s != nil {
        s.mu.Lock()
        dead, why := s.dead, s.why
        s.mu.Unlock()
        if !dead {
            return s, "", true
        }
        return nil, why, false
    }
    prog := spellProgram()
    if prog == "" {
        return nil, "no spelling program: install aspell or hunspell", false
    }
    s := &Speller{lang: lang, prog: prog, errs: &tailBuffer{}, req: make(chan []string, 64),
        ready: make(chan bool, 1), known: map[string]*SpellWord{}, pending: map[string]bool{}}
    s.cmd = exec.Command(prog, spellArgs(prog, lang)...)
    s.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
    s.cmd.Stderr = s.errs
    in, err1 := s.cmd.StdinPipe()
    out, err2 := s.cmd.StdoutPipe()
    if err1 != nil || err2 != nil {
        if err1 == nil {
            in.Close()
        }
        return nil, "the spelling program could not be started", false
    }
    if err := s.cmd.Start(); err != nil {
        return nil, "the spelling program could not be started: " + prog, false
    }
    s.in, s.out = in, bufio.NewReader(out)
    spellers[lang] = s
    go s.run()
    // (it starts, or says why not -- a language it has no dictionary
    // for -- straight away)
    select {
    case ok := <-s.ready:
        if !ok {
            s.mu.Lock()
            why := s.why
            s.mu.Unlock()
            return nil, why, false
        }
    case <-time.After(SPELL_WAIT):
        s.fail("the spelling program did not start")
        s.stop()
        return nil, "the spelling program did not start", false
    }
    return s, "", true
}

// run is the speller's goroutine: the words asked for, checked one by one.
func (s *Speller) run() {
    defer crashGuard()
    line, err := s.out.ReadString('\n')
    if err != nil || !strings.HasPrefix(line, "@(#)") {
        // (what it said on its standard error -- "no word lists for the
        // language" -- is all read once it has been waited for)
        if err != nil {
            s.wait()
        }
        s.fail("")
        s.ready <- false
        return
    }
    s.ready <- true
    for words := range s.req {
        for _, w := range words {
            if a, ok := strings.CutPrefix(w, "\x00ADD"); ok {
                // (SPELL ADD: "*word" puts it in the personal dictionary,
                // "#" saves that; neither is answered)
                if _, err := io.WriteString(s.in, "*"+a+"\n#\n"); err != nil {
                    s.fail("")
                    return
                }
                continue
            }
            if _, err := io.WriteString(s.in, "^"+w+"\n"); err != nil {
                s.fail("")
                return
            }
            r := &SpellWord{}
            for {
                l, err := s.out.ReadString('\n')
                if err != nil {
                    s.fail("")
                    return
                }
                l = strings.TrimRight(l, "\r\n")
                if l == "" {
                    break
                }
                switch l[0] {
                case '&', '?':
                    r.bad = true
                    if i := strings.Index(l, ": "); i >= 0 {
                        r.sugg = strings.Split(l[i+2:], ", ")
                    }
                case '#':
                    r.bad = true
                }
            }
            s.mu.Lock()
            s.known[w] = r
            delete(s.pending, w)
            s.mu.Unlock()
        }
        spellNotify()
    }
}

// fail marks the speller dead: why, else the last of what it wrote on its
// standard error, else that it ended.
func (s *Speller) fail(why string) {
    if why == "" {
        if l := s.errs.lines(); len(l) > 0 {
            why = strings.TrimSpace(l[len(l)-1])
        }
        if why == "" {
            why = "the spelling program ended"
        }
    }
    s.mu.Lock()
    s.dead = true
    if s.why == "" {
        s.why = why
    }
    s.mu.Unlock()
    spellNotify()
}

// want asks for words not known yet (from the main goroutine).
func (s *Speller) want(words []string) {
    s.mu.Lock()
    if s.dead {
        s.mu.Unlock()
        return
    }
    var nw []string
    for _, w := range words {
        if s.known[w] == nil && !s.pending[w] {
            s.pending[w] = true
            nw = append(nw, w)
        }
    }
    s.mu.Unlock()
    if len(nw) == 0 {
        return
    }
    select {
    case s.req <- nw:
    default:
        // (too much asked for at once: asked again when next shown)
        s.mu.Lock()
        for _, w := range nw {
            delete(s.pending, w)
        }
        s.mu.Unlock()
    }
}

// lookup is what the speller said of word w, if it has said.
func (s *Speller) lookup(w string) (*SpellWord, bool) {
    s.mu.Lock()
    defer s.mu.Unlock()
    r := s.known[w]
    return r, r != nil
}

// await asks for words and waits (at most until deadline) for the answers.
func (s *Speller) await(words []string, deadline time.Time) bool {
    s.want(words)
    for {
        s.mu.Lock()
        done, dead := true, s.dead
        for _, w := range words {
            if s.known[w] == nil {
                done = false
                break
            }
        }
        s.mu.Unlock()
        if done {
            return true
        }
        if dead || time.Now().After(deadline) {
            return false
        }
        time.Sleep(2 * time.Millisecond)
    }
}

// stop ends the speller: its input closed (it ends at end of file), and
// its process group ended if it has not after a second.
func (s *Speller) stop() {
    if s.stopped {
        return
    }
    s.stopped = true
    s.mu.Lock()
    s.dead = true
    if s.why == "" {
        s.why = "stopped"
    }
    s.mu.Unlock()
    close(s.req) // (safe: dead is set first, and only the main goroutine sends)
    s.in.Close()
    pid := s.cmd.Process.Pid
    done := make(chan struct{})
    go func() {
        defer crashGuard()
        s.wait()
        close(done)
    }()
    go func() {
        defer crashGuard()
        select {
        case <-done:
        case <-time.After(time.Second):
            syscall.Kill(-pid, syscall.SIGKILL)
        }
    }()
}

// spellInit: no spellers, nothing set or ignored.
func spellInit() {
    spellShutdown()
    spellClassSet = map[string][]string{}
    spellIgnored = map[string]bool{}
    spellNoted = map[string]bool{}
}

// spellShutdown stops every speller (when the editor ends): TERM at once
// as well, the editor not staying the second stop gives it.
func spellShutdown() {
    for k, s := range spellers {
        s.stop()
        syscall.Kill(-s.cmd.Process.Pid, syscall.SIGTERM)
        delete(spellers, k)
    }
}

// Words

// SWord is a word of a line: its column, its length in columns, and its
// text in UTF-8.
type SWord struct {
    col, n int
    w      string
}

// spellRune is the character internal byte b of view v stands for (0 if
// none: a tab's filler, or a character the file has no letter for).
func spellRune(v *View, b byte) rune {
    if b < 128 {
        return rune(b)
    }
    switch v.codec.kind {
    case "UTF8":
        if s, ok := v.codec.dec[b]; ok {
            r, _ := utf8.DecodeRuneInString(s)
            return r
        }
    case "LATIN1":
        if b != TAB_FILL[0] || v.codec.ff {
            return rune(b)
        }
    }
    return 0
}

// spellClassSet: SET SPELLCLASS, by syntax name.
var spellClassSet = map[string][]string{}

// spellClasses is the classes checked in a file of syntax syn, and where
// that comes from: "SET", "GRAMMAR" or "DEFAULT"; nil for all of it.
func spellClasses(syn *Syntax) ([]string, string) {
    if syn == nil || syn.name == "" {
        return nil, "DEFAULT"
    }
    if c, ok := spellClassSet[syn.name]; ok {
        return c, "SET"
    }
    if syn.spell != nil {
        return syn.spell, "GRAMMAR"
    }
    return []string{"COMMENT", "STRING"}, "DEFAULT"
}

// spellMask is which columns of line l are checked (index c-1 for column
// c).
func spellMask(v *View, l int, text string) []bool {
    m := make([]bool, len(text))
    runs, ok := synRuns(v, l)
    cls, _ := spellClasses(v.fd.syntax)
    if v.spell == "ALL" || !ok || cls == nil {
        for i := range m {
            m[i] = true
        }
        return m
    }
    want := map[string]bool{}
    for _, c := range cls {
        want[c] = true
    }
    for i := range m {
        m[i] = want["TEXT"]
    }
    for _, r := range runs {
        for c := imax(1, r.col); c < r.col+r.n && c <= len(m); c++ {
            m[c-1] = want[r.cls]
        }
    }
    return m
}

// setSpellclass: SPELLCLASS syntax class ... | syntax DEFAULT.
func setSpellclass(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) < 2 {
        return missingOperand(v)
    }
    name := upper(w[0])
    found := false
    for _, x := range syntaxes {
        found = found || x.name == name
    }
    if !found {
        return emsg(v, "No such syntax: "+w[0])
    }
    if len(w) == 2 && upper(w[1]) == "DEFAULT" {
        delete(spellClassSet, name)
        return succeed()
    }
    var cls []string
    for _, x := range w[1:] {
        if !synClassName(x) {
            return badOperand(v, x)
        }
        cls = append(cls, upper(x))
    }
    spellClassSet[name] = cls
    return succeed()
}

// synClassName: is x a class name (letters, digits and _)?
func synClassName(x string) bool {
    for i := 0; i < len(x); i++ {
        c := x[i]
        if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' || i > 0 && c >= '0' && c <= '9') {
            return false
        }
    }
    return x != ""
}

// qSpellclass: QUERY SPELLCLASS [syntax] -- the classes SET SPELL ON
// checks in it (the file's syntax if none is named), and where that
// comes from.
func qSpellclass(v *View, a string) (*QRes, bool) {
    syn := v.fd.syntax
    if w := wordList(a); len(w) > 0 {
        syn = nil
        for _, x := range syntaxes {
            if x.name == upper(w[0]) {
                syn = x
            }
        }
        if syn == nil {
            emsg(v, "No such syntax: "+w[0])
            return nil, false
        }
    }
    name := "*"
    if syn != nil && syn.name != "" {
        name = syn.name
    }
    cls, from := spellClasses(syn)
    if cls == nil {
        cls = []string{"*"}
    }
    return qr("SPELLCLASS", append(append([]string{name}, cls...), "("+from+")")...)
}

// spellWords is the words of line l of view v that are checked.
func spellWords(v *View, l int) []SWord {
    if l < 1 || l > v.nl() {
        return nil
    }
    text := v.lt(l)
    if text == "" {
        return nil
    }
    m := spellMask(v, l, text)
    rs := make([]rune, len(text))
    for i := 0; i < len(text); i++ {
        rs[i] = spellRune(v, text[i])
    }
    // (a token ends at a blank, or where the columns checked end: text
    // between tags is a token of its own)
    blank := func(i int) bool { return rs[i] == 0 || unicode.IsSpace(rs[i]) || !m[i] }
    letter := func(i int) bool { return i >= 0 && i < len(rs) && unicode.IsLetter(rs[i]) }
    var out []SWord
    for i := 0; i < len(rs); {
        if blank(i) {
            i++
            continue
        }
        // a token: up to a blank; a path, address or file name is passed
        // over whole
        j := i
        for j < len(rs) && !blank(j) {
            j++
        }
        tok := string(rs[i:j])
        skip := strings.Contains(tok, "/") || strings.Contains(tok, "\\") ||
            strings.Contains(tok, "@") || strings.Contains(tok, "_")
        for k := i + 1; !skip && k < j-1; k++ {
            if rs[k] == '.' && (letter(k-1) || unicode.IsDigit(rs[k-1])) && letter(k+1) {
                skip = true
            }
        }
        if !skip {
            out = append(out, spellToken(rs, m, i, j)...)
        }
        i = j
    }
    return out
}

// spellToken is the words of token rs[i:j] in the columns mask m allows.
func spellToken(rs []rune, m []bool, i, j int) []SWord {
    var out []SWord
    isL := func(k int) bool { return k >= i && k < j && m[k] && unicode.IsLetter(rs[k]) }
    isApos := func(k int) bool { return k > i && k < j-1 && m[k] && (rs[k] == '\'' || rs[k] == '’') }
    for k := i; k < j; {
        if !isL(k) {
            k++
            continue
        }
        e := k
        for e < j && (isL(e) || (isApos(e) && isL(e-1) && isL(e+1))) {
            e++
        }
        w := rs[k:e]
        nextTo := func(p int) bool { return p >= i && p < j && unicode.IsDigit(rs[p]) }
        if len(w) >= 2 && !nextTo(k-1) && !nextTo(e) && !spellCased(w) {
            out = append(out, SWord{k + 1, e - k, string(w)})
        }
        k = e
    }
    return out
}

// spellCased: is word w in upper case (HTTP), or mixed (camelCase,
// McDonald)?  Such words are not checked.
func spellCased(w []rune) bool {
    upperN, lowerN := 0, 0
    for k, r := range w {
        if unicode.IsUpper(r) {
            upperN++
            if k > 0 {
                return true
            }
        } else if unicode.IsLower(r) {
            lowerN++
        }
    }
    return lowerN == 0 && upperN > 0
}

// The screen

// spellRuns is the SPELL color runs for the part of line l a field shows
// (from column col, ln columns); the words not checked yet are asked for.
func spellRuns(v *View, l, col, ln int) []Run {
    if v.spell == "" {
        return nil
    }
    s, why, ok := spellerFor(v.spellLang)
    if !ok {
        if !spellNoted[v.spellLang] {
            spellNoted[v.spellLang] = true
            msgUTF8(v, "SPELL: "+why)
        }
        return nil
    }
    var want []string
    var out []Run
    for _, w := range spellWords(v, l) {
        if spellIgnored[w.w] {
            continue
        }
        r, ok := s.lookup(w.w)
        if !ok {
            want = append(want, w.w)
            continue
        }
        if !r.bad {
            continue
        }
        a := imax(w.col, col)
        b := imin(w.col+w.n, col+ln)
        if a < b {
            out = append(out, Run{a - col + 1, b - a, areaAttr(v, "SPELL", false)})
        }
    }
    s.want(want)
    return out
}

// spellNoted: a speller's failure reported, by language.
var spellNoted = map[string]bool{}

// SET SPELL, QUERY SPELL and the SPELL command

// setSpell: SPELL ON|ALL [language] | OFF.
func setSpell(v *View, s string) (string, bool) {
    w := wordList(s)
    if len(w) == 0 {
        return missingOperand(v)
    }
    mode := upper(w[0])
    switch mode {
    case "OFF":
        if len(w) > 1 {
            return badOperand(v, w[1])
        }
        v.spell = ""
        return succeed()
    case "ON", "ALL":
    default:
        return badOperand(v, w[0])
    }
    if len(w) > 2 {
        return badOperand(v, w[2])
    }
    lang := ""
    if len(w) == 2 {
        lang = toUTF8(v, w[1])
        if strings.ContainsAny(lang, "\"' \t") {
            return badOperand(v, w[1])
        }
    }
    delete(spellNoted, lang)
    if s := spellers[lang]; s != nil {
        s.mu.Lock()
        dead := s.dead
        s.mu.Unlock()
        if dead {
            // (SET SPELL ON again: a speller that ended is started anew)
            s.stop()
            delete(spellers, lang)
        }
    }
    if _, why, ok := spellerFor(lang); !ok {
        return emsgUTF8(v, "SPELL: "+why)
    }
    v.spell, v.spellLang = mode, lang
    return succeed()
}

func qSpell(v *View, a string) (*QRes, bool) {
    m := v.spell
    if m == "" {
        m = "OFF"
    }
    lang := v.spellLang
    if lang == "" {
        lang = "*"
    }
    prog := "*"
    if s := spellers[v.spellLang]; s != nil {
        prog = filepath.Base(s.prog)
    }
    return qr("SPELL", m, fromUTF8Or(v, lang), fromUTF8Or(v, prog))
}

// cmdSpell: SPELL [NEXT|PREV|ADD [word]|IGNORE [word]|ON|ALL|OFF ...].
func cmdSpell(v *View, s string) (string, bool) {
    w := wordList(s)
    a := ""
    if len(w) > 0 {
        a = upper(w[0])
    }
    switch a {
    case "ON", "ALL", "OFF":
        return setSpell(v, s)
    }
    if v.spell == "" {
        return emsg(v, "SPELL is OFF (SET SPELL ON)")
    }
    sp, why, ok := spellerFor(v.spellLang)
    if !ok {
        return emsgUTF8(v, "SPELL: "+why)
    }
    switch {
    case a == "":
        return spellFix(v, sp)
    case abbrev(a, "NEXT", 1):
        if len(w) > 1 {
            return badOperand(v, w[1])
        }
        return spellGoto(v, sp, 1)
    case abbrev(a, "PREV", 1) || abbrev(a, "PREVIOUS", 1):
        if len(w) > 1 {
            return badOperand(v, w[1])
        }
        return spellGoto(v, sp, -1)
    case a == "ADD" || abbrev(a, "IGNORE", 2):
        word := ""
        if len(w) > 2 {
            return badOperand(v, w[2])
        }
        if len(w) == 2 {
            word = toUTF8(v, w[1])
        } else if x, _, ok := spellAtCursor(v); ok {
            word = x.w
        } else {
            return emsg(v, "No word at the cursor")
        }
        if a == "ADD" {
            return spellAdd(v, sp, word)
        }
        spellIgnored[word] = true
        msgUTF8(v, "'"+word+"' is taken as spelled right in this session")
        return succeed()
    }
    return badOperand(v, w[0])
}

// spellHere is the place of the cursor (line, column), as the command
// was given.
func spellHere(v *View) (int, int) {
    l, c := v.cur, v.colptr
    if v.aidpos != nil {
        l = v.aidpos[0]
        if v.aidpos[1] != 0 {
            c = v.aidpos[1]
        }
    }
    return l, c
}

// spellAtCursor is the word at the cursor (at it, or just after it), and
// its line.
func spellAtCursor(v *View) (SWord, int, bool) {
    l, c := spellHere(v)
    for _, x := range spellWords(v, l) {
        if x.col <= c && c <= x.col+x.n {
            return x, l, true
        }
    }
    return SWord{}, 0, false
}

// spellBad: is word x spelled wrongly (waiting for the speller if need be)?
func spellBad(sp *Speller, x SWord) bool {
    if spellIgnored[x.w] {
        return false
    }
    sp.await([]string{x.w}, time.Now().Add(SPELL_WAIT))
    r, ok := sp.lookup(x.w)
    return ok && r.bad
}

// spellFind is the next (dir 1) or previous (-1) word spelled wrongly from
// line l, column c, in scope: its line and the word.
func spellFind(v *View, sp *Speller, l, c, dir int) (int, SWord, bool, bool) {
    deadline := time.Now().Add(SPELL_WAIT)
    // (the lines asked about a hundred at a time)
    k := l
    if k < firstl(v) || k > lastl(v) || !inScope(v, k) {
        k = nextInScope(v, k, dir)
    }
    for k >= firstl(v) && k <= lastl(v) {
        var lines []int
        var words []string
        for n, x := 0, k; n < 100 && x >= firstl(v) && x <= lastl(v); n, x = n+1, nextInScope(v, x, dir) {
            lines = append(lines, x)
            for _, w := range spellWords(v, x) {
                words = append(words, w.w)
            }
        }
        if !sp.await(words, deadline) {
            return 0, SWord{}, false, false
        }
        for _, x := range lines {
            ws := spellWords(v, x)
            if dir < 0 {
                for i, j := 0, len(ws)-1; i < j; i, j = i+1, j-1 {
                    ws[i], ws[j] = ws[j], ws[i]
                }
            }
            for _, w := range ws {
                if x == l && (dir > 0 && w.col <= c || dir < 0 && w.col >= c) {
                    continue
                }
                if r, ok := sp.lookup(w.w); ok && r.bad && !spellIgnored[w.w] {
                    return x, w, true, true
                }
            }
        }
        k = nextInScope(v, lines[len(lines)-1], dir)
    }
    return 0, SWord{}, false, true
}

// spellShow makes line l current and puts the column pointer on word w
// of it, as LOCATE and CLOCATE would; the cursor goes to the word too if
// the command came from the file area (a PF key there), else it stays
// on the command line.
func spellShow(v *View, l int, w SWord) {
    v.cur = l
    v.colptr = w.col
    showSpan(v, w.col, w.n)
    if v.aidpos != nil {
        v.cursor = dataCursor(v, l, w.col)
    }
}

// spellGoto: SPELL NEXT and SPELL PREV.
func spellGoto(v *View, sp *Speller, dir int) (string, bool) {
    l, c := spellHere(v)
    if l < firstl(v) {
        l, c = firstl(v), 0
    }
    k, w, found, ok := spellFind(v, sp, l, c, dir)
    if !ok {
        return emsg(v, "SPELL: the spelling program did not answer")
    }
    if !found {
        return emsg(v, "No more words spelled wrongly")
    }
    spellShow(v, k, w)
    return succeed()
}

// spellFix: SPELL -- the word at the cursor, if it is spelled wrongly, else
// the next such word: what it could be, in a pick list, and the one
// chosen put in its place.
func spellFix(v *View, sp *Speller) (string, bool) {
    x, l, ok := spellAtCursor(v)
    if !ok || !spellBad(sp, x) {
        l0, c0 := spellHere(v)
        if l0 < firstl(v) {
            l0, c0 = firstl(v), 0
        }
        k, w, found, answered := spellFind(v, sp, l0, c0, 1)
        if !answered {
            return emsg(v, "SPELL: the spelling program did not answer")
        }
        if !found {
            return emsg(v, "No more words spelled wrongly")
        }
        x, l = w, k
    }
    spellShow(v, l, x)
    r, _ := sp.lookup(x.w)
    const addV, ignoreV = "\x00ADD", "\x00IGNORE"
    find := func(q string) []PickItem {
        fold := !hasUpperUTF8(q)
        var out []PickItem
        add := func(label, text, value string) {
            var pos []int
            if q != "" {
                _, ps, ok := fuzzyMatchUTF8(q, text, fold)
                if !ok {
                    return
                }
                pos = ps
            }
            out = append(out, PickItem{label, text, pos, value})
        }
        for i, s := range r.sugg {
            add(right(itoa(i+1), 2), s, s)
        }
        add("  ", "(add it to your dictionary)", addV)
        add("  ", "(take it as right in this session)", ignoreV)
        return out
    }
    choice, ok := scrPicker("Spelling: "+x.w, "", find, nil, "use it")
    if !ok {
        return succeed()
    }
    switch choice {
    case addV:
        return spellAdd(v, sp, x.w)
    case ignoreV:
        spellIgnored[x.w] = true
        return succeed()
    }
    return spellReplace(v, l, x, choice)
}

// spellReplace puts UTF-8 text t in place of word x of line l.
func spellReplace(v *View, l int, x SWord, t string) (string, bool) {
    nw, ok := fromUTF8(v, t)
    if !ok {
        return emsgUTF8(v, "'"+t+"' has characters the file cannot hold")
    }
    line := v.lt(l)
    chg, _, cut := fitLine(v, l, left(line, x.col-1)+nw+from(line, x.col+x.n))
    if cut {
        msg(v, "Truncated")
    }
    if chg {
        v.fd.alt++
    }
    if v.aidpos != nil {
        v.cursor = dataCursor(v, l, x.col)
    }
    return succeed()
}

// spellAdd: SPELL ADD -- word put in the speller's personal dictionary
// (saved at once).
func spellAdd(v *View, sp *Speller, word string) (string, bool) {
    sp.mu.Lock()
    dead := sp.dead
    sp.known[word] = &SpellWord{}
    sp.mu.Unlock()
    if dead {
        return emsg(v, "SPELL: the spelling program has ended")
    }
    // (sent as a request of its own, in turn with the others: "*word"
    // adds it, "#" saves the dictionary)
    select {
    case sp.req <- []string{"\x00ADD" + word}:
    default:
        return emsg(v, "SPELL: the spelling program is busy; try again")
    }
    msgUTF8(v, "'"+word+"' is added to your dictionary")
    return succeed()
}
