// Reading a Sublime Text grammar (.sublime-syntax, YAML).
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "fmt"
    "regexp"
    "slices"
    "strconv"
    "strings"

    "gopkg.in/yaml.v3"
)

// Grammar is a grammar as read: its contexts and their rules.
type Grammar struct {
    Name      string
    Scope     string
    Exts      []string
    FirstLine string
    Contexts  map[string]*Context
    Order     []string // the contexts in the order given
    Notes     []string // what the grammar as a whole has that is left out
    anon      int
    wpTrimmed bool // with_prototype copies stopped at maxContexts
}

// maxContexts is the most contexts with_prototype copies are made up to.
const maxContexts = 5000

// Context is one context (a state, once converted).
type Context struct {
    Name        string
    Meta        string   // meta_scope
    MetaContent string   // meta_content_scope
    Prototype   bool     // meta_include_prototype (true unless said)
    ProtoName   string   // its grammar's prototype ("": prototype)
    WithProtos  []string // with_prototype contexts its rules come after
    Items       []*Item
    Anon        bool // given inline, in a push or set
}

// Item is one entry of a context: a match, or an include.
type Item struct {
    Match     string
    Scope     string
    Captures  map[int]string
    Push      []string // contexts pushed (the last ends on top)
    Set       []string
    Pop       int
    Branch    []string // branch: the contexts tried in turn
    Point     string   // branch_point: the branch's name (fail names it)
    Fail      string   // fail: back to this branch point
    WithProto string   // with_prototype: the context of its patterns
    Include   string
    Line      int    // in the grammar file
    Skip      string // why it cannot be converted, if it cannot
    Note      string // how it is only like the original, if it is
    Embedded  bool   // the include of an embedded language
}

var varRef = regexp.MustCompile(`\{\{(\w+)\}\}`)

// rawGrammar is a .sublime-syntax file as read, before its variables
// are put into its patterns: so that a grammar that extends another can
// change the variables the other's patterns use.
type rawGrammar struct {
    name, firstLine, scope string
    exts                   []string
    vars                   map[string]string
    ctxNames               []string
    contexts               map[string]*yaml.Node
    extends                []string
}

// Loader reads a grammar a grammar extends: ref as the extends line
// gives it ("Packages/P/F.sublime-syntax", or a file beside it), from
// the grammar at from.  It gives the grammar's text and its own place.
type Loader func(ref, from string) ([]byte, string, error)

// readSublime reads a .sublime-syntax grammar (at where, for what it
// extends).
func readSublime(data []byte, where string, load Loader) (*Grammar, error) {
    raw, err := readRaw(data, where, load, 0)
    if err != nil {
        return nil, err
    }
    if len(raw.contexts) == 0 {
        return nil, fmt.Errorf("no contexts")
    }
    g := &Grammar{Name: raw.name, Scope: raw.scope, Exts: raw.exts, FirstLine: raw.firstLine,
        Contexts: map[string]*Context{}}
    // variables may use variables
    subst := func(s string) string {
        for n := 0; n < 10 && varRef.MatchString(s); n++ {
            s = varRef.ReplaceAllStringFunc(s, func(m string) string {
                if x, ok := raw.vars[m[2:len(m)-2]]; ok {
                    return x
                }
                return m
            })
        }
        return s
    }
    for _, name := range raw.ctxNames {
        if _, err := g.readContext(name, raw.contexts[name], subst, false); err != nil {
            return nil, err
        }
    }
    return g, nil
}

// readRaw reads a grammar, merged with those it extends: its variables
// over theirs, its contexts in place of theirs -- or before or after
// their rules, with meta_prepend or meta_append.
func readRaw(data []byte, where string, load Loader, depth int) (*rawGrammar, error) {
    if depth > 10 {
        return nil, fmt.Errorf("extends goes too deep")
    }
    // (yaml.v3 refuses the "%YAML 1.2" line Sublime's grammars begin
    // with; what follows is YAML it reads)
    if strings.HasPrefix(string(data), "%YAML") {
        if i := strings.IndexByte(string(data), '\n'); i >= 0 {
            data = data[i+1:]
        }
    }
    var doc yaml.Node
    if err := yaml.Unmarshal(data, &doc); err != nil {
        return nil, err
    }
    if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
        return nil, fmt.Errorf("not a grammar: no mapping at the top")
    }
    top := doc.Content[0]
    g := &rawGrammar{vars: map[string]string{}, contexts: map[string]*yaml.Node{}}
    var contexts *yaml.Node
    for i := 0; i+1 < len(top.Content); i += 2 {
        k, v := top.Content[i].Value, top.Content[i+1]
        switch k {
        case "name":
            g.name = v.Value
        case "scope":
            g.scope = v.Value
        case "file_extensions":
            for _, x := range v.Content {
                g.exts = append(g.exts, x.Value)
            }
        case "first_line_match":
            g.firstLine = v.Value
        case "variables":
            for j := 0; j+1 < len(v.Content); j += 2 {
                g.vars[v.Content[j].Value] = v.Content[j+1].Value
            }
        case "contexts":
            contexts = v
        case "extends":
            if v.Kind == yaml.SequenceNode {
                for _, x := range v.Content {
                    g.extends = append(g.extends, x.Value)
                }
            } else {
                g.extends = append(g.extends, v.Value)
            }
        }
    }
    // what it extends first, then this over it
    base := &rawGrammar{vars: map[string]string{}, contexts: map[string]*yaml.Node{}}
    for _, ref := range g.extends {
        if load == nil {
            return nil, fmt.Errorf("extends %s: nowhere to find it", ref)
        }
        d, w, err := load(ref, where)
        if err != nil {
            return nil, fmt.Errorf("extends %s: %v", ref, err)
        }
        b, err := readRaw(d, w, load, depth+1)
        if err != nil {
            return nil, fmt.Errorf("extends %s: %v", ref, err)
        }
        base.merge(b)
        if base.name == "" {
            base.name, base.firstLine = b.name, b.firstLine
        }
    }
    child := &rawGrammar{vars: g.vars, contexts: map[string]*yaml.Node{}}
    if contexts != nil {
        for i := 0; i+1 < len(contexts.Content); i += 2 {
            name := contexts.Content[i].Value
            child.ctxNames = append(child.ctxNames, name)
            child.contexts[name] = contexts.Content[i+1]
        }
    }
    base.merge(child)
    if g.name != "" {
        base.name = g.name
    }
    if g.scope != "" {
        base.scope = g.scope
    }
    if g.firstLine != "" {
        base.firstLine = g.firstLine
    }
    base.exts = g.exts
    return base, nil
}

// merge puts grammar b's variables and contexts over g's.
func (g *rawGrammar) merge(b *rawGrammar) {
    for k, v := range b.vars {
        g.vars[k] = v
    }
    for _, name := range b.ctxNames {
        n := b.contexts[name]
        old, ok := g.contexts[name]
        if !ok {
            g.ctxNames = append(g.ctxNames, name)
            g.contexts[name] = n
            continue
        }
        // meta_prepend: true / meta_append: true (in an item of its own,
        // or with meta_scope and the like beside it: the rest kept)
        mode := ""
        var items []*yaml.Node
        for _, it := range n.Content {
            if it.Kind == yaml.MappingNode {
                rest := &yaml.Node{Kind: yaml.MappingNode, Line: it.Line}
                found := false
                for i := 0; i+1 < len(it.Content); i += 2 {
                    k, val := it.Content[i], it.Content[i+1]
                    if (k.Value == "meta_prepend" || k.Value == "meta_append") && val.Value == "true" {
                        mode, found = k.Value, true
                        continue
                    }
                    rest.Content = append(rest.Content, k, val)
                }
                if found {
                    if len(rest.Content) > 0 {
                        items = append(items, rest)
                    }
                    continue
                }
            }
            items = append(items, it)
        }
        merged := &yaml.Node{Kind: yaml.SequenceNode, Line: n.Line}
        switch mode {
        case "meta_prepend":
            merged.Content = append(append(merged.Content, items...), old.Content...)
        case "meta_append":
            merged.Content = append(append(merged.Content, old.Content...), items...)
        default:
            merged.Content = items
        }
        g.contexts[name] = merged
    }
}

// readContext reads context name (a sequence of items).
func (g *Grammar) readContext(name string, n *yaml.Node, subst func(string) string, anon bool) (*Context, error) {
    if n.Kind != yaml.SequenceNode {
        return nil, fmt.Errorf("line %d: context %s is not a list", n.Line, name)
    }
    c := &Context{Name: name, Prototype: true, Anon: anon}
    g.Contexts[name] = c
    g.Order = append(g.Order, name)
    for _, it := range n.Content {
        if it.Kind != yaml.MappingNode {
            continue
        }
        item := &Item{Line: it.Line}
        keep := false
        embed, escape, embedScope, embedWhat := false, "", "", ""
        var escapeCaps map[int]string
        for j := 0; j+1 < len(it.Content); j += 2 {
            k, v := it.Content[j].Value, it.Content[j+1]
            switch k {
            case "meta_scope":
                c.Meta = v.Value
            case "meta_content_scope":
                c.MetaContent = v.Value
            case "meta_include_prototype":
                c.Prototype = v.Value != "false"
            case "match":
                item.Match = subst(v.Value)
                keep = true
            case "scope":
                item.Scope = v.Value
            case "captures":
                item.Captures = map[int]string{}
                for m := 0; m+1 < len(v.Content); m += 2 {
                    if num, err := strconv.Atoi(v.Content[m].Value); err == nil {
                        item.Captures[num] = v.Content[m+1].Value
                    }
                }
            case "push", "set":
                names, err := g.targets(name, v, subst)
                if err != nil {
                    return nil, err
                }
                if k == "push" {
                    item.Push = names
                } else {
                    item.Set = names
                }
            case "pop":
                if v.Value == "true" {
                    item.Pop = 1
                } else if num, err := strconv.Atoi(v.Value); err == nil {
                    item.Pop = num
                }
            case "include":
                item.Include = v.Value
                keep = true
            case "branch":
                // the contexts tried in turn (-> branch: in the line)
                names, err := g.targets(name, v, subst)
                if err != nil {
                    return nil, err
                }
                item.Branch = names
            case "branch_point":
                item.Point = v.Value
            case "fail":
                item.Fail = v.Value
            case "embed":
                embed = true
                embedWhat = subst(v.Value)
            case "escape":
                escape = subst(v.Value)
            case "embed_scope":
                embedScope = v.Value
            case "escape_captures":
                escapeCaps = map[int]string{}
                for m := 0; m+1 < len(v.Content); m += 2 {
                    if num, err := strconv.Atoi(v.Content[m].Value); err == nil {
                        escapeCaps[num] = v.Content[m+1].Value
                    }
                }
            case "with_prototype":
                // patterns put first in the contexts pushed (and those
                // they push): a context of them, applied by withProtos
                g.anon++
                wp := fmt.Sprintf("%s-wp%d", name, g.anon)
                if _, err := g.readContext(wp, v, subst, true); err != nil {
                    return nil, err
                }
                item.WithProto = wp
            }
        }
        if embed && item.Skip == "" {
            // another language, to the escape: a context of its own,
            // colored as embed_scope says, left at the escape
            if escape == "" {
                item.Skip = "embed with no escape"
            } else {
                g.anon++
                en := fmt.Sprintf("%s-embed-%d", name, g.anon)
                // (the escape first: it ends the embedded language)
                items := []*Item{{Match: escape, Captures: escapeCaps, Pop: 1, Line: it.Line}}
                if embedWhat != "" {
                    items = append(items, &Item{Include: embedWhat, Line: it.Line, Embedded: true})
                }
                g.Contexts[en] = &Context{Name: en, Meta: embedScope, Anon: true, Prototype: false,
                    Items: items}
                g.Order = append(g.Order, en)
                item.Push = []string{en}
            }
        }
        if keep {
            c.Items = append(c.Items, item)
        }
    }
    return c, nil
}

// targets is the contexts a push or set names: a name, a list of names,
// or contexts given inline (which are named after the one they are in).
func (g *Grammar) targets(in string, v *yaml.Node, subst func(string) string) ([]string, error) {
    switch v.Kind {
    case yaml.ScalarNode:
        return []string{v.Value}, nil
    case yaml.SequenceNode:
        if len(v.Content) > 0 && v.Content[0].Kind == yaml.MappingNode {
            // one context, inline
            g.anon++
            name := fmt.Sprintf("%s-%d", in, g.anon)
            if _, err := g.readContext(name, v, subst, true); err != nil {
                return nil, err
            }
            return []string{name}, nil
        }
        var names []string
        for _, x := range v.Content {
            if x.Kind == yaml.ScalarNode {
                names = append(names, x.Value)
            } else if x.Kind == yaml.SequenceNode {
                g.anon++
                name := fmt.Sprintf("%s-%d", in, g.anon)
                if _, err := g.readContext(name, x, subst, true); err != nil {
                    return nil, err
                }
                names = append(names, name)
            }
        }
        return names, nil
    }
    return nil, fmt.Errorf("line %d: what to push is neither a name nor a list", v.Line)
}

// interpreters guesses, from a first_line_match, the #! programs it is
// for.
func interpreters(re string) []string {
    if !strings.Contains(re, "#!") {
        return nil
    }
    skip := map[string]bool{"usr": true, "bin": true, "env": true, "local": true, "opt": true, "S": true}
    var out []string
    seen := map[string]bool{}
    // (escapes are not names: \b, \s ...)
    re = regexp.MustCompile(`\\.`).ReplaceAllString(re[strings.Index(re, "#!"):], " ")
    for _, w := range regexp.MustCompile(`[A-Za-z][A-Za-z0-9_+.-]*`).FindAllString(re, -1) {
        if len(w) < 2 || skip[w] || seen[w] {
            continue
        }
        seen[w] = true
        out = append(out, w)
    }
    return out
}

// withProtos applies with_prototype: the contexts a push (set, branch)
// with one goes into are copied, as are those they go into or include
// in turn, each copy's rules after the with_prototype patterns -- as
// Sublime Text applies them while the context is on the stack.
func (g *Grammar) withProtos() {
    copied := map[string]bool{}
    var copyOf func(name string, wps []string) string
    copyOf = func(name string, wps []string) string {
        name = sublimeTarget(name)
        orig := g.Contexts[name]
        if orig == nil {
            return name
        }
        key := name + "+" + strings.Join(wps, "+")
        if g.Contexts[key] != nil {
            return key
        }
        // (each order of with_prototypes is a copy of its own: past so
        // many, the context is used as it is)
        if len(g.Contexts) >= maxContexts {
            if !g.wpTrimmed {
                g.wpTrimmed = true
                g.Notes = append(g.Notes, fmt.Sprintf("with_prototype: copies stopped at %d contexts", maxContexts))
            }
            return name
        }
        c := *orig
        c.Name, c.Anon = key, true
        c.WithProtos = append(append([]string(nil), wps...), orig.WithProtos...)
        g.Contexts[key] = &c
        copied[key] = true
        g.Order = append(g.Order, key)
        // (its prototype's pushes are inside the with_prototype too)
        if pn := orig.ProtoName; c.Prototype {
            if pn == "" {
                pn = "prototype"
            }
            if g.Contexts[pn] != nil && name != pn {
                c.ProtoName = copyOf(pn, wps)
            }
        }
        var items []*Item
        for _, it := range orig.Items {
            x := *it
            w := wps
            // (one already in force is not added again: a context that
            // pushes itself would otherwise be copied without end)
            if x.WithProto != "" && !slices.Contains(wps, x.WithProto) {
                w = append(append([]string(nil), wps...), x.WithProto)
            }
            each := func(l []string) []string {
                var out []string
                for _, t := range l {
                    out = append(out, copyOf(t, w))
                }
                return out
            }
            x.Push, x.Set, x.Branch = each(x.Push), each(x.Set), each(x.Branch)
            if inc := sublimeTarget(x.Include); inc != "" && g.Contexts[inc] != nil {
                x.Include = copyOf(inc, wps)
            }
            items = append(items, &x)
        }
        c.Items = items
        return key
    }
    for _, name := range append([]string(nil), g.Order...) {
        for _, it := range g.Contexts[name].Items {
            if it.WithProto == "" || copied[name] {
                continue
            }
            w := []string{it.WithProto}
            for _, l := range []*[]string{&it.Push, &it.Set, &it.Branch} {
                for i, t := range *l {
                    (*l)[i] = copyOf(t, w)
                }
            }
            if inc := sublimeTarget(it.Include); inc != "" && g.Contexts[inc] != nil {
                it.Include = copyOf(inc, w)
            }
            it.WithProto = "" // (applied)
        }
    }
}
