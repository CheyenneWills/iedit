// The pseudo-terminal SHELL -TERMINAL runs a command in, on Linux
// (output.go; elsewhere pty_other.go).
//
// Author: Cheyenne Wills (AI assisted by Claude)

package utils

import (
    "os"
    "strconv"
    "syscall"

    "golang.org/x/sys/unix"
)

// PtyOpen opens a pseudo-terminal cols wide: its master and slave.
func PtyOpen(cols, rows int) (*os.File, *os.File, error) {
    m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
    if err != nil {
        return nil, nil, err
    }
    fd := int(m.Fd())
    if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
        m.Close()
        return nil, nil, err
    }
    n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
    if err != nil {
        m.Close()
        return nil, nil, err
    }
    s, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
    if err != nil {
        m.Close()
        return nil, nil, err
    }
    unix.IoctlSetWinsize(int(s.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)})
    return m, s, nil
}
