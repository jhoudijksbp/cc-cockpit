# Design

- One discovery step (`discover`) lists the pages: folders with `index.md` first, then legacy files
  whose slug has no folder page. Reserved names (`index`, `ambiguous`) and names that are not slugs
  are skipped in both forms, so a top-level `index.md` or `.pages` is never a unit. Load and the
  edit engine both use it.
- `pageFile(dir, slug)` finds a unit's page: folder page, else legacy file, else the place a new
  unit goes (`<slug>/index.md`). Writes use it, so they land where the page is. New folders are
  created 0755; files are written atomically (temp file in the same folder, then rename).
- Create checks both `<slug>.md` and `<slug>` (any entry) before taking a slug.
- Delete removes the folder with everything in it, and a stray legacy file of the same slug (it would
  be read as the unit again). A symlinked folder is unlinked, never followed. The running-sessions
  refusal is unchanged.
- Migration is a separate step after the runtime-key migration. Per file: create the folder, write
  `index.md` atomically, then remove the old file. Any failure leaves the old file and is logged;
  the others go on. It is idempotent.
- Link rewriting (body only, frontmatter untouched): `](target)` and `[x]: target` with a relative
  target (not empty, not `#...`, not `/...`, not `scheme:`) get `../`; `<target>` forms too. Fenced
  code blocks and inline code spans are skipped; other bytes stay identical. Raw HTML `href`/`src`
  are not rewritten.
