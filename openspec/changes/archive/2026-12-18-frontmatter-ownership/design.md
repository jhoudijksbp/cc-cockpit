# Design

- Owned keys (the template cannot set them): `name`, `parents`, `priority`, `status`, `repos`,
  `ongoing`, `links`, `presets`. They are written first, in that fixed order; the template's other
  keys follow in the template's order.
- The template frontmatter is read with the existing parser (`ParseFront`), so comments after
  values are dropped. Keys with an empty value are skipped. If the frontmatter cannot be parsed,
  no template key is copied and the unit is still created.
- The header comment is a YAML comment, so the reader ignores its text; old, new and no comment
  all parse. The writer always writes the new one, so an existing file changes its first
  frontmatter line once, on its next write.
- `config.UnitTemplate` no longer takes the units folder.
