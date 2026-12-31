/*
 *  File:     iedit-rexx.c
 *
 *  Subject:  Run a REXX macro for IEDIT
 *
 *  Author:   Cheyenne Wills (AI assisted by Claude)
 *
 *  Date:     November 18, 2026
 *
 *  Copyright (C) 2026 by Cheyenne Wills.
 *  SPDX-License-Identifier: 0BSD (see LICENSE)
 *
 *  IEDIT runs a macro as a child process that talks to it over its
 *  standard input and output (see macro.go and macrojson.go).  This
 *  program is such a child for macros written in REXX: it runs the macro
 *  in a REXX interpreter through the SAA API, which ooRexx and Regina
 *  both have.  It speaks the protocol's JSON form -- PROTOCOL JSON, then
 *  one JSON object a line each way:
 *
 *     a command for the XEDIT or IEDIT environment   {"cmd":"command"};
 *                                                    the editor does
 *                                                    EXTRACT and READ
 *                                                    in it too, and the
 *                                                    reply's "vars" set
 *                                                    the stems (CURLINE.3)
 *                                                    and its "queue" is
 *                                                    stacked for PULL
 *     SAY, and trace output                          {"msg":"text"}
 *     PULL (or PARSE PULL) with the queue empty      {"read":""}
 *     the end of the macro                           {"exit":rc}
 *
 *  The macro's initial environment is XEDIT, as on CMS.  Its argument
 *  string is $IEDIT_ARGS (else the arguments after the file name, joined).
 *  The REXX return code of a command is the editor's (0 done, 1 Top or
 *  End of File, 2 not found, 3 other error, 5 bad operand, -3 unknown
 *  command); a positive one raises ERROR, a negative one FAILURE.
 *
 *  Build with -DREXX_REGINA for Regina, else for ooRexx (rexx/Makefile).
 *
 *  Usage: iedit-rexx macrofile [args ...]
 */

#include <ctype.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#ifdef REXX_REGINA
#define INCL_REXXSAA
#include <rexxsaa.h>

/* Regina: the SAA API's classic types */
#define SUBCOM_HANDLER(f) \
   APIRET APIENTRY f(PRXSTRING cmd, PUSHORT flags, PRXSTRING ret)
#define EXIT_HANDLER(f)   LONG APIENTRY f(LONG fn, LONG sub, PEXIT parm)
/* (the header's own handler types: a cast to PFN, a function of no
   arguments in C23, is refused by newer compilers) */
#define SUBCOM_PFN        RexxSubcomHandler *
#define EXIT_PFN          RexxExitHandler *
typedef RXSTRING arg_rxstring;
typedef PRXSTRING queue_rxstring;
#else
#include <rexx.h>

/* ooRexx */
#define SUBCOM_HANDLER(f) \
   RexxReturnCode REXXENTRY f(PCONSTRXSTRING cmd, unsigned short *flags, \
                              PRXSTRING ret)
#define EXIT_HANDLER(f)   int REXXENTRY f(int fn, int sub, PEXIT parm)
#define SUBCOM_PFN        REXXPFN
#define EXIT_PFN          REXXPFN
typedef CONSTANT_RXSTRING arg_rxstring;
typedef PCONSTRXSTRING queue_rxstring;
#endif

#define EXIT_NAME   "IEDITSIO"

static FILE *to_ed;                     /* requests to the editor */
static FILE *from_ed;                   /* its replies */
static const char *macro_name;

/*  p, unless memory has run out: then the macro ends. */
static void *need(void *p)
{
   if (p == NULL) {
      fprintf(stderr, "%s: out of memory\n", macro_name);
      exit(3);
   }
   return p;
}

/*
 *  Write n bytes of s as a JSON string: UTF-8 as it is, a byte that is
 *  not part of UTF-8 as \udc80..\udcff (the editor reads it back as the
 *  byte).
 */
static void put_jstr(const char *s, size_t n)
{
   const unsigned char *u = (const unsigned char *) s;
   size_t i = 0, k, len;

   fputc('"', to_ed);
   while (i < n) {
      unsigned char c = u[i];

      if (c < 0x80) {
         if (c == '"' || c == '\\')
            fprintf(to_ed, "\\%c", c);
         else if (c == '\n')
            fputs("\\n", to_ed);
         else if (c == '\r')
            fputs("\\r", to_ed);
         else if (c == '\t')
            fputs("\\t", to_ed);
         else if (c < 32 || c == 127)
            fprintf(to_ed, "\\u%04x", c);
         else
            fputc(c, to_ed);
         i++;
         continue;
      }
      /* (a whole UTF-8 sequence as it is) */
      len = c >= 0xF0 && c <= 0xF4 ? 4 : c >= 0xE0 ? 3 : c >= 0xC2 && c < 0xE0 ? 2 : 0;
      if (len > 0 && i + len <= n) {
         for (k = 1; k < len && (u[i + k] & 0xC0) == 0x80; k++)
            ;
         if (k == len) {
            fwrite(u + i, 1, len, to_ed);
            i += len;
            continue;
         }
      }
      fprintf(to_ed, "\\udc%02x", c);
      i++;
   }
   fputc('"', to_ed);
}

/*  Send a request: {"key":"text"} (text n bytes). */
static void send(const char *key, const char *text, size_t n)
{
   fprintf(to_ed, "{\"%s\":", key);
   put_jstr(text, n);
   fputs("}\n", to_ed);
   fflush(to_ed);
}

/*
 *  The next reply line from the editor, without its newline, in a buffer
 *  the next call reuses.  The editor going away ends the macro.
 */
static char *reply_line(void)
{
   static char *line = NULL;
   static size_t size = 0;
   ssize_t n;

   n = getline(&line, &size, from_ed);
   if (n < 0) {
      fprintf(stderr, "%s: the editor went away\n", macro_name);
      exit(3);
   }
   if (n > 0 && line[n - 1] == '\n')
      line[--n] = '\0';
   return line;
}

/*
 *  Reading the JSON reply.  A string is decoded into a buffer the caller
 *  frees; what is not wanted is skipped.
 */
static const char *jp;          /* where the reader is */

static void jspace(void)
{
   while (*jp == ' ' || *jp == '\t' || *jp == '\r' || *jp == '\n')
      jp++;
}

static int hex4(const char *s, unsigned *v)
{
   unsigned x = 0;
   int i;

   for (i = 0; i < 4; i++) {
      int c = s[i];

      x <<= 4;
      if (c >= '0' && c <= '9')
         x |= (unsigned) (c - '0');
      else if (c >= 'a' && c <= 'f')
         x |= (unsigned) (c - 'a' + 10);
      else if (c >= 'A' && c <= 'F')
         x |= (unsigned) (c - 'A' + 10);
      else
         return 0;
   }
   *v = x;
   return 1;
}

/*  Append code point c to b as UTF-8. */
static size_t put_utf8(char *b, unsigned c)
{
   if (c < 0x80) {
      b[0] = (char) c;
      return 1;
   }
   if (c < 0x800) {
      b[0] = (char) (0xC0 | c >> 6);
      b[1] = (char) (0x80 | (c & 0x3F));
      return 2;
   }
   if (c < 0x10000) {
      b[0] = (char) (0xE0 | c >> 12);
      b[1] = (char) (0x80 | (c >> 6 & 0x3F));
      b[2] = (char) (0x80 | (c & 0x3F));
      return 3;
   }
   b[0] = (char) (0xF0 | c >> 18);
   b[1] = (char) (0x80 | (c >> 12 & 0x3F));
   b[2] = (char) (0x80 | (c >> 6 & 0x3F));
   b[3] = (char) (0x80 | (c & 0x3F));
   return 4;
}

/*
 *  The JSON string at jp, decoded into new memory (its length in *len),
 *  or NULL if there is none there.  \udc80..\udcff alone is that byte.
 */
static char *jstr(size_t *len)
{
   char *b;
   const char *e;
   size_t n = 0;
   unsigned c, d;

   jspace();
   if (*jp != '"')
      return NULL;
   jp++;
   /* (as long as the string as written, to its closing quote: decoding
      never grows it; not the whole rest of the reply) */
   for (e = jp; *e != '\0' && *e != '"'; e++)
      if (*e == '\\' && e[1] != '\0')
         e++;
   b = need(malloc((size_t) (e - jp) + 1));
   while (*jp != '"') {
      if (*jp == '\0') {
         free(b);
         return NULL;
      }
      if (*jp != '\\') {
         b[n++] = *jp++;
         continue;
      }
      jp++;
      switch (*jp++) {
      case 'n': b[n++] = '\n'; break;
      case 't': b[n++] = '\t'; break;
      case 'r': b[n++] = '\r'; break;
      case 'b': b[n++] = '\b'; break;
      case 'f': b[n++] = '\f'; break;
      case 'u':
         if (!hex4(jp, &c)) {
            free(b);
            return NULL;
         }
         jp += 4;
         if (c >= 0xD800 && c <= 0xDBFF && jp[0] == '\\' && jp[1] == 'u'
             && hex4(jp + 2, &d) && d >= 0xDC00 && d <= 0xDFFF) {
            c = 0x10000 + (c - 0xD800) * 1024 + (d - 0xDC00);
            jp += 6;
         }
         if (c >= 0xDC80 && c <= 0xDCFF)
            b[n++] = (char) (c - 0xDC00);
         else
            n += put_utf8(b + n, c >= 0xD800 && c <= 0xDFFF ? 0xFFFD : c);
         break;
      case '\0':
         free(b);
         return NULL;
      default:
         b[n++] = jp[-1];
      }
   }
   jp++;
   b[n] = '\0';
   *len = n;
   return b;
}

/*  Skip the JSON value at jp. */
static void jskip(void)
{
   size_t n;
   char *s;

   jspace();
   if (*jp == '"') {
      free(jstr(&n));
      return;
   }
   if (*jp == '{' || *jp == '[') {
      char close = *jp == '{' ? '}' : ']';

      jp++;
      for (;;) {
         jspace();
         if (*jp == close || *jp == '\0')
            break;
         if (close == '}') {
            s = jstr(&n);
            if (s == NULL)
               break;
            free(s);
            jspace();
            if (*jp == ':')
               jp++;
         }
         jskip();
         jspace();
         if (*jp == ',')
            jp++;
      }
      if (*jp != '\0')
         jp++;
      return;
   }
   while (*jp != '\0' && *jp != ',' && *jp != '}' && *jp != ']')
      jp++;
}

/*  Set REXX variable name (upper case, tail included) to value, n bytes. */
static void set_var(const char *name, const char *value, size_t n)
{
   SHVBLOCK b;

   memset(&b, 0, sizeof b);
   b.shvcode = RXSHV_SET;
   b.shvname.strptr = (void *) name;
   b.shvname.strlength = strlen(name);
   b.shvnamelen = b.shvname.strlength;
   b.shvvalue.strptr = (void *) value;
   b.shvvalue.strlength = n;
   b.shvvaluelen = b.shvvalue.strlength;
   RexxVariablePool(&b);
}

/*  Put s on the end of the REXX session queue. */
static void queue_line(const char *s, size_t n)
{
   RXSTRING r;

   r.strptr = (void *) s;
   r.strlength = n;
   RexxAddQueue("SESSION", (queue_rxstring) &r, RXQUEUE_FIFO);
}

/*  "vars": {"curline":["M","5",...],...} -> CURLINE.0, CURLINE.1 ... */
static void read_vars(void)
{
   char *item, *v, *name, num[24];
   size_t n, vn, i, k;

   jspace();
   if (*jp != '{') {
      jskip();
      return;
   }
   jp++;
   for (;;) {
      jspace();
      if (*jp == '}' || *jp == '\0')
         break;
      if ((item = jstr(&n)) == NULL)
         break;
      for (k = 0; k < n; k++)
         item[k] = (char) toupper((unsigned char) item[k]);
      jspace();
      if (*jp == ':')
         jp++;
      jspace();
      name = need(malloc(n + 24));
      i = 0;
      if (*jp == '[') {
         jp++;
         for (;;) {
            jspace();
            if (*jp == ']' || *jp == '\0')
               break;
            if ((v = jstr(&vn)) == NULL) {
               jskip();
            }
            else {
               i++;
               sprintf(name, "%s.%zu", item, i);
               set_var(name, v, vn);
               free(v);
            }
            jspace();
            if (*jp == ',')
               jp++;
         }
         if (*jp == ']')
            jp++;
      }
      else
         jskip();
      sprintf(name, "%s.0", item);
      snprintf(num, sizeof num, "%zu", i);
      set_var(name, num, strlen(num));
      free(name);
      free(item);
      jspace();
      if (*jp == ',')
         jp++;
   }
   if (*jp == '}')
      jp++;
}

/*  "queue": ["line",...] -> stacked for PULL. */
static void read_queue(void)
{
   char *v;
   size_t vn;

   jspace();
   if (*jp != '[') {
      jskip();
      return;
   }
   jp++;
   for (;;) {
      jspace();
      if (*jp == ']' || *jp == '\0')
         break;
      if ((v = jstr(&vn)) == NULL)
         jskip();
      else {
         queue_line(v, vn);
         free(v);
      }
      jspace();
      if (*jp == ',')
         jp++;
   }
   if (*jp == ']')
      jp++;
}

/*
 *  Read the editor's reply and act on it: its "vars" set REXX variables,
 *  its "queue" is stacked (when queue is set), its "line" goes to *line
 *  (new memory) when line is not NULL.  Return its "rc".
 */
static int reply(int queue, char **line)
{
   char *key;
   size_t n;
   int rc = -1;

   jp = reply_line();
   jspace();
   if (*jp != '{')
      return -1;
   jp++;
   for (;;) {
      jspace();
      if (*jp == '}' || *jp == '\0')
         break;
      if ((key = jstr(&n)) == NULL)
         break;
      jspace();
      if (*jp == ':')
         jp++;
      jspace();
      if (strcmp(key, "rc") == 0) {
         char *end;

         rc = (int) strtol(jp, &end, 10);
         if (end == jp)
            rc = -1;            /* (not a number: not success) */
         jp = end;
      }
      else if (strcmp(key, "vars") == 0)
         read_vars();
      else if (strcmp(key, "queue") == 0 && queue)
         read_queue();
      else if (strcmp(key, "line") == 0 && line != NULL) {
         free(*line);
         *line = jstr(&n);
         if (*line == NULL) {
            jskip();            /* (not a string: passed over) */
            *line = need(strdup(""));
         }
      }
      else
         jskip();
      free(key);
      jspace();
      if (*jp == ',')
         jp++;
   }
   return rc;
}

/*
 *  Copy n bytes of s into REXX string r, using the buffer the interpreter
 *  gave if it is big enough, else new memory from it.
 */
static void give_string(PRXSTRING r, const char *s, size_t n)
{
   if (r->strptr == NULL || r->strlength < n)
      r->strptr = need(RexxAllocateMemory(n + 1));
   memcpy(r->strptr, s, n);
   r->strlength = n;
}

/*
 *  Ask the editor to READ (show the screen and wait for a key); return
 *  the line typed, in memory the next call reuses.  If the editor stops
 *  the macro, the line is "" -- the editor kills the process anyway.
 */
static char *ed_read(void)
{
   static char *line = NULL;

   free(line);
   line = need(strdup(""));
   send("read", "", 0);
   reply(0, &line);
   return line;
}

#ifdef REXX_REGINA
/* does Regina keep a failed command's return code? (regina_probe) */
static int regina_keeps_rc = 1;
#endif

/*
 *  The XEDIT (and IEDIT) environment: a command for the editor, which
 *  does EXTRACT and READ in it too (the reply's variables and queue).
 */
static SUBCOM_HANDLER(xedit_env)
{
   int rc;
   char buf[24];

   send("cmd", cmd->strptr, cmd->strlength);
   rc = reply(1, NULL);
   snprintf(buf, sizeof buf, "%d", rc);
   give_string(ret, buf, strlen(buf));
   *flags = rc < 0 ? RXSUBCOM_FAILURE : rc > 0 ? RXSUBCOM_ERROR : RXSUBCOM_OK;
#ifdef REXX_REGINA
   if (!regina_keeps_rc)
      *flags = RXSUBCOM_OK;
#endif
   return 0;
}

#ifdef REXX_REGINA
/*
 *  Regina 3.9.6 sets RC to the flag of a command that fails (1 or 2),
 *  not to the return code the environment gives.  Under such a Regina
 *  a command always reports success, so that RC is the editor's return
 *  code -- but then it never raises ERROR or FAILURE.  The probe: a
 *  program whose command fails with return code 7.
 */
static SUBCOM_HANDLER(probe_env)
{
   (void) cmd;
   give_string(ret, "7", 1);
   *flags = RXSUBCOM_ERROR;
   return 0;
}

/* Does this Regina keep a failed command's return code as RC? */
static int regina_probe(void)
{
   static char prog[] = "'probe'; return rc";
   RXSTRING in[2], result;
   short mrc;
   char buf[16];
   int ok;

   if (RexxRegisterSubcomExe("IEDITPROBE", (SUBCOM_PFN) probe_env, NULL) != RXSUBCOM_OK)
      return 1;
   MAKERXSTRING(in[0], prog, strlen(prog));
   MAKERXSTRING(in[1], NULL, 0);
   MAKERXSTRING(result, buf, sizeof buf);
   ok = RexxStart(0, NULL, "probe", in, "IEDITPROBE", RXCOMMAND, NULL,
                  &mrc, &result) == 0
        && result.strptr != NULL && result.strlength == 1
        && result.strptr[0] == '7';
   if (result.strptr != NULL && result.strptr != buf)
      RexxFreeMemory(result.strptr);
   if (in[1].strptr != NULL)
      RexxFreeMemory(in[1].strptr);
   RexxDeregisterSubcom("IEDITPROBE", NULL);
   return ok;
}
#endif

/*
 *  Session I/O: SAY and trace output become messages, and reading the
 *  terminal (PULL with the queue empty, or interactive trace) is a READ.
 *  Nothing goes to standard output, which is the editor's.
 */
static EXIT_HANDLER(sio_exit)
{
   const char *line;

   if (fn != RXSIO)
      return RXEXIT_NOT_HANDLED;
   switch (sub) {
   case RXSIOSAY: {
      RXSIOSAY_PARM *p = (RXSIOSAY_PARM *) parm;

      send("msg", p->rxsio_string.strptr, p->rxsio_string.strlength);
      reply(0, NULL);
      return RXEXIT_HANDLED;
      }
   case RXSIOTRC: {
      RXSIOTRC_PARM *p = (RXSIOTRC_PARM *) parm;

      send("msg", p->rxsio_string.strptr, p->rxsio_string.strlength);
      reply(0, NULL);
      return RXEXIT_HANDLED;
      }
   case RXSIOTRD: {
      RXSIOTRD_PARM *p = (RXSIOTRD_PARM *) parm;

      line = ed_read();
      give_string(&p->rxsiotrd_retc, line, strlen(line));
      return RXEXIT_HANDLED;
      }
   case RXSIODTR: {
      RXSIODTR_PARM *p = (RXSIODTR_PARM *) parm;

      line = ed_read();
      give_string(&p->rxsiodtr_retc, line, strlen(line));
      return RXEXIT_HANDLED;
      }
   }
   return RXEXIT_NOT_HANDLED;
}

/*
 *  The macro's argument string: $IEDIT_ARGS, else the arguments after
 *  the macro's name, joined with blanks.
 */
static char *arg_string(int argc, char **argv)
{
   char *s = getenv("IEDIT_ARGS");
   size_t len = 1;
   int i;

   if (s != NULL)
      return need(strdup(s));
   for (i = 2; i < argc; i++)
      len += strlen(argv[i]) + 1;
   s = need(calloc(len, 1));
   for (i = 2; i < argc; i++) {
      if (i > 2)
         strcat(s, " ");
      strcat(s, argv[i]);
   }
   return s;
}

int main(int argc, char **argv)
{
   RXSYSEXIT exits[2];
   arg_rxstring arg;
   RXSTRING result;
   short mrc = 0;
   char *args;
   int r, rc, nul;

   if (argc < 2) {
      fprintf(stderr, "usage: %s macrofile [args ...]\n", argv[0]);
      return 2;
   }
   macro_name = argv[1];

   /*
    *  The editor's pipes move out of the way: the macro (and what it
    *  runs) reads /dev/null and writes standard output to standard
    *  error, so nothing it does can get in the way of the requests.
    */
   /* (closed in what the macro runs: it must not hold the editor's pipes) */
   to_ed = fdopen(fcntl(1, F_DUPFD_CLOEXEC, 3), "w");
   from_ed = fdopen(fcntl(0, F_DUPFD_CLOEXEC, 3), "r");
   if (to_ed == NULL || from_ed == NULL) {
      fprintf(stderr, "%s: cannot reach the editor\n", argv[0]);
      return 3;
   }
   nul = open("/dev/null", O_RDONLY);
   if (nul >= 0) {
      dup2(nul, 0);
      close(nul);
   } else
      close(0);   /* (never the editor's replies: no input at all) */
   dup2(2, 1);

   /* (the protocol's JSON form, from here on) */
   fputs("PROTOCOL JSON\n", to_ed);
   fflush(to_ed);
   jp = reply_line();
   if (jp == NULL || strncmp(jp, "{\"rc\":0}", 8) != 0) {
      fprintf(stderr, "%s: the editor did not take the JSON protocol\n", argv[0]);
      return 3;
   }

#ifdef REXX_REGINA
   regina_keeps_rc = regina_probe();
#endif
   r = RexxRegisterSubcomExe("XEDIT", (SUBCOM_PFN) xedit_env, NULL);
   if (r != RXSUBCOM_OK && r != RXSUBCOM_DUP)
      r = -1;
   else {
      r = RexxRegisterSubcomExe("IEDIT", (SUBCOM_PFN) xedit_env, NULL);
      if (r != RXSUBCOM_OK && r != RXSUBCOM_DUP)
         r = -1;
   }
   if (r == -1 || ((r = RexxRegisterExitExe(EXIT_NAME, (EXIT_PFN) sio_exit, NULL)) != RXEXIT_OK
                   && r != RXEXIT_DUP)) {
      fprintf(stderr, "%s: the REXX interpreter would not take the XEDIT environment\n", argv[0]);
      return 3;
   }
   exits[0].sysexit_name = EXIT_NAME;
   exits[0].sysexit_code = RXSIO;
   exits[1].sysexit_name = NULL;
   exits[1].sysexit_code = RXENDLST;

   args = arg_string(argc, argv);
   arg.strptr = args;
   arg.strlength = strlen(args);
   result.strptr = NULL;
   result.strlength = 0;
   r = RexxStart(1, &arg, argv[1], NULL, "XEDIT", RXCOMMAND, exits, &mrc,
                 &result);
   /* a negative r is a REXX error (its message was trace output); the
      return code in full from the result string, which a short may not
      hold */
   rc = r < 0 ? r : mrc;
   if (r >= 0 && result.strptr != NULL && result.strlength > 0
       && result.strlength < 32) {
      char buf[32], *end;
      long n;

      memcpy(buf, result.strptr, result.strlength);
      buf[result.strlength] = '\0';
      n = strtol(buf, &end, 10);
      if (end != buf && *end == '\0')
         rc = (int) n;
   }
   if (result.strptr != NULL)
      RexxFreeMemory(result.strptr);

   RexxDeregisterExit(EXIT_NAME, NULL);
   RexxDeregisterSubcom("XEDIT", NULL);
   RexxDeregisterSubcom("IEDIT", NULL);
   fprintf(to_ed, "{\"exit\":%d}\n", rc);
   fflush(to_ed);
   return 0;
}
