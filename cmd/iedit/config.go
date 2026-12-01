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

package main

import (
    "bufio"
    "os"
    "os/user"
    "path/filepath"
    "regexp"
    "runtime/debug"
    "strings"
)

// Set at build time (go build -ldflags "-X main.dataDirX=... -X
// main.versionX=...").
var (
    dataDirX    = "/usr/local/share/iedit"
    sysConfDirX = "/etc/iedit"
    libexecDirX = "/usr/local/libexec/iedit"
    versionX    = "unknown"
)

// Where the editor's files are is found from where the program is, so
// that an installed tree can be moved or unpacked anywhere: beside it
// (where it was built), else ../share/iedit and ../libexec/iedit from
// its directory (as installed), else where the build said.

// dataDir is the directory of the grammars, macros, help ... (as
// installed).
func dataDir() string { return relDir(progDir(), "share/iedit", "syntax", dataDirX) }

// libexecDir is the directory of the REXX hosts (as installed).
func libexecDir() string { return relDir(progDir(), "libexec/iedit", "", libexecDirX) }

// relDir is ../sub from program directory prog if it is there (and has
// mark in it, if given), else def.
func relDir(prog, sub, mark, def string) string {
    d := filepath.Join(prog, "..", sub)
    if mark != "" {
        if isDir(d + "/" + mark) {
            return d
        }
    } else if isDir(d) {
        return d
    }
    return def
}

// ieditVersion is the version: as the build gave it (make: git
// describe), else from what Go records of the build (go build, go
// install): a release's version, else the commit, with -dirty for
// changes not committed.
func ieditVersion() string {
    if versionX != "" && versionX != "unknown" {
        return versionX
    }
    if bi, ok := debug.ReadBuildInfo(); ok {
        return buildVersion(bi)
    }
    return "unknown"
}

// buildVersion is the version from build information bi.
func buildVersion(bi *debug.BuildInfo) string {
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

var configTrust map[string]string // .iedit directory -> "yes" or "no"

// configPath is the configuration search path.
func configPath() []string {
    var l []string
    if p := os.Getenv("IEDIT_CONFIG_PATH"); p != "" {
        l = append(l, pathElements(p)...)
    } else {
        cwd, err := os.Getwd()
        if err != nil {
            cwd = "."
        }
        if !configAdd(&l, cwd+"/.iedit", true) {
            done := false
            if proj, ok := projectDir(cwd); ok {
                done = configAdd(&l, proj+"/.iedit", true)
            }
            if !done {
                if d, ok := configDir(); ok {
                    configAdd(&l, d, false)
                }
            }
        }
    }
    if os.Getenv("IEDIT_CONFIG_PATH") == "" {
        if d, ok := sysConfDir(); ok {
            l = append(l, d)
        }
    }
    l = append(l, edDir())
    return l
}

// sysConfDir is the system's configuration directory, /etc/iedit, if it
// is there -- and only if no one but its owner can write to it: what is
// in it can run commands, for every user, unasked.  Not with -nosys.
func sysConfDir() (string, bool) {
    if nosys {
        return "", false
    }
    fi, err := os.Stat(sysConfDirX)
    if err != nil || !fi.IsDir() || fi.Mode().Perm()&0o022 != 0 {
        return "", false
    }
    return sysConfDirX, true
}

// edDir is the directory of what the editor comes with.
func edDir() string {
    if isDir(progDir() + "/syntax") {
        return progDir()
    }
    return dataDir()
}

// homePath is file name s with a leading ~ or ~/ for the home directory.
func homePath(s string) string {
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

// configSubdirs is a search path: the directories environment variable
// env names (separated by colons), else subdirectory sub of each
// directory of the configuration path.
func configSubdirs(env, sub string) []string {
    if p := os.Getenv(env); p != "" {
        return pathElements(p)
    }
    var l []string
    for _, d := range configPath() {
        l = append(l, d+"/"+sub)
    }
    return l
}

// configAdd adds directory d to path l if it is there; true if it holds
// a searchpath file (the search ends).
func configAdd(l *[]string, d string, ask bool) bool {
    if !isDir(d) {
        return false
    }
    if ask && configTrust != nil {
        if configTrust[d] != "yes" {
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
        s := trimCBoth(sc.Text(), cs(" \t"))
        if s == "" || s[0] == '#' {
            continue
        }
        switch {
        case s[0] == '~': // (~, ~/..., ~user)
            *l = append(*l, homePath(s))
        case s[0] == '/':
            *l = append(*l, s)
        default:
            *l = append(*l, d+"/"+s)
        }
    }
    return true
}

// projectDir is the project directory for the current directory cwd.
func projectDir(cwd string) (string, bool) {
    home := os.Getenv("HOME")
    if home != "" {
        home = filepath.Clean(home) // (HOME=/home/me/ is /home/me)
    }
    d := filepath.Clean(cwd)
    for {
        if d == "" || d == "/" || d == "." || d == home {
            return "", false
        }
        d = dirOf(d)
        if d == "" || d == "/" || d == "." || d == home {
            return "", false
        }
        if isDir(d + "/.iedit") {
            return d, true
        }
    }
}

// configDir is the user's configuration directory.
func configDir() (string, bool) {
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

// isDir: is d a directory, or a symbolic link to one?
func isDir(d string) bool {
    fi, err := os.Stat(d)
    return err == nil && fi.IsDir()
}

// configTrustAsk asks about each .iedit directory the search path would
// use.
func configTrustAsk() {
    configTrust = map[string]string{}
    if os.Getenv("IEDIT_CONFIG_PATH") != "" {
        return
    }
    saved := trustRead()
    cwd, err := os.Getwd()
    if err != nil {
        cwd = "."
    }
    ds := []string{cwd + "/.iedit"}
    if proj, ok := projectDir(cwd); ok {
        ds = append(ds, proj+"/.iedit")
    }
    for _, d := range ds {
        if !isDir(d) || len(dirFiles(d)) == 0 {
            continue
        }
        if a, ok := saved[d]; ok {
            configTrust[d] = a
            continue
        }
        a := trustPrompt(d)
        switch a {
        case "always":
            configTrust[d] = "yes"
            trustSave(d, "yes")
        case "never":
            configTrust[d] = "no"
            trustSave(d, "no")
        default:
            configTrust[d] = a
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
        s = lower(trimCBoth(strings.TrimRight(s, "\r\n"), cs(" \t")))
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

// trustFile is where answers are kept.
func trustFile() (string, bool) {
    d, ok := stateDir()
    if !ok {
        return "", false
    }
    if !makeDirs(d + "/iedit") {
        return "", false
    }
    return d + "/iedit/trust", true
}

// trustRead is the answers kept.
func trustRead() map[string]string {
    t := map[string]string{}
    p, ok := trustFile()
    if !ok {
        return t
    }
    data, err := os.ReadFile(p)
    if err != nil {
        return t
    }
    for _, s := range splitLines(string(data)) {
        if strings.HasPrefix(s, "yes ") {
            t[s[4:]] = "yes"
        } else if strings.HasPrefix(s, "no ") {
            t[s[3:]] = "no"
        }
    }
    return t
}

// trustSave keeps answer a for directory d.
func trustSave(d, a string) {
    // (a name with a line end in it cannot be kept: it would be read as
    // two lines, the second whatever the name says -- it is asked again)
    if strings.ContainsAny(d, "\n\r") {
        return
    }
    p, ok := trustFile()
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

// makeDirs makes directory d and those above it, if need be (mode 700).
func makeDirs(d string) bool {
    return os.MkdirAll(d, 0700) == nil
}
