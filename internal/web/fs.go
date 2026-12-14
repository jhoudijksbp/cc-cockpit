package web

import (
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"cc-cockpit/internal/presets"
)

// fsLimit caps the subfolders GET /fs lists.
const fsLimit = 500

// FsDir is one subfolder in the answer of GET /fs.
type FsDir struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Tilde string `json:"tilde"`
	Git   bool   `json:"git"`
}

// fsList answers GET /fs?path=: the subfolders of a folder inside the roots,
// for the folder field of the New session form. The folder is checked like a
// launch folder (symlinks resolved, inside the roots); hidden names and
// symlinks that lead out of the roots are left out. Same Origin rules as the
// other routes (s.api), so no other site can read the folder names.
func (s *Server) fsList(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("path")
	if raw == "" {
		raw = "~"
	}
	dir, code, err := s.checkFolder(raw)
	if err != nil {
		reason := err.Error()
		switch code {
		case folderOutside:
			reason = "outside your home folder"
			if len(s.cfg.ExtraRoots) > 0 {
				reason = "outside your home folder and " + strings.Join(s.cfg.ExtraRoots, ", ")
			}
		case folderMissing:
			reason = "no such folder"
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "code": code, "reason": reason})
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "code": "unreadable", "reason": "cannot read that folder"})
		return
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := strings.ToLower(names[i]), strings.ToLower(names[j])
		if a != b {
			return a < b
		}
		return names[i] < names[j]
	})
	roots := s.roots()
	// The roots are symlink-resolved, so the ~ form is taken against them.
	tilde := func(p string) string {
		if len(roots) > 0 {
			return presets.Tilde(p, roots[0])
		}
		return s.tilde(p)
	}
	dirTilde := tilde(dir)
	dirs, truncated := []FsDir{}, false
	for _, n := range names {
		real, err := filepath.EvalSymlinks(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
			continue
		}
		inside := false
		for _, rt := range roots {
			inside = inside || real == rt || strings.HasPrefix(real, rt+string(filepath.Separator))
		}
		if !inside {
			continue
		}
		if len(dirs) >= fsLimit {
			truncated = true
			break
		}
		_, gerr := os.Stat(filepath.Join(real, ".git"))
		dirs = append(dirs, FsDir{Name: n, Path: real, Tilde: strings.TrimSuffix(dirTilde, "/") + "/" + n, Git: gerr == nil})
	}
	var parent any
	var parentTilde any
	atRoot := false
	for _, rt := range roots {
		atRoot = atRoot || dir == rt
	}
	if !atRoot {
		p := filepath.Dir(dir)
		parent, parentTilde = p, tilde(p)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": dir, "tilde": dirTilde, "parent": parent,
		"parentTilde": parentTilde, "dirs": dirs, "truncated": truncated})
}
