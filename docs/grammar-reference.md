# IEDIT grammar reference

The full reference for grammar files (`*.syn`): header directives,
patterns, states, productions, captures, variables, checks, extensions,
and converting other editors' grammars.  The editor's `HELP GRAMMARS`
is the short introduction; start there.

## Where grammars are

Each syntax is a file NAME.syn in a "syntax" directory of the
configuration path (HELP CONFIGURATION): ~/.config/iedit/syntax is
the usual place for your own.  $IEDIT_SYNTAX (directories separated
by colons) names the directories outright instead.  A grammar of
yours with the same "syntax" name as a shipped one replaces it.

SET SYNTAX RELOAD reads them all again; mistakes are shown as
messages with the file name and line.  QUERY SYNTAX * lists the
syntaxes and what picks them.  SET SYNTAX AUTO (the default)
chooses one by the file's name, then its extension, then the
interpreter on its #! line; SET SYNTAX name chooses one by name.

The editor comes with C, CSHARP, CSS, DIFF, DOCKERFILE, GAS (the GNU
assembler), GO, HLASM (IBM's assembler), HTML, ICON, INI, JAVA,
JAVASCRIPT, JSON, LUA, MAKE, MARKDOWN, NASM, PERL, PYTHON, REXX, RUBY,
RUST, SH, SNOBOL, SQL, TOML, TYPESCRIPT, XML and YAML --
good examples to start from: they are in the editor's syntax
directory (share/iedit/syntax where it is installed).

## A small example

```
# INI files
syntax INI
extensions ini cfg
keywords BUILTIN true false yes no

ws        ::= span(blank)
key       ::= pos(1) [ws] (break("=;") : TYPE) &("=")

state INIT
   pos(1) [ws] ";" rem             => COMMENT
   pos(1) "[" break("]") "]"       => LABEL
   key                             => none
   any(letters) [span(letters)]    => keywords
```

A grammar has header directives (syntax, extensions, keywords ...),
named patterns (productions, with ::=), and states, each holding a list
of rules.  # starts a comment anywhere outside a string.

## The lines of a grammar

```
syntax NAME
    Its name, for SET SYNTAX NAME (case-insensitive; stored in upper
    case).  Required.
extensions ext ...
    File extensions SET SYNTAX AUTO picks it by (without the dot;
    case does not matter).
names name ...
    Whole file names AUTO picks it by: Makefile, Dockerfile ...
interpreters name ...
    Programs on a #! first line that pick it: "python" picks it for
    #!/usr/bin/python3 and #!/usr/bin/env python.
keywords CLASS word ...
    Words a rule with the class "keywords" colors in CLASS.  Give
    as many keywords lines as you like, for one class or several.
fold
    Keywords match whatever their case (write them in lower case).
spell CLASS ...
    The classes whose text SET SPELL ON checks for spelling; TEXT is
    text no rule colors.  Without a spell line, COMMENT and STRING are
    checked.  Markdown's says TEXT COMMENT KEYWORD LABEL TYPE BUILTIN
    (its prose, not its code); HTML's, TEXT COMMENT.  SET SPELLCLASS
    can override this.  A file that extends a grammar may give its own.
color CLASS color ...
    The color a class gets unless SET SYNCOLOR gives it one: the
    same words as SET COLOR (RED, YELLOW ON BLUE, 208, RGB:ff8800,
    HIGH, UNDERLINE ...).
set NAME = cset
    A named set of characters, for any(), span() and the like.
NAME ::= pattern
let NAME = pattern
    A production: a named pattern, used by writing its name.
extend NAME
    This file adds to syntax NAME rather than being one of its own
    (* adds to every file, with a grammar or not): see "Adding to
    a grammar" below.
check
    The rules after it, up to the next state line, are checks: see
    "Checks" below.
state NAME [: PARENT] [oneline] [eol]
    The rules after it, up to the next state line, belong to this
    state.  A grammar must have an INIT state: every file starts
    in it.  ": PARENT": the state also has PARENT's rules, after
    its own; oneline: it lasts one line; eol: it ends with the line
    it is in (see "States" below).
```

## Rules

```
pattern => CLASS
pattern => CLASS -> STATE
pattern => CLASS -> push STATE ...
pattern => CLASS -> set STATE ...
pattern => CLASS -> pop [n]
pattern => CLASS -> branch POINT STATE STATE ...
pattern => CLASS -> fail POINT
```

Each line is colored from left to right.  At each position, the rules
of the current state are tried in order, and the first whose pattern
matches wins: its match is colored CLASS, and scanning resumes after
it.  Where no rule matches, that character is left uncolored and the
next one is tried.  Only a pattern's first match counts; as in SNOBOL,
a rule is not retried with an alternate match after it succeeds.

"-> STATE" changes state after the match; "-> push STATE" and
"-> pop" go into a state and come back out of it; "-> set STATE"
changes the state that was pushed (pop, then push).  push and set may
name several states, the last on top; "-> pop n" comes out of n.
The state at the end of a line is the state the next line starts
in: this is how a comment or string that goes on over several lines
is colored (see "States" below).

A rule must match at least one character -- one that matches nothing
is passed over -- unless it changes state: then the new state's rules
are tried at the same place.  So &("(") => none -> push ARGS goes
into ARGS where a "(" comes, and leaves the "(" to ARGS's rules; ""
=> none -> push A B goes into A and B at once.  At the end of a line
such rules are tried once more, so &(rpos(0)) => none -> pop leaves a
state there.  (After 16 consecutive zero-length state changes at the
same position, scanning advances to the next character.)

"-> branch POINT A B" tries one way, then another: it goes into A
(as push A), and marks the place as branch point POINT.  A rule
"-> fail POINT" later in the line goes back there -- what was
colored since is undone -- and goes into B instead, and so on.  So
"(a, b) => x" can be colored as parameters and "(a, b) + c" as an
expression, deciding at the ")":

```
&("(") => none -> branch P PARAMS EXPR
...
state PARAMS
   ")" &([span(" ")] "=>") => PAREN -> pop
   ")"                     => none -> fail P
```

A branch point lasts to the end of its line: whichever state is active
at line end is kept, and a fail on a later line (or for an unknown
branch point) does nothing.  Sublime Text grammars' branch and fail
become these (iedit-synconv).

```
CLASS may also be:
    keywords        look the word up in the keywords; a word that is
                    not one is not colored
    keywords/CLASS  a keyword's own class, else CLASS
    none            match it, but do not color it (the parts it
                    captures still are)
```

## Classes and colors

A class is any name you like.  The shipped grammars use KEYWORD,
TYPE, BUILTIN, COMMENT, STRING, NUMBER, PREPROC, LABEL, FUNCTION (a
name being defined), CALL (a name being called), PARAM (a
parameter's name, in C) and PAREN (the brackets round C's
parameters), which have colors to begin with (CALL, PARAM and PAREN
have none until you set them).  A class with
no color is not colored.  SET SYNCOLOR CLASS color sets one
(QUERY SYNCOLOR * lists them); a "color" line in the grammar gives a
class of its own a color.  Text that is not matched keeps the
color of the line it is on.

Bracket matching (CMATCH, the gutter, FOLD) ignores brackets in what
is colored COMMENT or STRING, so use those classes for comments and
strings.

## Patterns

Patterns are written much as in SNOBOL4:

```
"text" or 'text'    the text itself (\t \\ \" \' \xHH escapes)
a b                 a, then b (juxtaposition)
a | b               a, or else b
( a )               grouping
[ a ]               a, or nothing (optional)
any(cset)           one character in the set
notany(cset)        one character not in it
span(cset)          one or more characters in it (as many as there
                    are)
break(cset)         up to (not including) a character in it; fails
                    if there is none
breakx(cset)        the same, but can go on past one if what
                    follows does not match
len(n)              n characters
pos(n)              matches nothing, at column n: pos(1) is the
                    start of the line
rpos(n)             nothing, n characters before the end: rpos(0)
                    is the end of the line
tab(n) rtab(n)      up to that position
rem                 the rest of the line
arb                 as few characters as will do (then more, if
                    what follows needs them)
arbno(a)            a, any number of times (as few as will do)
bal                 a string with its brackets balanced, not empty:
                    "(" bal ")" matches (a, (b + c)); as few
                    characters as will do, then more, as arb
bal("([{}])")       the same, with the brackets given: openers, then
                    their closers in mirror order; bal() is bal
quoted(q)           a string in quotes q, where a backslash escapes
                    the next character: quoted('"') matches "a\"b"
doubled(q)          one where a doubled quote stands for one:
                    doubled("'") matches 'it''s'
&(a)                matches nothing, but only where a matches next
~(a)                matches nothing, only where a does not match
name                a production
a $ x   a . x       a, and its text given to variable x: at once,
                    or once the whole rule has matched (VARIABLES)
*x                  the text variable x holds
f(*x)               f with x's value as its argument: any(*x),
                    breakx(*x), len(*x) ...
```

A cset is one or more items concatenated: "strings" of characters,
set names, and the built-in sets letters, ucase, lcase, digits,
blank (a blank and a tab) and all.  ~item is every character not in
the item: any(letters "_") or span(~'"\\').

## Productions

"name ::= pattern" names a pattern, so a rule can say "funcdef"
rather than repeat it.  Productions may be used before they are
defined, and may use themselves, for things that nest -- balanced
brackets, for example:

```
parens    ::= "(" arbno(notany("()") | parens) ")"
```

(For balanced brackets, `"(" bal ")"` does the same in one pattern.  A
grammar with a production of its own called `bal` keeps it: a bare `bal`
there is that production; `bal()` and `bal("...")` are the built-in.)
Left recursion (a production referencing itself at the very start) is
not allowed and fails to match.

## Captures: coloring part of a match

item : CLASS colors what that part of the pattern matched in a class
of its own, overriding the rule's class:

```
set idc   = letters digits "_"
ident     ::= any(letters "_") [span(idc)]
funcdef   ::= ("def" : KEYWORD) span(blank) (ident : FUNCTION)

state INIT
   funcdef                         => none
```

colors "def" as a keyword and the name as FUNCTION, and the rest
(the blank) not at all.  (item : keywords/TYPE) colors a keyword in
its own class and any other word as TYPE.

## Looking ahead

&(pattern) checks what comes next without taking it, so a rule can
depend on what follows and still leave it to the other rules:

```
call      ::= (ident : CALL) &([ws] "(")
```

(ident as above; ws ::= span(blank).)

colors a name only if "(" follows it, and leaves the "(" and what
is in the brackets to be colored by the rules as usual.  ~(pattern)
is the opposite: only where the pattern does not match.  A capture
inside &( ) colors text after the token, unless a later token
colors it again.

## Variables: what a pattern has already matched

As in SNOBOL, a pattern can capture what part of it matched and match
the same text again later -- useful for delimiters whose closing text
matches the opening text:

```
item $ x      gives x the text item matched, at once: the rest of
              the pattern can use it
item . x      gives it only once the whole rule has matched: until
              then *x is still x's value from before
*x            matches the text x holds ("" if none)
f(*x)         uses x's value as f's argument when matching: a set
              for any, notany, span, break and breakx, a number
              for len, pos, rpos, tab and rtab
```

A string in whatever quote it starts with:

```
any("'\"`") $ q breakx(*q) *q   => STRING
```

Lua's long brackets, [[ ]], [=[ ]=], [==[ ]==] and so on:

```
"[" [span("=")] $ eq "[" arb "]" *eq "]"   => STRING
```

If a pattern backtracks to try another way, assignments made by $ along
the failed path are undone.  A variable used with * must be assigned
somewhere in the grammar, else it is an error.

### Variables over several lines

The variables a rule assigns travel with the state it transitions to
(-> STATE or -> push STATE): they persist across lines while that state
remains active, and are dropped when it exits.  Variables assigned by a
rule that stays in the same state last only until the end of the line.
So a closing delimiter can depend on an opener from an earlier line --
for example, a shell here-document, from sh.syn:

```
tagword   ::= any(letters "_") [span(idc)]
heretag   ::= "'" break("'") . tag "'" | tagword . tag

state INIT
   "<<" [ws] heretag               => STRING -> push HEREDOC

state HEREDOC : INIT
   pos(1) *tag rpos(0)             => STRING -> pop
   pos(1) rem                      => STRING
```

(HEREDOC's own rules match only in column 1, so the rest of the
<<EOF line is colored by INIT's rules; the document starts on the
next line.)  When the delimiter word changes, subsequent lines are
recolored as far as needed.

## States: things over several lines

A comment from /* to */ can run over many lines.  Rules for its
start send the lexer to another state, whose rules look for its end:

```
state INIT
   "/*" arb "*/"                   => COMMENT
   "/*" rem                        => COMMENT -> COMMENT

state COMMENT
   arb "*/"                        => COMMENT -> INIT
   rem                             => COMMENT
```

The first rule colors a comment that ends on its line.  If it does
not end there, the second colors the rest of the line and the next
line starts in COMMENT, where the comment goes on to its end.  The
same works for strings, here-documents, fenced code blocks and tags
with attributes over several lines.

### Going into a state and back

The state is really a stack of states, with the top one in effect.
"-> STATE" replaces the stack with STATE alone; "-> push STATE" pushes
STATE, and "-> pop" pops it to return to the previous state (INIT if
empty).  So brackets can be counted, and a comment can return to
whatever state it interrupted:

```
state INIT
   "/*" rem                        => COMMENT -> push COMMENT
   "("                             => none -> push PARENS

state PARENS : INIT
   "("                             => none -> push PARENS
   ")"                             => none -> pop

state COMMENT
   arb "*/"                        => COMMENT -> pop
   rem                             => COMMENT
```

A comment that starts inside brackets ends back in PARENS.  (The
stack holds up to 32 states; pushing beyond that replaces the top
entry.)  For comments that nest (REXX), push the comment state at each
"/*" and pop it at each "*/".

### Sharing rules

"state PARENS : INIT" gives PARENS INIT's rules as well as its own,
which are tried first.  A state that differs from another in a rule
or two needs only those rules.

### A state for one line, or to the end of one

A state declared oneline lasts one line: if a line starts in it and
does not explicitly change state, it pops at the end of that line (as
-> pop).  It is for rules that depend on the preceding line -- in
c.syn, a line of type words alone (static int) goes to AFTERTYPE,
where a name in column 1 followed by "(" is a function being defined:

```
state AFTERTYPE : INIT oneline
   gnudef                          => none -> PARAMS
```

Elsewhere such a name is a call.

A state declared eol ends at the end of the line it is in, however
it was entered (as -> pop): for what runs to the end of a line, but
can have things of its own inside it.

```
state INIT
   "#"                             => PREPROC -> push DIRECTIVE

state DIRECTIVE : INIT eol
   len(1)                          => PREPROC
```

When a line changes, it is colored again, and the lines after it
too if the state it ends in changes (typing "/*" colors the rest of
the file as a comment until the "*/" is typed).

## Checks: marking what you want to see

Checks mark things you want to notice -- trailing blanks, blanks
before a tab, "if(" without a blank -- in a color of their own, over
the ordinary coloring.  They come after a "check" line:

```
color BADSPACE DEFAULT ON RED
check
   span(blank) rpos(0)      => BADSPACE    # trailing blanks
   span(" ") &("\t")        => BADSPACE    # blanks before a tab
   "        " span(" ")     => BADSPACE    # more than 8 blanks
   ("if" | "while") ~(any(idc)) &("(")  => BADSTYLE
                 not COMMENT STRING "a blank between if and ("
```

(The last check is one line in a grammar file; idc is the set of
characters a name may have, as above.)  A check is:

```
pattern => CLASS [not CLASS ...] ["message"]
```

- A check does not take part in coloring: after a line is colored,
  each check is tried at every place in it, and what it matches is
  marked with its class, over the colors already there.  So a check
  sees comments and strings too.
- "not CLASS ..." skips places where a token of those classes starts:
  not COMMENT STRING keeps the "if(" check out of comments and strings.
- "message" is shown on the message line when the current line has
  such a mark and there is no other message (a language server's
  diagnostics come first).
- Give the class a color with a background (ON RED, ON RGB:5f0000),
  or marked blanks cannot be seen.

## Adding to a grammar

A file that starts with "extend NAME" adds to syntax NAME, rather
than replacing it: its keywords, checks and the rules of its states
are added to those the syntax has, and its patterns may use the
syntax's sets and productions.  "extend *" adds to every file --
every syntax, and files with no grammar (with SET SYNTAX AUTO) -- and
is the place for checks like trailing blanks.  Put such files in your
syntax directory (~/.config/iedit/syntax), with any name ending .syn:

```
# my style checks for C
extend C
color BADSTYLE DEFAULT ON MAGENTA
flow      ::= ("if" | "while" | "for" | "switch") ~(any(idc))
check
   flow &("(")  => BADSTYLE not COMMENT STRING "a blank after if"
```

Several files may extend the same syntax.  SET SYNTAX RELOAD reads
them again.

## Converting another editor's grammar

iedit-synconv (a program of its own, installed with the editor)
converts a Sublime Text grammar (.sublime-syntax), or a TextMate
one (.tmLanguage, or VS Code's .tmLanguage.json), into one of these:

```
iedit-synconv -o ~/.config/iedit/syntax/foo.syn Foo.sublime-syntax
iedit-synconv Python.sublime-package:Python.sublime-syntax
```

It reads one from inside a .sublime-package (as Sublime Text ships
its own), and what a grammar extends or uses of another language's
grammar (scope:source.c#comments, source.c#comments) from Sublime
Text's packages and VS Code's extensions (by scope).  A whole
language embedded in another (code in Markdown, a script in HTML)
is a region to its end, unless -embed brings that language in too
-- which can make a grammar very big.

Each context becomes a state, each match a rule; scopes become the
classes (-show-map lists how; -map file changes it).  A rule that
cannot be expressed in IEDIT's grammar syntax is left in as a comment
with the reason, and one that is only approximate is marked
"approximately"; the counts appear at the top.  branch and fail become
-> branch and -> fail (backtracking within a line); with_prototype's
patterns are prepended to copies of the states it covers.  Of Sublime
Text's own grammars (with those its packages keep for embedding), 998
rules in 1000 convert.

## Tips

- QUERY SYNRULE (in the editor, HELP QUERY SYNRULE) says which rule
  colored a place, from what class, in what state: put it on a key,
  and point at what is colored wrongly.
- Put the most particular rules first: a comment's rule before the
  rule for an operator that starts the same way.
- Productions with captures, lookahead or nesting are slower than
  plain patterns; a rule a line tries often (identifiers) is best
  kept simple.
- A pattern that can match the same text in many ways (a repeat
  inside a repeat, arbno(arbno("a") | "a")) can take very long on
  a long line.  Each line has a limit on the work its matching may
  do (200,000 steps); past it the rest of the line is left
  uncolored, and a message says so when the line is current.
- A rule that matches nothing (a pattern made only of optional
  parts, or a lookahead) is passed over unless it changes state.
- Copy a shipped grammar of a language like yours, and change it.
