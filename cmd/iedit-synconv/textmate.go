// Reading a TextMate grammar (as VS Code and many editors use them):
// .tmLanguage.json (JSON), .tmLanguage (an XML property list), or
// YAML -- into the same Grammar a Sublime Text one is read into.
//
//	patterns              the main context
//	repository            a context for each entry (#name includes it)
//	match                 a rule
//	begin / end           a rule that pushes a context of its own, whose
//	                      end rule comes first (last, with
//	                      applyEndPatternLast); name colors all of it,
//	                      contentName what is between
//	begin / while         as begin / end, the context left at the start of
//	                      a line the while pattern does not match
//	include               #name, $self, source.x, source.x#name
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "bytes"
    "encoding/json"
    "encoding/xml"
    "fmt"
    "io"
    "sort"
    "strconv"
    "strings"

    "gopkg.in/yaml.v3"
)

// isTextMate: is the file at where a TextMate grammar (by its name)?
func isTextMate(where string) bool {
    w := strings.ToLower(where)
    for _, x := range []string{".tmlanguage", ".tmlanguage.json", ".tmlanguage.yaml", ".yaml-tmlanguage",
        ".hidden-tmlanguage", ".plist"} {
        if strings.HasSuffix(w, x) {
            return true
        }
    }
    return false
}

// readTextMate reads a TextMate grammar.
func readTextMate(data []byte) (*Grammar, error) {
    var root any
    t := bytes.TrimSpace(data)
    var err error
    switch {
    case bytes.HasPrefix(t, []byte("{")):
        err = json.Unmarshal(t, &root)
    case bytes.HasPrefix(t, []byte("<")):
        root, err = readPlist(t)
    default:
        err = yaml.Unmarshal(t, &root)
    }
    if err != nil {
        return nil, err
    }
    m, ok := root.(map[string]any)
    if !ok {
        return nil, fmt.Errorf("not a grammar: no dictionary at the top")
    }
    g := &Grammar{Name: str(m["name"]), Scope: str(m["scopeName"]), FirstLine: str(m["firstLineMatch"]),
        Contexts: map[string]*Context{}}
    for _, x := range list(m["fileTypes"]) {
        g.Exts = append(g.Exts, str(x))
    }
    if m["injections"] != nil || m["injectionSelector"] != nil {
        g.Notes = append(g.Notes, "injections are not converted")
    }
    tm := &tmReader{g: g}
    // (a repository entry called main would be the top's name)
    rename := func(n string) string {
        if n == "main" {
            return "main_"
        }
        return n
    }
    tm.rename = rename
    tm.context("main", list(m["patterns"]))
    repo, _ := m["repository"].(map[string]any)
    var names []string
    for k := range repo {
        names = append(names, k)
    }
    sort.Strings(names)
    for _, k := range names {
        r, _ := repo[k].(map[string]any)
        if r == nil {
            continue
        }
        // (one that is only an include -- another name for a rule
        // elsewhere -- is a context of that include)
        if r["match"] != nil || r["begin"] != nil || r["include"] != nil && r["patterns"] == nil {
            tm.context(rename(k), []any{r})
        } else {
            tm.context(rename(k), list(r["patterns"]))
        }
    }
    return g, nil
}

type tmReader struct {
    g      *Grammar
    anon   int
    rename func(string) string
}

// context makes context name of rules.
func (tm *tmReader) context(name string, rules []any) *Context {
    c := &Context{Name: name}
    tm.g.Contexts[name] = c
    tm.g.Order = append(tm.g.Order, name)
    c.Items = tm.items(name, rules)
    return c
}

// items are rules as items of context in.
func (tm *tmReader) items(in string, rules []any) []*Item {
    var out []*Item
    for _, x := range rules {
        r, _ := x.(map[string]any)
        if r == nil {
            continue
        }
        switch {
        case r["include"] != nil:
            out = append(out, &Item{Include: tm.ref(str(r["include"]))})
        case r["match"] != nil:
            out = append(out, &Item{Match: str(r["match"]), Scope: str(r["name"]),
                Captures: captures(r["captures"])})
        case r["begin"] != nil:
            out = append(out, tm.region(in, r))
        case r["patterns"] != nil:
            // a group of rules: as if given here
            out = append(out, tm.items(in, list(r["patterns"]))...)
        }
    }
    return out
}

// region: a begin rule, and the context it pushes.
func (tm *tmReader) region(in string, r map[string]any) *Item {
    tm.anon++
    name := fmt.Sprintf("%s-%d", in, tm.anon)
    c := &Context{Name: name, Anon: true, Meta: str(r["name"]), MetaContent: str(r["contentName"])}
    tm.g.Contexts[name] = c
    tm.g.Order = append(tm.g.Order, name)
    both := r["captures"]
    pick := func(k string) map[int]string {
        if r[k] != nil {
            return captures(r[k])
        }
        return captures(both)
    }
    inner := tm.items(name, list(r["patterns"]))
    item := &Item{Match: str(r["begin"]), Scope: str(r["name"]), Captures: pick("beginCaptures"),
        Push: []string{name}}
    if w, ok := r["while"]; ok {
        // left at the start of a line the while pattern does not match;
        // where it does, what it matches is taken (and colored)
        ws := strings.TrimPrefix(str(w), "^")
        c.Items = append([]*Item{
            {Match: "^(?!" + ws + ")", Pop: 1},
            {Match: "^(?:" + ws + ")", Captures: pick("whileCaptures")},
        }, inner...)
        item.Note = "while: as the start of a line that it does not match"
        return item
    }
    end := &Item{Match: str(r["end"]), Captures: pick("endCaptures"), Pop: 1}
    if b, _ := r["applyEndPatternLast"].(bool); b || str(r["applyEndPatternLast"]) == "1" {
        c.Items = append(inner, end)
    } else {
        c.Items = append([]*Item{end}, inner...)
    }
    return item
}

// ref is an include as the converter's other grammars name it.
func (tm *tmReader) ref(s string) string {
    switch {
    case s == "$self" || s == "$base":
        return "$self"
    case strings.HasPrefix(s, "#"):
        return tm.rename(s[1:])
    }
    return "scope:" + s
}

// captures: {"1": {"name": scope}, ...} as group -> scope.
func captures(x any) map[int]string {
    m, _ := x.(map[string]any)
    if m == nil {
        return nil
    }
    out := map[int]string{}
    for k, v := range m {
        n, err := strconv.Atoi(k)
        if err != nil {
            continue
        }
        if c, _ := v.(map[string]any); c != nil {
            if s := str(c["name"]); s != "" {
                out[n] = s
            }
        }
    }
    return out
}

func str(x any) string {
    switch v := x.(type) {
    case string:
        return v
    case nil:
        return ""
    }
    return fmt.Sprint(x)
}

func list(x any) []any {
    l, _ := x.([]any)
    return l
}

// readPlist reads an XML property list: dict, array, string, integer,
// real, true, false (data and date as strings).
func readPlist(data []byte) (any, error) {
    d := xml.NewDecoder(bytes.NewReader(data))
    d.Strict = false
    var value func(start xml.StartElement) (any, error)
    text := func() (string, error) {
        var b strings.Builder
        for {
            t, err := d.Token()
            if err != nil {
                return "", err
            }
            switch x := t.(type) {
            case xml.CharData:
                b.Write(x)
            case xml.EndElement:
                return b.String(), nil
            }
        }
    }
    value = func(start xml.StartElement) (any, error) {
        switch start.Name.Local {
        case "dict":
            m := map[string]any{}
            key := ""
            for {
                t, err := d.Token()
                if err != nil {
                    return nil, err
                }
                switch x := t.(type) {
                case xml.StartElement:
                    if x.Name.Local == "key" {
                        if key, err = text(); err != nil {
                            return nil, err
                        }
                        continue
                    }
                    v, err := value(x)
                    if err != nil {
                        return nil, err
                    }
                    m[key] = v
                case xml.EndElement:
                    return m, nil
                }
            }
        case "array":
            var l []any
            for {
                t, err := d.Token()
                if err != nil {
                    return nil, err
                }
                switch x := t.(type) {
                case xml.StartElement:
                    v, err := value(x)
                    if err != nil {
                        return nil, err
                    }
                    l = append(l, v)
                case xml.EndElement:
                    return l, nil
                }
            }
        case "true", "false":
            if err := d.Skip(); err != nil {
                return nil, err
            }
            return start.Name.Local == "true", nil
        }
        return text()
    }
    for {
        t, err := d.Token()
        if err == io.EOF {
            return nil, fmt.Errorf("an empty property list")
        }
        if err != nil {
            return nil, err
        }
        if s, ok := t.(xml.StartElement); ok && s.Name.Local != "plist" {
            return value(s)
        }
    }
}
