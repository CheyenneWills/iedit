# IEDIT -- Claude Code

@AGENTS.md

## Claude Code specifics

- Skills for repeated tasks are in `.claude/skills/`:
  `iedit-screen-test` (writing and re-recording screen tests),
  `iedit-docs` (editing the help and guide safely), and
  `iedit-release` (tag a release and build the tarballs -- only when
  the maintainer asks).
- When the maintainer asks a question about XEDIT's behavior that the
  code and docs don't settle, say so and offer a short experiment they
  can run on z/VM rather than guessing.
