// iedit-synconv: convert another editor's syntax file into an IEDIT
// grammar (a .syn file).
//
//	iedit-synconv [-o out.syn] [-name NAME] [-map file] [-packages dirs]
//	              [-embed] grammar
//	iedit-synconv -show-map
//
// The grammar is a Sublime Text .sublime-syntax file, or one inside a
// .sublime-package (package.sublime-package:Name.sublime-syntax), or a
// TextMate one: .tmLanguage (a property list), .tmLanguage.json (as VS
// Code's), or YAML.  The
// result goes to standard output, or to -o.  -name gives the syntax's
// name (else the grammar's, in capitals); -map a file of "scope CLASS"
// lines that add to or change how scopes become classes (-show-map
// lists the built-in ones).  -packages names Sublime Text package
// directories (separated by colons) to look in first for the grammars it
// uses; -embed brings in whole the languages it pushes or embeds.
//
// What cannot be converted is left in the result as comments, saying
// why; the counts are on standard error and at the top of the result.
//
// Author: Cheyenne Wills (AI assisted by Claude)
package main

import (
    "archive/zip"
    "flag"
    "fmt"
    "io"
    "os"
    "path/filepath"
    "regexp"
    "strings"
)

func main() {
    out := flag.String("o", "", "the file to write (else standard output)")
    name := flag.String("name", "", "the syntax's name (else the grammar's, in capitals)")
    mapFile := flag.String("map", "", `a file of "scope CLASS" lines`)
    pkgs := flag.String("packages", "", "Sublime Text package directories to look in first (separated by :)")
    showMap := flag.Bool("show-map", false, "list how scopes become classes")
    embed := flag.Bool("embed", false, "bring in whole languages it pushes or embeds (big)")
    flag.Usage = func() {
        fmt.Fprintln(os.Stderr, "usage: iedit-synconv [-o out.syn] [-name NAME] [-map file] [-packages dirs] [-embed] grammar")
        fmt.Fprintln(os.Stderr, "       iedit-synconv -show-map")
        fmt.Fprintln(os.Stderr, "  (a .sublime-syntax, .tmLanguage or .tmLanguage.json)")
        flag.PrintDefaults()
    }
    flag.Parse()
    if *mapFile != "" {
        if err := readScopeMap(*mapFile); err != nil {
            fail(err)
        }
    }
    if *pkgs != "" {
        packageDirs = append(filepath.SplitList(*pkgs), packageDirs...)
    }
    if *showMap {
        for _, l := range scopeMapLines() {
            fmt.Println(l)
        }
        return
    }
    if flag.NArg() != 1 {
        flag.Usage()
        os.Exit(2)
    }
    src := flag.Arg(0)
    data, err := readInput(src)
    if err != nil {
        fail(err)
    }
    g, err := readGrammar(data, src, loadGrammar)
    if err == nil {
        if n := g.resolveExternal(src, loadGrammar, findScope(src), *embed); n > 0 {
            fmt.Fprintf(os.Stderr, "(%d other grammars' contexts used)\n", n)
        }
    }
    if err != nil {
        fail(fmt.Errorf("%s: %v", src, err))
    }
    n := *name
    if n == "" {
        n = syntaxName(g.Name)
    }
    text, st := convert(g, n, filepath.Base(src))
    if *out == "" {
        fmt.Print(text)
    } else if err := os.WriteFile(*out, []byte(text), 0644); err != nil {
        fail(err)
    }
    fmt.Fprintf(os.Stderr, "%s: %d rules converted (%d keywords), %d not, %d only approximately\n",
        n, st.Rules, st.Keywords, st.Skipped, st.Approx)
}

// readGrammar reads a grammar of either kind, by its name: Sublime
// Text's (.sublime-syntax), or TextMate's (.tmLanguage, .tmLanguage.json
// ...).
func readGrammar(data []byte, where string, load Loader) (*Grammar, error) {
    switch {
    case strings.HasSuffix(where, ".sublime-syntax"):
        return readSublime(data, where, load)
    case isTextMate(where), strings.HasSuffix(strings.ToLower(where), ".json"):
        return readTextMate(data)
    }
    return nil, fmt.Errorf("not a grammar this converts (a .sublime-syntax, .tmLanguage or .tmLanguage.json)")
}

// readInput reads a file, or a member of a zip (a .sublime-package):
// archive.zip:member.
func readInput(src string) ([]byte, error) {
    if i := strings.Index(src, ".sublime-package:"); i >= 0 {
        pkg, member := src[:i+len(".sublime-package")], src[i+len(".sublime-package:"):]
        z, err := zip.OpenReader(pkg)
        if err != nil {
            return nil, err
        }
        defer z.Close()
        for _, f := range z.File {
            if f.Name == member {
                r, err := f.Open()
                if err != nil {
                    return nil, err
                }
                defer r.Close()
                return io.ReadAll(r)
            }
        }
        return nil, fmt.Errorf("%s has no %s", pkg, member)
    }
    return os.ReadFile(src)
}

// packageDirs is where Sublime Text's packages are looked for, for a
// grammar another extends: the user's (unpacked), then those that come
// with Sublime Text (zipped), then any -packages gives (first).
var packageDirs = []string{}

func init() {
    if h, err := os.UserHomeDir(); err == nil {
        packageDirs = append(packageDirs, filepath.Join(h, ".config/sublime-text/Packages"),
            filepath.Join(h, "Library/Application Support/Sublime Text/Packages"))
    }
    packageDirs = append(packageDirs, "/opt/sublime_text/Packages",
        "/Applications/Sublime Text.app/Contents/MacOS/Packages")
    // (and VS Code's extensions, for TextMate grammars)
    if h, err := os.UserHomeDir(); err == nil {
        packageDirs = append(packageDirs, filepath.Join(h, ".vscode/extensions"),
            filepath.Join(h, ".vscode-oss/extensions"))
    }
    packageDirs = append(packageDirs, "/usr/share/code/resources/app/extensions",
        "/usr/lib/code/extensions", "/opt/visual-studio-code/resources/app/extensions",
        "/Applications/Visual Studio Code.app/Contents/Resources/app/extensions")
}

// loadGrammar is a Loader: "Packages/P/F" from the package directories
// (P/F, or F in P.sublime-package), anything else beside the grammar
// that extends it (in its package, or its directory).
func loadGrammar(ref, from string) ([]byte, string, error) {
    // (one that says where it is: a file, or a package's member)
    if strings.HasPrefix(ref, "/") || strings.Contains(ref, ".sublime-package:") {
        b, err := readInput(ref)
        return b, ref, err
    }
    if rest, ok := strings.CutPrefix(ref, "Packages/"); ok {
        pkg, file, _ := strings.Cut(rest, "/")
        for _, d := range packageDirs {
            if b, err := os.ReadFile(filepath.Join(d, pkg, file)); err == nil {
                return b, filepath.Join(d, pkg, file), nil
            }
            z := filepath.Join(d, pkg+".sublime-package") + ":" + file
            if b, err := readInput(z); err == nil {
                return b, z, nil
            }
        }
        return nil, "", fmt.Errorf("not found in %s", strings.Join(packageDirs, ", "))
    }
    // beside it: in the same package (zip) or directory
    if i := strings.Index(from, ".sublime-package:"); i >= 0 {
        z := from[:i+len(".sublime-package:")] + ref
        b, err := readInput(z)
        return b, z, err
    }
    p := filepath.Join(filepath.Dir(from), ref)
    b, err := os.ReadFile(p)
    return b, p, err
}

// findScope is a ScopeFinder: the grammars beside src, then those in the
// package directories, indexed by their scope (once, when first asked).
func findScope(src string) ScopeFinder {
    var index map[string]string
    return func(scope string) ([]byte, string, error) {
        if index == nil {
            index = map[string]string{}
            note := func(where string, data []byte) {
                re := scopeLine
                if isTextMate(where) || strings.HasSuffix(where, ".json") {
                    re = tmScopeName
                }
                if m := re.FindSubmatch(data); m != nil {
                    // (the first group that matched)
                    for _, x := range m[1:] {
                        if len(x) > 0 {
                            if _, ok := index[string(x)]; !ok {
                                index[string(x)] = where
                            }
                            break
                        }
                    }
                }
            }
            dirs := append([]string{}, packageDirs...)
            if i := strings.Index(src, ".sublime-package:"); i < 0 {
                dirs = append([]string{filepath.Dir(src)}, dirs...)
            }
            for _, d := range dirs {
                filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
                    if err != nil {
                        return nil
                    }
                    switch {
                    case strings.HasSuffix(p, ".sublime-syntax") || isTextMate(p):
                        if b, err := os.ReadFile(p); err == nil {
                            note(p, b)
                        }
                    case strings.HasSuffix(p, ".sublime-package"):
                        if z, err := zip.OpenReader(p); err == nil {
                            for _, f := range z.File {
                                if strings.HasSuffix(f.Name, ".sublime-syntax") || isTextMate(f.Name) {
                                    if r, err := f.Open(); err == nil {
                                        b, _ := io.ReadAll(r)
                                        r.Close()
                                        note(p+":"+f.Name, b)
                                    }
                                }
                            }
                            z.Close()
                        }
                    }
                    return nil
                })
            }
        }
        where, ok := index[scope]
        if !ok {
            return nil, "", fmt.Errorf("no grammar for scope %s found", scope)
        }
        b, err := readInput(where)
        return b, where, err
    }
}

var (
    scopeLine = regexp.MustCompile(`(?m)^scope:\s*(\S+)`)
    // (JSON, a property list, YAML)
    tmScopeName = regexp.MustCompile(`"scopeName"\s*:\s*"([^"]+)"|<key>scopeName</key>\s*<string>([^<]+)</string>|(?m)^scopeName:\s*(\S+)`)
)

// syntaxName is a grammar's name as a syntax's: capitals, digits and _.
func syntaxName(s string) string {
    s = strings.Map(func(r rune) rune {
        switch {
        case r >= 'a' && r <= 'z':
            return r - 32
        case r >= 'A' && r <= 'Z' || r >= '0' && r <= '9':
            return r
        case r == '+':
            return 'P'
        case r == '#':
            return 'S'
        }
        return '_'
    }, s)
    if s == "" {
        return "CONVERTED"
    }
    return s
}

func fail(err error) {
    fmt.Fprintln(os.Stderr, "iedit-synconv:", err)
    os.Exit(1)
}
