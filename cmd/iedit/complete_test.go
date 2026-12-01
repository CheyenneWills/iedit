package main

import (
    "os"
    "strings"
    "testing"
)

func TestCompleteWord(t *testing.T) {
    edInit()
    for _, c := range []struct {
        text, word string
        ok         bool
    }{
        {"xedit no", "no", true},
        {"x src/ma", "src/ma", true},       // (X is IEDIT)
        {"  get a b", "b", true},           // (the last word)
        {"xedit my\\ fi", "my\\ fi", true}, // (an escaped blank)
        {"xedit \"my fi", "\"my fi", true}, // (in quotes)
        {"xedit ", "", true},
        {"locate no", "", false},
        {"xedit no (pick", "", false}, // (options)
        {"xedit", "", false},
        {"zzzz no", "", false},
    } {
        _, w, ok := completeWord(c.text, len(c.text)+1)
        if ok != c.ok || ok && w != c.word {
            t.Errorf("completeWord(%q) = %q, %v; want %q, %v", c.text, w, ok, c.word, c.ok)
        }
    }
    // the cursor in a word: no
    if _, _, ok := completeWord("xedit notes more", 9); ok {
        t.Error("completed in the middle of a word")
    }
}

func TestComplete(t *testing.T) {
    edInit()
    d := t.TempDir()
    wd, _ := os.Getwd()
    os.Chdir(d)
    defer os.Chdir(wd)
    os.MkdirAll("src", 0755)
    for _, f := range []string{"notes.txt", "my file.txt", "src/a.c", "src/a.h", ".hidden"} {
        os.WriteFile(f, nil, 0644)
    }
    v := &View{fd: &FData{}, codec: newCodec("UTF8")}
    for _, c := range [][2]string{
        {"xedit no", "xedit notes.txt"},
        {"xedit my", "xedit my\\ file.txt"},
        {"xedit \"my", "xedit \"my file.txt\""},
        {"get sr", "get src/"},
        {"get src/a", "get src/a."},
        {"get src/a.c", "get src/a.c"},
        {"xedit .h", "xedit .hidden"},
    } {
        v.cmdtext, v.msgs = "", nil
        complete(v, c[0], len(c[0])+1)
        if v.cmdtext != c[1] {
            t.Errorf("complete(%q) = %q, want %q (msgs %v)", c[0], v.cmdtext, c[1], v.msgs)
        }
    }
    // several, nothing more in common: listed (hidden files not offered)
    v.cmdtext, v.msgs = "", nil
    complete(v, "xedit ", 7)
    if v.cmdtext != "" || len(v.msgs) == 0 {
        t.Fatalf("no list: %q %v", v.cmdtext, v.msgs)
    }
    for _, m := range v.msgs {
        if strings.Contains(m, ".hidden") {
            t.Errorf("a hidden file offered: %q", m)
        }
    }
    v.cmdtext, v.msgs = "", nil
    complete(v, "xedit zz", 9)
    if len(v.msgs) != 1 || v.msgs[0] != "No file matches" {
        t.Errorf("no match: %v", v.msgs)
    }
}
