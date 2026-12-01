// gofmt4 formats Go source as gofmt does -- its layout, its sorted
// imports -- but indents with 4 spaces, not tabs.
//
//	gofmt4 file ...       the formatted source on standard output
//	gofmt4 -w file ...    the files rewritten (those that change)
//	gofmt4 -l file ...    the names of those not formatted so (exit 1)
//
// A directory stands for the .go files below it.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "bytes"
    "flag"
    "fmt"
    "go/ast"
    "go/parser"
    "go/printer"
    "go/token"
    "io/fs"
    "os"
    "path/filepath"
    "strings"
)

// (go/printer's normalizeNumbers, which gofmt uses: 0X1 is 0x1, and so
// on; it is not exported)
const normalizeNumbers printer.Mode = 1 << 30

// format is src formatted.
func format(name string, src []byte) ([]byte, error) {
    fset := token.NewFileSet()
    f, err := parser.ParseFile(fset, name, src, parser.ParseComments|parser.SkipObjectResolution)
    if err != nil {
        return nil, err
    }
    ast.SortImports(fset, f)
    var b bytes.Buffer
    cfg := printer.Config{Mode: printer.UseSpaces | normalizeNumbers, Tabwidth: 4}
    if err := cfg.Fprint(&b, fset, f); err != nil {
        return nil, err
    }
    return b.Bytes(), nil
}

// files is the .go files args name.
func files(args []string) []string {
    var out []string
    for _, a := range args {
        if fi, err := os.Stat(a); err == nil && fi.IsDir() {
            filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
                if err == nil && !d.IsDir() && strings.HasSuffix(p, ".go") {
                    out = append(out, p)
                }
                return nil
            })
            continue
        }
        out = append(out, a)
    }
    return out
}

func main() {
    write := flag.Bool("w", false, "rewrite the files that change")
    list := flag.Bool("l", false, "list the files not formatted")
    flag.Parse()
    rc := 0
    for _, name := range files(flag.Args()) {
        src, err := os.ReadFile(name)
        if err != nil {
            fmt.Fprintln(os.Stderr, err)
            rc = 2
            continue
        }
        out, err := format(name, src)
        if err != nil {
            fmt.Fprintln(os.Stderr, err)
            rc = 2
            continue
        }
        same := bytes.Equal(src, out)
        // (-l and -w together, as gofmt's: listed and rewritten)
        if *list && !same {
            fmt.Println(name)
            if !*write {
                rc = max(rc, 1)
            }
        }
        if *write && !same {
            mode := os.FileMode(0o644)
            if fi, err := os.Stat(name); err == nil {
                mode = fi.Mode().Perm() // (the file's own)
            }
            if err := os.WriteFile(name, out, mode); err != nil {
                fmt.Fprintln(os.Stderr, err)
                rc = 2
            }
        }
        if !*list && !*write {
            os.Stdout.Write(out)
        }
    }
    os.Exit(rc)
}
