#!/usr/bin/env python3
"""Drive a full-screen program in a pty and render what it draws.

Usage: vt.py [-r ROWS] [-c COLS] [-a] [-w SECS] [--inband] -- prog args... <<< script

With --inband the terminal reports its size in-band (DEC mode 2048): it
answers the DECRQM query for the mode, sends a size report when the
program turns the mode on, and on resize sends only the report (the
pty's own size, which stty reads, stays as it was).

The script (stdin) holds one action per line:
    keys <names...>   send named keys (see KEYS) or 'text:...' literal text
    text <literal>    send literal text (rest of line)
    wait <secs>       pause
    screen            dump the rendered screen (with -a, an attribute map too)
    cursor            print the cursor position (1-based row,col)
    resize R C        change the window size (and send SIGWINCH)
    shell CMD         run CMD with sh (in the current directory)
    status            wait for the program to end, and print its exit status
    clipboard         print what the program last put on the clipboard (OSC 52)
    title             print the window's title (OSC 0 or 2; CSI 22/23 t save
                      and restore it)
    mouse W ROW COL [MOD]  send a mouse event: W is press, drag, release,
                      wheelup or wheeldown (SGR mode); MOD is shift, alt or
                      ctrl (held)
    paste TEXT        send TEXT as a bracketed paste (\n is a newline)
Lines starting with '#' are ignored.  The screen is dumped at the end too.
Only the subset of VT100/xterm sequences the editor emits is understood.

Author: Cheyenne Wills (AI assisted by Claude)
"""
import os, pty, select, sys, time, re, argparse, signal, struct, fcntl, termios
import codecs

KEYS = {
    'enter': b'\r', 'tab': b'\t', 'btab': b'\x1b[Z', 'esc': b'\x1b',
    'bs': b'\x7f', 'up': b'\x1b[A', 'down': b'\x1b[B', 'right': b'\x1b[C',
    'left': b'\x1b[D', 'home': b'\x1b[H', 'end': b'\x1b[F', 'ins': b'\x1b[2~',
    'del': b'\x1b[3~', 'pgup': b'\x1b[5~', 'pgdn': b'\x1b[6~',
    'f1': b'\x1bOP', 'f2': b'\x1bOQ', 'f3': b'\x1bOR', 'f4': b'\x1bOS',
    'f5': b'\x1b[15~', 'f6': b'\x1b[17~', 'f7': b'\x1b[18~', 'f8': b'\x1b[19~',
    'f9': b'\x1b[20~', 'f10': b'\x1b[21~', 'f11': b'\x1b[23~', 'f12': b'\x1b[24~',
    's-f1': b'\x1b[1;2P', 's-f3': b'\x1b[1;2R', 's-f5': b'\x1b[15;2~',
    's-f12': b'\x1b[24;2~', 'c-k': b'\x0b', 'c-e': b'\x05', 'c-l': b'\x0c',
    'a-1': b'\x1b1', 'a-2': b'\x1b2', 'a-3': b'\x1b3',
    'c-tab': b'\x1b[27;5;9~', 'c-tab-u': b'\x1b[9;5u', 'a-tab': b'\x1b\t',
    'a-enter': b'\x1b\r',
    'c-c': b'\x03', 'c-x': b'\x18', 'c-v': b'\x16', 'c-z': b'\x1a',
    'c-space': b'\x00', 'space': b' ', 'c-t': b'\x14', 'c-p': b'\x10',
    'c-]': b'\x1d', 'a-s': b'\x1bs',
    # (modified keys, as xterm sends them: CSI 1;m X and CSI n;m ~)
    's-up': b'\x1b[1;2A', 'a-up': b'\x1b[1;3A', 'c-up': b'\x1b[1;5A', 'c-down': b'\x1b[1;5B',
    'c-home': b'\x1b[1;5H', 'a-home': b'\x1b[1;3H', 'c-end': b'\x1b[1;5F', 'a-s-left': b'\x1b[1;4D',
    'c-s-del': b'\x1b[3;6~', 'c-pgdn': b'\x1b[6;5~', 'c-f5': b'\x1b[15;5~',
}
# Ctrl-A .. Ctrl-Z (those not named above: c-i is Tab, c-m Enter), and
# Alt-A .. Alt-Z
for _c in 'abcdefghijklmnopqrstuvwxyz':
    KEYS.setdefault('c-' + _c, bytes([ord(_c) - 96]))
    KEYS.setdefault('a-' + _c, b'\x1b' + _c.encode())

class VT:
    def __init__(s, rows, cols):
        s.rows, s.cols = rows, cols
        s.clear()
        s.r = s.c = 0
        s.attr = ''
        s.buf = ''
        s.dec = codecs.getincrementaldecoder('utf-8')(errors='replace')
        s.osc52 = None
        s.title = 'TERMINAL'                   # the window's title
        s.titles = []                          # saved by CSI 22 t
        s.inband = False                       # --inband: can report sizes
        s.mode2048 = False                     # the program turned them on
        s.replies = []                         # bytes to send the program
    def clear(s):
        s.ch = [[' '] * s.cols for _ in range(s.rows)]
        s.at = [[''] * s.cols for _ in range(s.rows)]
    def feed(s, data):
        s.buf += s.dec.decode(data)            # the terminal is UTF-8
        txt = s.buf
        i = 0
        while i < len(txt):
            ch = txt[i]
            if ch == '\x1b' and txt[i+1:i+2] == ']':
                # OSC ... BEL or ST: keep an OSC 52 clipboard payload
                m = re.match(r'\x1b\](.*?)(\x07|\x1b\\)', txt[i:], re.S)
                if not m:
                    if len(txt) - i < 4096: break
                    i += 1; continue
                if m.group(1)[:2] in ('0;', '2;'):
                    s.title = m.group(1)[2:]
                if m.group(1).startswith('52;'):
                    import base64
                    # (one that is not base64, or has no data: noted as such)
                    try:
                        s.osc52 = base64.b64decode(m.group(1).split(';', 2)[2]).decode('utf-8', 'replace')
                    except (IndexError, ValueError):
                        s.osc52 = '(bad OSC 52: %r)' % m.group(1)
                i += m.end(); continue
            if ch == '\x1b':
                m = re.match(r'\x1b\[([?0-9;]*)[ -/]*([@-~])', txt[i:])
                if not m:
                    if len(txt) - i < 16:      # incomplete sequence: keep it
                        break
                    i += 1; continue
                s.csi(m.group(1), m.group(2)); i += m.end(); continue
            if ch == '\r': s.c = 0
            elif ch == '\n': s.r = min(s.rows - 1, s.r + 1)
            elif ch == '\b': s.c = max(0, s.c - 1)
            elif ch == '\a': pass
            elif ord(ch) >= 32:
                if s.c < s.cols and s.r < s.rows:
                    s.ch[s.r][s.c] = ch; s.at[s.r][s.c] = s.attr
                s.c = min(s.cols - 1, s.c + 1) if s.c < s.cols - 1 else s.cols
            i += 1
        s.buf = txt[i:]
    def csi(s, p, f):
        nums = [int(x) if x else 0 for x in p.lstrip('?').split(';')] if p else []
        # XTWINOPS 22 and 23: save and restore the title
        if f == 't' and nums and nums[0] == 22:
            s.titles.append(s.title); return
        if f == 't' and nums and nums[0] == 23:
            if s.titles: s.title = s.titles.pop()
            return
        # DECRQM for mode 2048, and turning the mode on or off
        if p == '?2048' and f == 'p':
            s.replies.append('\x1b[?2048;%d$y' % ((1 if s.mode2048 else 2)
                                                  if s.inband else 0))
            return
        if p == '?2048' and f in 'hl' and s.inband:
            s.mode2048 = f == 'h'
            if s.mode2048: s.report()
            return
        if f == 'H':
            r = (nums[0] if nums else 1) or 1
            c = (nums[1] if len(nums) > 1 else 1) or 1
            # (kept on the screen, as a terminal keeps it)
            s.r, s.c = min(r, s.rows) - 1, min(c, s.cols) - 1
        elif f == 'J': s.clear()
        elif f == 'K':
            if s.r < s.rows:   # (a row past a screen made smaller: none)
                for c in range(s.c, s.cols): s.ch[s.r][c] = ' '; s.at[s.r][c] = s.attr
        elif f == 'm':
            codes = nums or [0]
            a = set(s.attr.split(',')) - {''}
            def color(kind, name):
                return {x for x in a if not x.startswith(kind)} | {kind + name}
            i = 0
            while i < len(codes):
                n = codes[i]; i += 1
                if n == 0: a = set()
                elif n == 1: a.add('B')
                elif n == 4: a.add('U')
                elif n == 5: a.add('K')
                elif n == 7: a.add('R')
                elif 30 <= n <= 37: a = color('f', '%d' % (n - 30))
                elif 40 <= n <= 47: a = color('b', '%d' % (n - 40))
                elif 90 <= n <= 97: a = color('f', '%d' % (n - 82))
                elif 100 <= n <= 107: a = color('b', '%d' % (n - 92))
                elif n in (38, 48):              # 256 colors or RGB
                    k = 'f' if n == 38 else 'b'
                    # (cut short: what is there passed over, not a crash)
                    if codes[i:i + 1] == [5] and len(codes) > i + 1:
                        a = color(k, '%d' % codes[i + 1]); i += 2
                    elif codes[i:i + 1] == [2] and len(codes) > i + 3:
                        a = color(k, '#%02x%02x%02x' % tuple(codes[i + 1:i + 4])); i += 4
                    else:
                        i = len(codes)
            s.attr = ','.join(sorted(a))
    def report(s):
        s.replies.append('\x1b[48;%d;%d;%d;%dt' % (s.rows, s.cols,
                                                   s.rows * 16, s.cols * 8))
    def dump(s, attrs=False):
        out = ['+' + '-' * s.cols + '+']
        for row in s.ch: out.append('|' + ''.join(row) + '|')
        out.append('+' + '-' * s.cols + '+')
        if attrs:
            legend = {}
            for r in range(s.rows):
                line = ''
                for c in range(s.cols):
                    a = s.at[r][c]
                    if a not in legend: legend[a] = chr(ord('a') + len(legend)) if len(legend) < 26 else '?'
                    line += legend[a]
                out.append(line)
            for a, k in legend.items(): out.append('  %s = %s' % (k, a or 'plain'))
        return '\n'.join(out)

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('-r', type=int, default=24); ap.add_argument('-c', type=int, default=80)
    ap.add_argument('-a', action='store_true'); ap.add_argument('-w', type=float, default=0.3)
    ap.add_argument('--inband', action='store_true')
    ap.add_argument('prog', nargs=argparse.REMAINDER)
    o = ap.parse_args()
    prog = o.prog[1:] if o.prog and o.prog[0] == '--' else o.prog
    pid, fd = pty.fork()
    if pid == 0:
        os.environ['TERM'] = 'xterm'
        os.execvp(prog[0], prog)
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack('HHHH', o.r, o.c, 0, 0))
    vt = VT(o.r, o.c)
    vt.inband = o.inband
    def send(b):
        """Write b to the program; a program that has ended is not a crash
        (what is left of the script finds it gone)."""
        try: os.write(fd, b)
        except OSError: pass
    def pump(t):
        end = time.time() + t
        while True:
            left = end - time.time()
            if left <= 0: break
            rd, _, _ = select.select([fd], [], [], left)
            if not rd: break
            try: data = os.read(fd, 65536)
            except OSError: return False
            if not data: return False
            vt.feed(data)
            while vt.replies:
                send(vt.replies.pop(0).encode())
        return True
    alive = pump(o.w * 3)
    for line in sys.stdin:
        line = line.rstrip('\n')
        if not line.strip() or line.lstrip().startswith('#'): continue
        cmd, _, rest = line.strip().partition(' ')
        if cmd == 'keys':
            for k in rest.split():
                send(k[5:].encode() if k.startswith('text:') else KEYS[k.lower()])
                alive = pump(o.w) and alive
        elif cmd == 'text':
            send(rest.encode('utf-8')); alive = pump(o.w) and alive
        elif cmd == 'wait': alive = pump(float(rest)) and alive
        elif cmd == 'screen': print(vt.dump(o.a))
        elif cmd == 'cursor': print('cursor %d,%d' % (vt.r + 1, vt.c + 1))
        elif cmd == 'clipboard': print('clipboard %r' % vt.osc52)
        elif cmd == 'title': print('title %r' % vt.title)
        elif cmd == 'mouse':
            # mouse press|drag|release|wheelup|wheeldown ROW COL (SGR 1006)
            what, r, c, *mod = rest.split()
            b, f = {'press': (0, 'M'), 'drag': (32, 'M'), 'release': (0, 'm'),
                    'middle': (1, 'M'), 'middle-release': (1, 'm'),
                    'right': (2, 'M'), 'right-release': (2, 'm'),
                    'mouse4': (128, 'M'), 'mouse5': (129, 'M'),
                    'wheelup': (64, 'M'), 'wheeldown': (65, 'M'),
                    'wheelleft': (66, 'M'), 'wheelright': (67, 'M')}[what]
            b += sum({'shift': 4, 'alt': 8, 'ctrl': 16}[m] for m in mod)
            send(('\x1b[<%d;%s;%s%s' % (b, c, r, f)).encode())
            alive = pump(o.w) and alive
        elif cmd == 'paste':
            # the terminal's paste, bracketed; \n in the text is a newline
            send(b'\x1b[200~' + rest.replace('\\n', '\r').encode('utf-8') +
                     b'\x1b[201~')
            alive = pump(o.w) and alive
        elif cmd == 'status':
            # wait (up to 5 s) for the program to end; its exit status
            end = time.time() + 5
            st = None
            while time.time() < end:
                pump(0.1)
                p, w = os.waitpid(pid, os.WNOHANG)
                if p:
                    st = os.waitstatus_to_exitcode(w)
                    break
            print('status %s' % ('(still running)' if st is None else st))
        elif cmd == 'shell':
            os.system(rest)
        elif cmd == 'resize':
            r, c = map(int, rest.split())
            vt.rows, vt.cols = r, c
            vt.clear()
            vt.r, vt.c = min(vt.r, r - 1), min(vt.c, c - 1)
            if vt.mode2048:
                # only the in-band report: the program must use it
                vt.report()
                send(vt.replies.pop(0).encode())
            else:
                fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack('HHHH', r, c, 0, 0))
                os.kill(pid, signal.SIGWINCH)
            alive = pump(o.w * 3) and alive   # the editor polls the size
    pump(o.w)
    print(vt.dump(o.a)); print('cursor %d,%d' % (vt.r + 1, vt.c + 1))
    try:
        os.kill(pid, signal.SIGTERM)
    except ProcessLookupError: pass

main()
