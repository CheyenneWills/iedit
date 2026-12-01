package main

import (
    "flag"
    "os"
    "testing"
)

var update = flag.Bool("update", false, "rewrite testdata/*.syn")

// The test grammar converts to what testdata/sample.syn has (go test
// -update to rewrite it, after looking at what changed).
func TestConvertSample(t *testing.T) {
    data, err := os.ReadFile("testdata/sample.sublime-syntax")
    if err != nil {
        t.Fatal(err)
    }
    g, err := readSublime(data, "testdata/sample.sublime-syntax", loadGrammar)
    if err != nil {
        t.Fatal(err)
    }
    got, st := convert(g, "SAMPLE", "sample.sublime-syntax")
    if st.Skipped != 0 {
        t.Errorf("%d rules not converted:\n%s", st.Skipped, got)
    }
    if *update {
        os.WriteFile("testdata/sample.syn", []byte(got), 0644)
    }
    want, _ := os.ReadFile("testdata/sample.syn")
    if got != string(want) {
        t.Errorf("got:\n%s\nwant:\n%s", got, want)
    }
}

// A grammar that extends another: the other's contexts and variables,
// with its own over them.
func TestExtends(t *testing.T) {
    base := []byte("name: Base\nvariables:\n  kw: if\ncontexts:\n  main:\n    - match: '{{kw}}'\n      scope: keyword\n    - match: x\n      scope: string\n")
    child := []byte("name: Child\nextends: base.sublime-syntax\nvariables:\n  kw: while\ncontexts:\n  main:\n    - meta_append: true\n    - match: y\n      scope: comment\n")
    load := func(ref, from string) ([]byte, string, error) { return base, ref, nil }
    g, err := readSublime(child, "child.sublime-syntax", load)
    if err != nil {
        t.Fatal(err)
    }
    got, _ := convert(g, "CHILD", "child")
    for _, want := range []string{`"while"`, `"x"`, `"y"`} {
        if !contains(got, want) {
            t.Errorf("no %s in:\n%s", want, got)
        }
    }
    if contains(got, `"if"`) {
        t.Errorf("the base's variable, not the child's:\n%s", got)
    }
}

func contains(s, sub string) bool {
    for i := 0; i+len(sub) <= len(s); i++ {
        if s[i:i+len(sub)] == sub {
            return true
        }
    }
    return false
}

// Another grammar's contexts: one included by scope#context is brought
// in, and what it uses of its own grammar with it; a whole language
// embedded is brought in only with embed.
func TestExternal(t *testing.T) {
    a := []byte(`name: A
scope: source.a
contexts:
  main:
    - include: scope:source.b#strings
    - match: '<js>'
      embed: scope:source.b
      escape: '</js>'
      embed_scope: source.b.embedded
`)
    b := []byte(`name: B
scope: source.b
contexts:
  main:
    - match: \bvar\b
      scope: keyword.b
  strings:
    - match: "'"
      push: string-body
  string-body:
    - meta_scope: string.quoted.b
    - match: "'"
      pop: true
`)
    find := func(scope string) ([]byte, string, error) {
        if scope == "source.b" {
            return b, "b.sublime-syntax", nil
        }
        return nil, "", os.ErrNotExist
    }
    for _, embed := range []bool{false, true} {
        g, err := readSublime(a, "a.sublime-syntax", loadGrammar)
        if err != nil {
            t.Fatal(err)
        }
        g.resolveExternal("a.sublime-syntax", loadGrammar, find, embed)
        got, st := convert(g, "A", "a")
        if st.Skipped != 0 {
            t.Errorf("embed %v: %d not converted:\n%s", embed, st.Skipped, got)
        }
        for _, want := range []string{`"'"                                    => STRING -> push B_STRING_BODY`, "state B_STRING_BODY"} {
            if !contains(got, want) {
                t.Errorf("embed %v: no %q in:\n%s", embed, want, got)
            }
        }
        if contains(got, "keywords KEYWORD var") != embed {
            t.Errorf("embed %v: B's main brought in: %v\n%s", embed, !embed, got)
        }
    }
}

// The TextMate test grammar converts to what testdata/sample-tm.syn has.
func TestConvertTextMate(t *testing.T) {
    data, err := os.ReadFile("testdata/sample.tmLanguage.json")
    if err != nil {
        t.Fatal(err)
    }
    g, err := readGrammar(data, "testdata/sample.tmLanguage.json", loadGrammar)
    if err != nil {
        t.Fatal(err)
    }
    got, st := convert(g, "TMSAMPLE", "sample.tmLanguage.json")
    if st.Skipped != 0 {
        t.Errorf("%d rules not converted:\n%s", st.Skipped, got)
    }
    if *update {
        os.WriteFile("testdata/sample-tm.syn", []byte(got), 0644)
    }
    want, _ := os.ReadFile("testdata/sample-tm.syn")
    if got != string(want) {
        t.Errorf("got:\n%s\nwant:\n%s", got, want)
    }
}

// A property list and YAML read as JSON does.
func TestTextMateForms(t *testing.T) {
    plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>name</key><string>P</string>
  <key>scopeName</key><string>source.p</string>
  <key>fileTypes</key><array><string>p</string></array>
  <key>patterns</key><array>
    <dict><key>match</key><string>\bif\b</string><key>name</key><string>keyword.p</string></dict>
    <dict><key>begin</key><string>"</string><key>end</key><string>"</string>
      <key>name</key><string>string.p</string>
      <key>applyEndPatternLast</key><true/></dict>
  </array>
</dict></plist>`
    yml := "name: P\nscopeName: source.p\nfileTypes: [p]\npatterns:\n  - match: '\\bif\\b'\n    name: keyword.p\n" +
        "  - begin: '\"'\n    end: '\"'\n    name: string.p\n    applyEndPatternLast: true\n"
    var outs []string
    for _, c := range [][2]string{{plist, "p.tmLanguage"}, {yml, "p.tmLanguage.yaml"}} {
        g, err := readGrammar([]byte(c[0]), c[1], loadGrammar)
        if err != nil {
            t.Fatalf("%s: %v", c[1], err)
        }
        out, _ := convert(g, "P", "p")
        outs = append(outs, out)
    }
    if outs[0] != outs[1] {
        t.Errorf("plist:\n%s\nyaml:\n%s", outs[0], outs[1])
    }
    for _, want := range []string{"extensions p", "keywords KEYWORD if", `"\""                                   => STRING -> push MAIN_1`} {
        if !contains(outs[0], want) {
            t.Errorf("no %q in:\n%s", want, outs[0])
        }
    }
}

// Keywords are every state's: words matched in a comment (TODO) stay a
// rule of the comment, and the comment does not look words up in them.
func TestKeywordsNotInComments(t *testing.T) {
    src := []byte("name: K\nscope: source.k\ncontexts:\n  main:\n" +
        "    - match: '\\b(if|while)\\b'\n      scope: keyword.control\n" +
        "    - match: '#'\n      push: comment\n  comment:\n    - meta_scope: comment.line\n" +
        "    - match: '\\bTODO\\b'\n      scope: keyword.todo\n    - match: '$'\n      pop: true\n")
    g, err := readSublime(src, "k.sublime-syntax", nil)
    if err != nil {
        t.Fatal(err)
    }
    got, _ := convert(g, "K", "k")
    for _, c := range []struct {
        s    string
        want bool
    }{
        {"keywords KEYWORD if while\n", true},
        {`"TODO" ~(any(letters digits "_"))      => KEYWORD`, true},
        {"=> keywords/COMMENT", false},
    } {
        if contains(got, c.s) != c.want {
            t.Errorf("%q in it: %v, want %v:\n%s", c.s, !c.want, c.want, got)
        }
    }
}

// A TextMate repository entry that is only an include is that include;
// meta_append written beside other keys of its item still appends.
func TestIncludeAliasAndMetaAppend(t *testing.T) {
    tm := []byte(`{"name": "A", "scopeName": "source.a", "fileTypes": ["a"],
 "patterns": [{"include": "#kw"}],
 "repository": {"kw": {"include": "#real"}, "real": {"match": "\\bzork\\b", "name": "keyword.a"}}}`)
    g, err := readGrammar(tm, "a.tmLanguage.json", loadGrammar)
    if err != nil {
        t.Fatal(err)
    }
    got, _ := convert(g, "A", "a")
    if !contains(got, "zork") {
        t.Errorf("the alias's rule lost:\n%s", got)
    }
    base := []byte("name: Base\ncontexts:\n  main:\n    - match: x\n      scope: string\n")
    child := []byte("name: Child\nextends: base.sublime-syntax\ncontexts:\n  main:\n" +
        "    - meta_append: true\n      meta_include_prototype: false\n    - match: y\n      scope: comment\n")
    load := func(ref, from string) ([]byte, string, error) { return base, ref, nil }
    g, err = readSublime(child, "child.sublime-syntax", load)
    if err != nil {
        t.Fatal(err)
    }
    got, _ = convert(g, "CHILD", "child")
    for _, want := range []string{`"x"`, `"y"`} {
        if !contains(got, want) {
            t.Errorf("no %s (appended, not replaced):\n%s", want, got)
        }
    }
}

func TestWithProtoSelfPlusDigitsAndRepAfter(t *testing.T) {
    // Plain push/set/branch/include to $self/$base, digit-leading state and
    // branch point names, + in context names and with_prototype, and
    // non-single repeat after-set propagation.
    cpp := []byte(`name: CPlusPlus
scope: source.c++
contexts:
  main:
    - match: '\+'
      scope: keyword.operator
`)
    src := []byte(`name: Test
scope: source.test
contexts:
  main:
    - include: $self
      with_prototype:
        - match: '%'
          scope: keyword.proto
    - include: scope:source.c++#main
      with_prototype:
        - match: '&'
          scope: keyword.amp
    - match: '\('
      push: $base
    - match: '\['
      set: $self
    - match: '<'
      branch_point: 1point
      branch: [1_alt, $self]
    - match: '\$'
      push: orig+ctx
    - match: 'a+foo'
      scope: string
    - match: '(?:a+|[a-z]b)+'
      scope: constant.numeric
  1_alt:
    - match: '>'
      fail: 1point
  orig+ctx:
    - match: '@'
      with_prototype:
        - match: '~'
          scope: comment
      push: $self
`)
    find := func(scope string) ([]byte, string, error) {
        if scope == "source.c++" {
            return cpp, "cpp.sublime-syntax", nil
        }
        return nil, "", os.ErrNotExist
    }
    g, err := readSublime(src, "test.sublime-syntax", loadGrammar)
    if err != nil {
        t.Fatal(err)
    }
    g.resolveExternal("test.sublime-syntax", loadGrammar, find, false)
    got, st := convert(g, "TEST", "test")
    if st.Skipped != 0 || contains(got, "# not converted (") {
        t.Fatalf("unexpected skipped rules (%d):\n%s", st.Skipped, got)
    }
    for _, want := range []string{
        "-> push INIT",
        "-> set INIT",
        "-> branch _1POINT _1_ALT INIT",
        "-> fail _1POINT",
        "state _1_ALT",
        `any("a") arbno(any("a"))`,
        `"%"`,
        `"&"`,
        `"+"`,
        `"~"`,
    } {
        if !contains(got, want) {
            t.Errorf("missing %q in:\n%s", want, got)
        }
    }
    if contains(got, `arbno(span("a")`) {
        t.Errorf("unexpected atomic span(\"a\") inside repeat in:\n%s", got)
    }
}

func TestResolveExternalWithProto(t *testing.T) {
    other := []byte(`name: Other
scope: source.other
contexts:
  wp:
    - match: '%'
      scope: comment.line
`)
    g := &Grammar{
        Name:  "Main",
        Scope: "source.main",
        Order: []string{"main", "sub"},
        Contexts: map[string]*Context{
            "main": {
                Name:       "main",
                WithProtos: []string{"scope:source.other#wp"},
                Items: []*Item{
                    {Match: `\(`, Push: []string{"sub"}, WithProto: "scope:source.other#wp"},
                },
            },
            "sub": {
                Name: "sub",
                Items: []*Item{
                    {Match: `x`, Scope: "string"},
                },
            },
        },
    }
    find := func(scope string) ([]byte, string, error) {
        if scope == "source.other" {
            return other, "other.sublime-syntax", nil
        }
        return nil, "", os.ErrNotExist
    }
    n := g.resolveExternal("main.sublime-syntax", loadGrammar, find, false)
    if n != 1 {
        t.Fatalf("imported = %d, want 1", n)
    }
    if got := g.Contexts["main"].WithProtos[0]; got != "other#wp" {
        t.Errorf("Contexts[main].WithProtos[0] = %q, want %q", got, "other#wp")
    }
    if got := g.Contexts["main"].Items[0].WithProto; got != "other#wp" {
        t.Errorf("Items[0].WithProto = %q, want %q", got, "other#wp")
    }
}
