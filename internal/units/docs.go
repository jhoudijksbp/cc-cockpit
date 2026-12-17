package units

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// MaxDocName is the longest name a task document gets from its task's text.
const MaxDocName = 60

// docName is the file name (without .md) for a task's document: its text as
// a slug, like a unit's name, at most MaxDocName characters.
func docName(text string) string {
	n := kebab(text)
	if n == "unit" && !strings.Contains(strings.ToLower(text), "unit") { // nothing to make a name of
		n = "task"
	}
	if len(n) > MaxDocName {
		n = strings.TrimRight(n[:MaxDocName], "-")
	}
	return n
}

// newDocBody is a new task document from the template text ("" or a
// template without a body: the built-in one). {{ task }} is the task's text,
// {{ name }} the unit's name.
func newDocBody(templateText, task, unit string) string {
	body := templateText
	if m := frontRe.FindStringSubmatch(normalizeNewlines(templateText)); m != nil {
		body = m[2]
	}
	if strings.TrimSpace(body) == "" {
		return "# " + task + "\n\nContext unit: " + unit + "\n\n## Notes\n"
	}
	return strings.NewReplacer("{{ task }}", task, "{{ name }}", unit).Replace(body)
}

// opTaskDoc is {key, line, raw}: create the document of an open task and link
// it from the task line. A task that has a document keeps it.
func opTaskDoc(e *Edit, c *opCtx, body map[string]any) error {
	slug, err := taskUnit(e, c, body)
	if err != nil {
		return err
	}
	lines := strings.Split(e.docs[slug].Body, "\n")
	m, ok := openLine(lines, body["line"], body["raw"])
	if !ok {
		return reject("this task changed in the file; the page now shows the current list")
	}
	t := ParseTask(m[2], 0)
	if t.Doc != "" {
		return reject("this task already has a document")
	}
	rel := e.freeDoc(slug, docName(t.Text))
	n, _ := asInt(body["line"])
	lines[n] = m[1] + "- [ ] " + withDoc(m[2], rel)
	e.setBody(slug, strings.Join(lines, "\n"))
	name, _ := e.docs[slug].Meta.Val("name").(string)
	e.addDoc(rel, newDocBody(e.docTemplate, t.Text, name))
	return nil
}

// freeDoc is "<slug>/<name>.md" for a new document: name, else name-2, -3…,
// whichever no file and no other new document has.
func (e *Edit) freeDoc(slug, name string) string {
	for i := 1; ; i++ {
		n := name
		if i > 1 {
			n = name + "-" + itoa(i)
		}
		rel := slug + "/" + n + ".md"
		if _, taken := e.newDocs[rel]; taken {
			continue
		}
		if _, err := os.Lstat(filepath.Join(e.dir, slug, n+".md")); errors.Is(err, os.ErrNotExist) {
			return rel
		}
	}
}

func (e *Edit) addDoc(rel, text string) {
	if e.newDocs == nil {
		e.newDocs = map[string]string{}
	}
	e.newDocs[rel] = text
}

// writeDocs creates the new task documents under root (the units folder, with
// symlinks resolved). A document is never overwritten, and never written
// outside its unit's folder.
func (e *Edit) writeDocs(root string) error {
	for _, rel := range sortedKeys(boolKeys(e.newDocs)) {
		slug, file, _ := strings.Cut(rel, "/")
		if !writeSlugRe.MatchString(slug) || reservedSlug(slug) {
			return reject("invalid unit name")
		}
		dir := filepath.Join(root, slug)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if r, err := filepath.EvalSymlinks(dir); err != nil || filepath.Dir(r) != root {
			return reject("the unit's document folder is not inside the units folder")
		}
		f, err := os.OpenFile(filepath.Join(dir, file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		_, err = f.WriteString(e.newDocs[rel])
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func boolKeys(m map[string]string) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}

func itoa(i int) string {
	const digits = "0123456789"
	if i < 10 {
		return digits[i : i+1]
	}
	return itoa(i/10) + digits[i%10:i%10+1]
}
