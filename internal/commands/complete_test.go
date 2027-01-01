package commands_test

import (
    "os"
    "strings"
    "testing"

    "iedit/internal/commands"
    "iedit/internal/editor"
    "iedit/internal/tables"
)

func TestCompleteWord(t *testing.T) {
    tables.Init()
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
        _, w, ok := commands.CompleteWord(c.text, len(c.text)+1)
        if ok != c.ok || ok && w != c.word {
            t.Errorf("completeWord(%q) = %q, %v; want %q, %v", c.text, w, ok, c.word, c.ok)
        }
    }
    // the cursor in a word: no
    if _, _, ok := commands.CompleteWord("xedit notes more", 9); ok {
        t.Error("completed in the middle of a word")
    }
}

func TestComplete(t *testing.T) {
    tables.Init()
    d := t.TempDir()
    wd, _ := os.Getwd()
    os.Chdir(d)
    defer os.Chdir(wd)
    os.MkdirAll("src", 0755)
    for _, f := range []string{"notes.txt", "my file.txt", "src/a.c", "src/a.h", ".hidden"} {
        os.WriteFile(f, nil, 0644)
    }
    v := &editor.View{Fd: &editor.FData{}, Codec: editor.NewCodec("UTF8")}
    for _, c := range [][2]string{
        {"xedit no", "xedit notes.txt"},
        {"xedit my", "xedit my\\ file.txt"},
        {"xedit \"my", "xedit \"my file.txt\""},
        {"get sr", "get src/"},
        {"get src/a", "get src/a."},
        {"get src/a.c", "get src/a.c"},
        {"xedit .h", "xedit .hidden"},
    } {
        v.Cmdtext, v.Msgs = "", nil
        commands.Complete(v, c[0], len(c[0])+1)
        if v.Cmdtext != c[1] {
            t.Errorf("complete(%q) = %q, want %q (msgs %v)", c[0], v.Cmdtext, c[1], v.Msgs)
        }
    }
    // several, nothing more in common: listed (hidden files not offered)
    v.Cmdtext, v.Msgs = "", nil
    commands.Complete(v, "xedit ", 7)
    if v.Cmdtext != "" || len(v.Msgs) == 0 {
        t.Fatalf("no list: %q %v", v.Cmdtext, v.Msgs)
    }
    for _, m := range v.Msgs {
        if strings.Contains(m, ".hidden") {
            t.Errorf("a hidden file offered: %q", m)
        }
    }
    v.Cmdtext, v.Msgs = "", nil
    commands.Complete(v, "xedit zz", 9)
    if len(v.Msgs) != 1 || v.Msgs[0] != "No file matches" {
        t.Errorf("no match: %v", v.Msgs)
    }
}
