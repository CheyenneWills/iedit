package main

// Fuzz tests: any regular expression, and any grammar file, is
// converted or refused -- never a crash.  go test runs the seeds; go
// test -fuzz=FuzzName -fuzztime=1m runs one on made-up input.

import (
    "os"
    "testing"
)

func FuzzRegex(f *testing.F) {
    for _, s := range []string{
        `\b(if|else)\b`, `(?i)[a-z_]\w*`, `"(?:[^"\\]|\\.)*"`, `(?<=\.)\w+`, `(?=\()`, `[[:alpha:]&&[^aeiou]]`,
        `\p{L}+`, `(a)(b)\2\1`, `^\s*#.*$\n?`, `x{2,5}?`, `(?x) a # comment`, `\h\H\R`, `[\x{100}-\x{2000}]`,
    } {
        f.Add(s)
    }
    f.Fuzz(func(t *testing.T, s string) {
        if len(s) > 300 {
            return
        }
        n, groups, err := parseRegex(s)
        if err != nil {
            return
        }
        _ = n
        cl := map[int]string{}
        vars := map[int]bool{}
        for g := 1; g <= groups && g <= 3; g++ {
            cl[g] = "STRING"
            vars[g] = true
        }
        rulePattern(s, cl, vars)
    })
}

// A grammar, Sublime Text's (YAML) or TextMate's (JSON, a property list):
// read and converted, or refused.
func FuzzGrammarFile(f *testing.F) {
    for _, p := range []string{"testdata/sample.sublime-syntax", "testdata/sample.tmLanguage.json"} {
        b, err := os.ReadFile(p)
        if err == nil {
            f.Add(string(b), p)
        }
    }
    f.Add("name: T\ncontexts:\n  main:\n    - match: a\n      push: [x, y]\n  x:\n    - match: b\n      branch_point: p\n      branch: [x, y]\n  y:\n    - match: c\n      fail: p\n", "t.sublime-syntax")
    f.Add("name: T\ncontexts:\n  main:\n    - match: <\n      push: e\n      with_prototype:\n        - match: '>'\n          pop: 2\n  e:\n    - include: main\n", "t.sublime-syntax")
    f.Add(`<plist><dict><key>patterns</key><array><dict><key>begin</key><string>a</string><key>end</key><string>b</string></dict></array></dict></plist>`, "t.tmLanguage")
    load := func(ref, from string) ([]byte, string, error) { return nil, "", os.ErrNotExist }
    f.Fuzz(func(t *testing.T, data, where string) {
        if len(data) > 5000 {
            return
        }
        g, err := readGrammar([]byte(data), where, load)
        if err != nil || g == nil {
            return
        }
        convert(g, "T", "fuzz")
    })
}
