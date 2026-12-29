#  The REXX host for IEDIT macros: iedit-rexx-oorexx or iedit-rexx-regina.
#
#     make                 # for the interpreter installed
#     make REXX=oorexx     # for ooRexx
#     make REXX=regina     # for Regina
#     make install         # into LIBEXECDIR (in an unpacked tarball,
#                          # src/rexx: its libexec/iedit, by default)
#
#  The editor runs the one SET REXX (or the configuration file rexx)
#  names, from this directory.

CC ?= cc
# (the one whose header the compiler finds: ooRexx's rexx.h, else
# Regina's rexxsaa.h; the two cannot be installed together)
CFLAGS ?= -O2 -Wall

OOREXX_CFLAGS ?=
REXX ?= $(shell printf '\043include <rexx.h>\n' | \
	   $(CC) $(OOREXX_CFLAGS) -E -x c - >/dev/null 2>&1 \
	   && echo oorexx || echo regina)
OOREXX_LIBS ?= -lrexx -lrexxapi
REGINA_CFLAGS ?= $(shell regina-config --cflags 2>/dev/null)
REGINA_LIBS ?= $(shell regina-config --libs 2>/dev/null || echo -lregina)
INSTALL ?= install
# (in an unpacked tarball this is src/rexx, and the tree's bin/iedit
# looks for the host in its libexec/iedit)
LIBEXECDIR ?= $(if $(wildcard ../../bin/iedit),$(abspath ../../libexec/iedit))

all: iedit-rexx-$(REXX)

iedit-rexx-oorexx: iedit-rexx.c
	$(CC) $(CFLAGS) $(OOREXX_CFLAGS) -o $@ iedit-rexx.c $(OOREXX_LIBS)

iedit-rexx-regina: iedit-rexx.c
	$(CC) $(CFLAGS) -DREXX_REGINA $(REGINA_CFLAGS) -o $@ iedit-rexx.c \
	   $(REGINA_LIBS)

install: all
	@test -n "$(LIBEXECDIR)" || { \
	   echo "make install LIBEXECDIR=dir: where the editor looks"; exit 1; }
	$(INSTALL) -d $(DESTDIR)$(LIBEXECDIR)
	$(INSTALL) -m 755 iedit-rexx-$(REXX) $(DESTDIR)$(LIBEXECDIR)

clean:
	rm -f iedit-rexx-oorexx iedit-rexx-regina

.PHONY: all install clean
