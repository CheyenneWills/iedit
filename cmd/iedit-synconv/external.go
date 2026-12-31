// Contexts of other grammars: what a grammar includes, pushes or embeds
// from another language's grammar --
//
//	scope:source.c              its main context
//	scope:source.c#comments     one of its contexts
//	Packages/C++/C.sublime-syntax#types
//	C.sublime-syntax#types      (a file beside it)
//
// -- is found (by scope, in Sublime Text's packages), read, and its
// contexts are copied in, named NAME#context (NAME from its scope:
// source.c gives c), with what they use of their own grammar renamed so
// too, and what they use of others' found in turn.
//
// Author: Cheyenne Wills (AI assisted by Claude)

package main

import (
    "fmt"
    "strings"
)

// ScopeFinder gives the grammar whose scope is scope: its text and place.
type ScopeFinder func(scope string) ([]byte, string, error)

// importer brings other grammars' contexts into one.
type importer struct {
    g        *Grammar
    load     Loader
    find     ScopeFinder
    where    string            // the grammar being converted
    prefix   map[string]string // a grammar (scope:..., or its path) -> its prefix
    used     map[string]bool   // prefixes given
    failed   map[string]string // a grammar that could not be read -> why
    imported int
    embed    bool // bring in whole languages pushed or embedded too
}

// isExternal: does reference r name another grammar?
func isExternal(r string) bool {
    return strings.HasPrefix(r, "scope:") || strings.Contains(r, ".sublime-syntax")
}

// resolveExternal copies in the contexts of other grammars that g's use,
// and renames the references to them.  It returns how many grammars it
// read.
//
// A whole language pushed or embedded (scope:source.js, with no
// #context) is brought in only with embed: an editor's file has one
// syntax, and a grammar that embeds many (Markdown's fenced code) would
// otherwise bring them all in; without it, an embedded language is a
// region to its escape, colored as embed_scope says.
func (g *Grammar) resolveExternal(where string, load Loader, find ScopeFinder, embed bool) int {
    im := &importer{g: g, load: load, find: find, where: where, prefix: map[string]string{},
        used: map[string]bool{}, failed: map[string]string{}, embed: embed}
    whole := func(r string) bool { return !embed && !strings.Contains(r, "#") }
    // (as long as copying in contexts brings in references to more)
    for pass := 0; pass < 20; pass++ {
        changed := false
        for _, name := range append([]string{}, g.Order...) {
            ctx := g.Contexts[name]
            for i, wp := range ctx.WithProtos {
                if !isExternal(wp) {
                    continue
                }
                if whole(wp) {
                    ctx.WithProtos[i] = ""
                } else if n, err := im.context(wp); err != nil {
                    ctx.WithProtos[i] = ""
                } else {
                    ctx.WithProtos[i] = n
                }
                changed = true
            }
            for _, it := range ctx.Items {
                if it.WithProto != "" && isExternal(it.WithProto) {
                    if whole(it.WithProto) {
                        it.WithProto = ""
                    } else if n, err := im.context(it.WithProto); err != nil {
                        it.Skip = "with_prototype " + it.WithProto + ": " + err.Error()
                        it.WithProto = ""
                    } else {
                        it.WithProto = n
                    }
                    changed = true
                }
                if it.Include != "" && isExternal(it.Include) && it.Embedded && whole(it.Include) {
                    // (an embedded language: not brought in)
                    it.Include = ""
                    it.Skip = "-"
                    changed = true
                    continue
                }
                if it.Include != "" && isExternal(it.Include) {
                    if n, err := im.context(it.Include); err != nil {
                        it.Skip = "include " + it.Include + ": " + err.Error()
                        it.Include = ""
                    } else {
                        it.Include = n
                    }
                    changed = true
                }
                for _, l := range [][]string{it.Push, it.Set, it.Branch} {
                    for i, t := range l {
                        // (skipped: the reference taken out, so the next
                        // pass does not find it again)
                        if isExternal(t) && whole(t) {
                            it.Skip = "it goes into another language (" + t + "): -embed brings it in"
                            l[i] = ""
                            changed = true
                            continue
                        }
                        if isExternal(t) {
                            if n, err := im.context(t); err != nil {
                                it.Skip = t + ": " + err.Error()
                                l[i] = ""
                            } else {
                                l[i] = n
                            }
                            changed = true
                        }
                    }
                }
            }
        }
        if !changed {
            break
        }
    }
    return im.imported
}

// context is the name, once copied in, of the context reference r names.
func (im *importer) context(r string) (string, error) {
    gram, ctx, _ := strings.Cut(r, "#")
    if ctx == "" {
        ctx = "main"
    }
    id := gram
    if why, ok := im.failed[id]; ok {
        return "", fmt.Errorf("%s", why)
    }
    p, ok := im.prefix[id]
    if !ok {
        var err error
        if p, err = im.read(id); err != nil {
            im.failed[id] = err.Error()
            return "", err
        }
    }
    if p == "" {
        // (this grammar itself: by its own scope)
        if im.g.Contexts[ctx] == nil {
            return "", fmt.Errorf("it has no context %s", ctx)
        }
        return ctx, nil
    }
    n := p + "#" + ctx
    if im.g.Contexts[n] == nil {
        return "", fmt.Errorf("it has no context %s", ctx)
    }
    return n, nil
}

// read reads grammar id (scope:..., or a path) and copies its contexts
// in; its prefix.
func (im *importer) read(id string) (string, error) {
    var data []byte
    var where string
    var err error
    if s, ok := strings.CutPrefix(id, "scope:"); ok {
        if s == im.g.Scope {
            im.prefix[id] = ""
            return "", nil
        }
        if im.find == nil {
            return "", fmt.Errorf("no grammar for scope %s here", s)
        }
        data, where, err = im.find(s)
    } else {
        data, where, err = im.load(id, im.where)
    }
    if err != nil {
        return "", err
    }
    g2, err := readGrammar(data, where, im.load)
    if err != nil {
        return "", fmt.Errorf("%s: %v", where, err)
    }
    if g2.Scope != "" && g2.Scope == im.g.Scope {
        im.prefix[id] = ""
        return "", nil
    }
    // its prefix: from its scope (source.c -> c), else its name
    p := g2.Scope
    for _, x := range []string{"source.", "text."} {
        p = strings.TrimPrefix(p, x)
    }
    if p == "" {
        p = strings.ToLower(g2.Name)
    }
    for base, n := p, 2; im.used[p]; n++ {
        p = fmt.Sprintf("%s%d", base, n)
    }
    im.used[p] = true
    im.prefix[id] = p
    if g2.Scope != "" {
        im.prefix["scope:"+g2.Scope] = p
    }
    im.imported++
    // its contexts, renamed; what they name of their own grammar, so too
    rename := func(r string) string {
        switch {
        case r == "":
            return r
        case r == "$self" || r == "$base":
            return p + "#main"
        case isExternal(r):
            return absolute(r, where)
        }
        return p + "#" + r
    }
    for _, name := range g2.Order {
        c := *g2.Contexts[name]
        c.Name = p + "#" + name
        c.ProtoName = p + "#prototype"
        var items []*Item
        for _, it := range c.Items {
            x := *it
            x.Include = rename(x.Include)
            x.Push = mapNames(x.Push, rename)
            x.Set = mapNames(x.Set, rename)
            x.Branch = mapNames(x.Branch, rename)
            // (its with_prototype is its grammar's context too)
            if x.WithProto != "" {
                x.WithProto = rename(x.WithProto)
            }
            items = append(items, &x)
        }
        c.Items = items
        c.WithProtos = mapNames(c.WithProtos, rename)
        im.g.Contexts[c.Name] = &c
        im.g.Order = append(im.g.Order, c.Name)
    }
    return p, nil
}

// absolute is reference r, made in the grammar at where, as one that
// says where it is wherever it is used: a grammar named beside where
// (in its package, or its directory) by its full place.
func absolute(r, where string) string {
    if strings.HasPrefix(r, "scope:") || strings.HasPrefix(r, "Packages/") {
        return r
    }
    file, ctx, hasCtx := strings.Cut(r, "#")
    if i := strings.Index(where, ".sublime-package:"); i >= 0 {
        member := where[i+len(".sublime-package:"):]
        dir := ""
        if j := strings.LastIndexByte(member, '/'); j >= 0 {
            dir = member[:j+1]
        }
        file = where[:i+len(".sublime-package:")] + dir + file
    } else if !strings.HasPrefix(file, "/") {
        if j := strings.LastIndexByte(where, '/'); j >= 0 {
            file = where[:j+1] + file
        }
    }
    if hasCtx {
        return file + "#" + ctx
    }
    return file
}

func mapNames(l []string, f func(string) string) []string {
    if l == nil {
        return nil
    }
    out := make([]string, len(l))
    for i, x := range l {
        out[i] = f(x)
    }
    return out
}
