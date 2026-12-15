---
applyTo: "**/*.md"
---

# Documentation Style Guide

Write clear, direct technical documentation for public repository readers.
Automated checks in `go run -C tools ./cmd/providertool check` enforce
punctuation and phrasing rules across custom Markdown files, and enforce ASCII
punctuation rules across generated `docs/` files.

## Writing Rules

- **Plain English and active voice:** Name the actor and state the behavior
  directly. Keep sentences clear and concise.
- **ASCII punctuation only:** Use standard ASCII quotes, apostrophes, hyphens,
  commas, periods, and parentheses. Avoid em dashes, en dashes, curly quotes,
  ellipsis characters, and non-breaking spaces outside fenced code blocks.
- **No promotional filler:** Describe concrete behavior, defaults, and limits
  instead of marketing claims or filler phrases.
- **ASD-STE100 clarity for reference docs:** In specs, checklists, and schema
  descriptions, state one idea per sentence and place conditions before
  actions.

## Generated Documentation

- Never hand-edit files under `docs/`.
- Edit schema `MarkdownDescription` fields, `templates/`, or `examples/`
  instead.
- Regenerate and validate `docs/` with
  `go run -C tools ./cmd/providertool check -fix`.
