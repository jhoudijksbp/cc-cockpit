# Spec Delta

## ADDED Requirements

### Requirement: Migration into folders
At start and after a successful Sync, the server SHALL move each legacy `<slug>.md` whose
`<slug>/index.md` does not exist to `<slug>/index.md`: create the folder, write the new file
atomically, then remove the old file. The relative targets of Markdown links, images and reference
definitions in the body (not starting with a scheme, `/` or `#`; `<target>` too) SHALL get `../`
in front; the frontmatter, fenced code blocks, inline code spans and all other bytes SHALL stay as
they are. When a step fails the old file SHALL stay and the failure SHALL be logged. It SHALL log
"moved N unit files into folders (<slug>/index.md)" and SHALL do nothing on a second run.

#### Scenario: Relative link
- **GIVEN** `shop.md` with `[doc](docs/a.md)` and `[web](https://x.y)`
- **WHEN** the migration runs
- **THEN** `shop/index.md` has `[doc](../docs/a.md)` and `[web](https://x.y)`, and `shop.md` is gone
