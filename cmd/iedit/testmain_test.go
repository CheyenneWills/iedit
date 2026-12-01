package main

import (
    "os"
    "testing"
)

// TestMain runs the tests from the top of the source tree, where the
// grammars, the help and the tests' files are.
func TestMain(m *testing.M) {
    if err := os.Chdir("../.."); err != nil {
        panic(err)
    }
    // (not what this machine has in /etc/iedit: TestSysConfDir sets
    // its own)
    sysConfDirX = "/nonexistent/iedit-test-sysconf"
    // (as -nosys: not what this machine has in /etc/iedit;
    // TestSysConfDir turns it off for itself)
    nosys = true
    os.Exit(m.Run())
}
