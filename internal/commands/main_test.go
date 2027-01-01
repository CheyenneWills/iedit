// The package's tests start as every package's do.
package commands_test

import (
    "os"
    "testing"

    "iedit/internal/testkit"
)

func TestMain(m *testing.M) { os.Exit(testkit.TestMain(m)) }
