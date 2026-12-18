## 1. Code

- [x] 1.1 Template keys the cockpit does not own are copied into a new unit; no built-in `kind`/`tags`
- [x] 1.2 Remove the template fallback in `config.UnitTemplate`; flag help
- [x] 1.3 New header comment; page texts say "the cockpit"

## 2. Docs and tests

- [x] 2.1 `examples/unit.md`, README
- [x] 2.2 Tests: template keys, owned keys ignored, no template, old and new comment, no config default
- [x] 2.3 `openspec validate frontmatter-ownership`
