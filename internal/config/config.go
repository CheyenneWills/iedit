// The configuration search path.
//
// Configuration comes from a search path of directories, each of which
// may hold a profile (the file profile) and the subdirectories macros and
// syntax.  What is found in an earlier directory is used before (or in
// place of) the same thing in a later one.  The path is:
//
//	.iedit in the current directory
//	.iedit in the project directory: the nearest directory above the
//	   current one that has one (looking no higher than below the home
//	   directory)
//	the user's: $XDG_CONFIG_HOME/iedit, normally ~/.config/iedit
//	the system's: /etc/iedit (set when built: SYSCONFDIR), what is put
//	   there for everyone, apart from the editor's own files
//	the editor's own directory (the macros and syntax it comes with)
//
// $IEDIT_CONFIG_PATH (directories separated by colons) replaces all but
// the editor's own directory, the system's too.  A file named searchpath in one of the
// directories ends the search there: the directories it lists come next.
//
// A .iedit directory can run commands, so the editor asks at start-up
// whether to use each one that has anything in it; "always" and "never"
// are remembered in $XDG_STATE_HOME/iedit/trust.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package config

import (
    "bufio"
    "os"
    "os/user"
    "path/filepath"
    "regexp"
    "runtime/debug"
    "strings"
    "syscall"

    "iedit/internal/utils"
)

// Set at build time (go build -ldflags "-X main.dataDirX=... -X
// main.versionX=...").
var (
    dataDirX    = "/usr/local/share/iedit"
    SysConfDirX = "/etc/iedit"
    libexecDirX = "/usr/local/libexec/iedit"
    versionX    = "unknown"
)

// Where the editor's files are is found from where the program is, so
// that an installed tree can be moved or unpacked anywhere: beside it
// (where it was built), else ../share/iedit and ../libexec/iedit from
// its directory (as installed), else where the build said.

// dataDir is the directory of the grammars, macros, help ... (as
// installed).
func dataDir() string { return RelDir(ProgDir(), "share/iedit", "syntax", dataDirX) }

// LibexecDir is the directory of the REXX hosts (as installed).
func LibexecDir() string { return RelDir(ProgDir(), "libexec/iedit", "", libexecDirX) }

// RelDir is ../sub from program directory prog if it is there (and has
// mark in it, if given), else def.
func RelDir(prog, sub, mark, def string) string {
    d := filepath.Join(prog, "..", sub)
    if mark != "" {
        if IsDir(d + "/" + mark) {
            return d
        }
    } else if IsDir(d) {
        return d
    }
    return def
}

// IeditVersion is the version: as the build gave it (make: git
// describe), else from what Go records of the build (go build, go
// install): a release's version, else the commit, with -dirty for
// changes not committed.
func IeditVersion() string {
    if versionX != "" && versionX != "unknown" {
        return versionX
    }
    if bi, ok := debug.ReadBuildInfo(); ok {
        return BuildVersion(bi)
    }
    return "unknown"
}

// BuildVersion is the version from build information bi.
func BuildVersion(bi *debug.BuildInfo) string {
    // (a version of a release, not a pseudo-version such as
    // v0.0.0-20261120120000-0123456789ab, made up from a commit)
    if v := strings.TrimSuffix(bi.Main.Version, "+dirty"); v != "" && v != "(devel)" &&
        !pseudoVersion.MatchString(v) {
        return bi.Main.Version
    }
    rev, dirty := "", false
    for _, s := range bi.Settings {
        switch s.Key {
        case "vcs.revision":
            rev = s.Value
        case "vcs.modified":
            dirty = s.Value == "true"
        }
    }
    if rev == "" {
        return "unknown"
    }
    if len(rev) > 12 {
        rev = rev[:12]
    }
    if dirty {
        rev += "-dirty"
    }
    return rev
}

var pseudoVersion = regexp.MustCompile(`-(0\.)?\d{14}-[0-9a-f]{12}$`)

var ConfigTrust map[string]string // .iedit directory -> "yes" or "no"

// ConfigPath is the configuration search path.
func ConfigPath() []string {
    var l []string
    if p := os.Getenv("IEDIT_CONFIG_PATH"); p != "" {
        l = append(l, PathElements(p)...)
    } else {
        cwd, err := os.Getwd()
        if err != nil {
            cwd = "."
        }
        if !configAdd(&l, cwd+"/.iedit", true) {
            done := false
            if proj, ok := ProjectDir(cwd); ok {
                done = configAdd(&l, proj+"/.iedit", true)
            }
            if !done {
                if d, ok := ConfigDir(); ok {
                    configAdd(&l, d, false)
                }
            }
        }
    }
    if os.Getenv("IEDIT_CONFIG_PATH") == "" {
        if d, ok := SysConfDir(); ok {
            l = append(l, d)
        }
    }
    l = append(l, EdDir())
    return l
}

// SysConfDir is the system's configuration directory, /etc/iedit, if it
// is there -- and only if no one but its owner can write to it, and its
// owner is root (or the user running the editor): what is in it can run
// commands, for every user, unasked.  Not with -nosys.
func SysConfDir() (string, bool) {
    if Nosys {
        return "", false
    }
    fi, err := os.Stat(SysConfDirX)
    if err != nil || !fi.IsDir() || fi.Mode().Perm()&0o022 != 0 {
        return "", false
    }
    if st, ok := fi.Sys().(*syscall.Stat_t); !ok || (st.Uid != 0 && int(st.Uid) != os.Getuid()) {
        return "", false
    }
    return SysConfDirX, true
}

// EdDir is the directory of what the editor comes with.
func EdDir() string {
    if IsDir(ProgDir() + "/syntax") {
        return ProgDir()
    }
    return dataDir()
}

// HomePath is file name s with a leading ~ or ~/ for the home directory.
func HomePath(s string) string {
    if s == "~" || strings.HasPrefix(s, "~/") {
        if h, err := os.UserHomeDir(); err == nil {
            return h + s[1:]
        }
        return s
    }
    // ~name: that user's home
    if strings.HasPrefix(s, "~") {
        name, rest, _ := strings.Cut(s[1:], "/")
        if u, err := user.Lookup(name); err == nil {
            if rest == "" && !strings.HasSuffix(s, "/") {
                return u.HomeDir
            }
            return u.HomeDir + "/" + rest
        }
    }
    return s
}

// ConfigSubdirs is a search path: the directories environment variable
// env names (separated by colons), else subdirectory sub of each
// directory of the configuration path.
func ConfigSubdirs(env, sub string) []string {
    if p := os.Getenv(env); p != "" {
        return PathElements(p)
    }
    var l []string
    for _, d := range ConfigPath() {
        l = append(l, d+"/"+sub)
    }
    return l
}

// configAdd adds directory d to path l if it is there; true if it holds
// a searchpath file (the search ends).
func configAdd(l *[]string, d string, ask bool) bool {
    if !IsDir(d) {
        return false
    }
    if ask && ConfigTrust != nil {
        if ConfigTrust[d] != "yes" {
            return false
        }
    }
    *l = append(*l, d)
    f, err := os.Open(d + "/searchpath")
    if err != nil {
        return false
    }
    defer f.Close()
    sc := bufio.NewScanner(f)
    for sc.Scan() {
        s := utils.TrimCBoth(sc.Text(), utils.Cs(" \t"))
        if s == "" || s[0] == '#' {
            continue
        }
        switch {
        case s[0] == '~': // (~, ~/..., ~user)
            *l = append(*l, HomePath(s))
        case s[0] == '/':
            *l = append(*l, s)
        default:
            *l = append(*l, d+"/"+s)
        }
    }
    return true
}

// ProjectDir is the project directory for the current directory cwd.
func ProjectDir(cwd string) (string, bool) {
    home := os.Getenv("HOME")
    if home != "" {
        home = filepath.Clean(home) // (HOME=/home/me/ is /home/me)
    }
    d := filepath.Clean(cwd)
    for {
        if d == "" || d == "/" || d == "." || d == home {
            return "", false
        }
        d = utils.DirOf(d)
        if d == "" || d == "/" || d == "." || d == home {
            return "", false
        }
        if IsDir(d + "/.iedit") {
            return d, true
        }
    }
}

// ConfigDir is the user's configuration directory.
func ConfigDir() (string, bool) {
    // ($XDG_CONFIG_HOME, else ~/.config -- on macOS too, as git's and
    // other terminal programs' are, rather than os.UserConfigDir's
    // ~/Library/Application Support)
    if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) {
        return d + "/iedit", true
    }
    h, err := os.UserHomeDir()
    if err != nil {
        return "", false
    }
    return h + "/.config/iedit", true
}

// IsDir: is d a directory, or a symbolic link to one?
func IsDir(d string) bool {
    fi, err := os.Stat(d)
    return err == nil && fi.IsDir()
}

// ConfigTrustAsk asks about each .iedit directory the search path would
// use.
func ConfigTrustAsk() {
    ConfigTrust = map[string]string{}
    if os.Getenv("IEDIT_CONFIG_PATH") != "" {
        return
    }
    saved := TrustRead()
    cwd, err := os.Getwd()
    if err != nil {
        cwd = "."
    }
    ds := []string{cwd + "/.iedit"}
    if proj, ok := ProjectDir(cwd); ok {
        ds = append(ds, proj+"/.iedit")
    }
    for _, d := range ds {
        if !IsDir(d) || len(utils.DirFiles(d)) == 0 {
            continue
        }
        if a, ok := saved[d]; ok {
            ConfigTrust[d] = a
            continue
        }
        a := trustPrompt(d)
        switch a {
        case "always":
            ConfigTrust[d] = "yes"
            TrustSave(d, "yes")
        case "never":
            ConfigTrust[d] = "no"
            TrustSave(d, "no")
        default:
            ConfigTrust[d] = a
        }
    }
}

var stdinReader *bufio.Reader

// trustPrompt asks on the terminal about directory d.
func trustPrompt(d string) string {
    if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
        return "no"
    }
    if stdinReader == nil {
        stdinReader = bufio.NewReader(os.Stdin)
    }
    for {
        os.Stderr.WriteString("iedit: " + d + " can run commands (profile, macros, language servers).\n" +
            "  Use it? [y]es, [n]o, [a]lways, ne[v]er: ")
        s, err := stdinReader.ReadString('\n')
        if err != nil && s == "" {
            return "no"
        }
        s = utils.Lower(utils.TrimCBoth(strings.TrimRight(s, "\r\n"), utils.Cs(" \t")))
        switch s {
        case "y", "yes":
            return "yes"
        case "n", "no":
            return "no"
        case "a", "always":
            return "always"
        case "v", "never":
            return "never"
        }
    }
}

// TrustFile is where answers are kept.
func TrustFile() (string, bool) {
    d, ok := StateDir()
    if !ok {
        return "", false
    }
    if !MakeDirs(d + "/iedit") {
        return "", false
    }
    return d + "/iedit/trust", true
}

// TrustRead is the answers kept.
func TrustRead() map[string]string {
    t := map[string]string{}
    p, ok := TrustFile()
    if !ok {
        return t
    }
    data, err := os.ReadFile(p)
    if err != nil {
        return t
    }
    for _, s := range utils.SplitLines(string(data)) {
        if strings.HasPrefix(s, "yes ") {
            t[s[4:]] = "yes"
        } else if strings.HasPrefix(s, "no ") {
            t[s[3:]] = "no"
        }
    }
    return t
}

// TrustSave keeps answer a for directory d.
func TrustSave(d, a string) {
    // (a name with a line end in it cannot be kept: it would be read as
    // two lines, the second whatever the name says -- it is asked again)
    if strings.ContainsAny(d, "\n\r") {
        return
    }
    p, ok := TrustFile()
    if !ok {
        return
    }
    f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
    if err != nil {
        return
    }
    f.WriteString(a + " " + d + "\n")
    f.Close()
}

// MakeDirs makes directory d and those above it, if need be (mode 700).
func MakeDirs(d string) bool {
    return os.MkdirAll(d, 0700) == nil
}

var (
    Nosys bool // -nosys: /etc/iedit is not looked in
)

// PathElements is the elements of a colon-separated path (empty ones left
// out).
func PathElements(p string) []string {
    var l []string
    for _, x := range strings.Split(p, ":") {
        if x != "" {
            l = append(l, x)
        }
    }
    return l
}

var ProgDirCache string

// ProgDir is the directory the program is in (links to it followed).
func ProgDir() string {
    if ProgDirCache != "" {
        return ProgDirCache
    }
    if p, err := os.Executable(); err == nil {
        if r, err := filepath.EvalSymlinks(p); err == nil {
            ProgDirCache = filepath.Dir(r)
            return ProgDirCache
        }
    }
    // (where the system cannot say: as it was run)
    p := os.Args[0]
    d := "."
    if strings.Contains(p, "/") {
        d = utils.DirOf(p)
    } else {
        for _, e := range PathElements(os.Getenv("PATH")) {
            if utils.FileExists(e + "/" + p) {
                d = utils.DirOf(e + "/" + p)
                break
            }
        }
    }
    ProgDirCache = d
    return d
}

// StateDir is $XDG_STATE_HOME (if absolute), else ~/.local/state.
func StateDir() (string, bool) {
    if d := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(d) {
        return d, true
    }
    h, ok := os.LookupEnv("HOME")
    if !ok || !filepath.IsAbs(h) {
        return "", false
    }
    return h + "/.local/state", true
}
