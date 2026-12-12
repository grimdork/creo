package templates

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/grimdork/climate/fx"
	"github.com/grimdork/climate/paths"
	"github.com/grimdork/creo/internal/fiat"
	"github.com/grimdork/creo/internal/util"
)

type Template struct {
	Name        string
	Description string
	Language    string
	Files       []string
	Vars        map[string]string
	Dir         string
}

var userTemplateDir = defaultUserTemplateDir

func defaultUserTemplateDir() (string, error) {
	p, err := paths.New("creo")
	if err != nil {
		return "", err
	}
	return filepath.Join(p.UserBase, "templates"), nil
}

func validTemplateSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	return !strings.ContainsAny(s, `/\`)
}

func safeRelPath(rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("empty template file path")
	}
	if strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("absolute path not allowed in template: %q", rel)
	}
	cleaned := path.Clean(strings.ReplaceAll(rel, `\`, "/"))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("path traversal not allowed in template: %q", rel)
	}
	return cleaned, nil
}

func containedPath(base, rel string) (string, error) {
	cleaned, err := safeRelPath(rel)
	if err != nil {
		return "", err
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	full := filepath.Join(absBase, filepath.FromSlash(cleaned))
	if !strings.HasPrefix(full, absBase+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes base directory: %q", rel)
	}
	return full, nil
}

func isEmbedded(dir string) bool {
	return dir == "embedded" || strings.HasPrefix(dir, "embedded/")
}

func ResolveTemplate(lang, name string) (*Template, error) {
	if !validTemplateSegment(lang) || !validTemplateSegment(name) {
		return nil, fmt.Errorf("invalid template language or name")
	}

	ud, err := userTemplateDir()
	if err != nil {
		return nil, err
	}

	userPath := filepath.Join(ud, lang, name)
	if !strings.HasPrefix(userPath, ud+string(filepath.Separator)) {
		return nil, fmt.Errorf("invalid template path")
	}
	if fi, err := os.Stat(userPath); err == nil && fi.IsDir() {
		return loadTemplate(userPath)
	}

	embedPath := path.Join("embedded", lang, name)
	if _, err := fs.Stat(embeddedTemplates, embedPath); err == nil {
		return loadEmbeddedTemplate(embedPath)
	}

	return nil, fmt.Errorf("template %q not found for language %q", name, lang)
}

func ListTemplates(lang string) ([]Template, error) {
	var list []Template
	seen := util.NewSet[string]()

	seenKey := func(t *Template) string {
		return t.Language + "/" + t.Name
	}

	addFromDir := func(root string) error {
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			t, err := loadTemplate(filepath.Join(root, e.Name()))
			if err != nil {
				continue
			}
			if seen.Has(seenKey(t)) {
				continue
			}
			seen.Add(seenKey(t))
			list = append(list, *t)
		}
		return nil
	}

	addFromEmbed := func(prefix string) {
		entries, err := fs.ReadDir(embeddedTemplates, prefix)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			t, err := loadEmbeddedTemplate(path.Join(prefix, e.Name()))
			if err != nil {
				continue
			}
			if seen.Has(seenKey(t)) {
				continue
			}
			seen.Add(seenKey(t))
			list = append(list, *t)
		}
	}

	if lang != "" && !validTemplateSegment(lang) {
		return nil, fmt.Errorf("invalid template language %q", lang)
	}

	ud, err := userTemplateDir()
	if err == nil {
		if lang == "" {
			langs, rerr := os.ReadDir(ud)
			if rerr == nil {
				for _, l := range langs {
					if l.IsDir() {
						addFromDir(filepath.Join(ud, l.Name()))
					}
				}
			}
		} else {
			addFromDir(filepath.Join(ud, lang))
		}
	}

	if lang == "" {
		langs, rerr := fs.ReadDir(embeddedTemplates, "embedded")
		if rerr == nil {
			for _, l := range langs {
				if l.IsDir() {
					addFromEmbed(path.Join("embedded", l.Name()))
				}
			}
		}
	} else {
		addFromEmbed(path.Join("embedded", lang))
	}

	return list, nil
}

func SaveTemplate(spec string, force, verbose bool) error {
	idx := strings.IndexByte(spec, '/')
	if idx < 0 {
		return fmt.Errorf("expected lang/name format, got %q", spec)
	}
	lang, name := spec[:idx], spec[idx+1:]
	if !validTemplateSegment(lang) || !validTemplateSegment(name) {
		return fmt.Errorf("invalid template spec: %q", spec)
	}

	embedPrefix := path.Join("embedded", lang, name)
	if _, err := fs.Stat(embeddedTemplates, embedPrefix); err != nil {
		return fmt.Errorf("template %q not found", spec)
	}

	ud, err := userTemplateDir()
	if err != nil {
		return err
	}
	destDir := filepath.Join(ud, lang, name)

	if err := os.MkdirAll(destDir, 0755); err != nil {
		return fmt.Errorf("creating %s: %w", destDir, err)
	}

	t, err := loadEmbeddedTemplate(embedPrefix)
	if err != nil {
		return fmt.Errorf("loading template %q: %w", spec, err)
	}

	toCopy := []string{"template.ini"}
	toCopy = append(toCopy, t.Files...)

	_ = fs.WalkDir(embeddedTemplates, embedPrefix, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return nil
		}
		rel := strings.TrimPrefix(p, embedPrefix+"/")
		if rel == "template.ini" || !strings.HasSuffix(rel, ".tmpl") {
			return nil
		}
		for _, f := range t.Files {
			if !strings.HasSuffix(f, ".tmpl") {
				continue
			}
			base := f[:len(f)-5]
			if strings.HasPrefix(rel, base+".") {
				toCopy = append(toCopy, rel)
				break
			}
		}
		return nil
	})

	seen := util.NewSet[string]()
	for _, file := range toCopy {
		if seen.Has(file) {
			continue
		}
		seen.Add(file)
		cleanRel, err := safeRelPath(file)
		if err != nil {
			return err
		}
		srcPath := path.Join(embedPrefix, cleanRel)
		dstPath, err := containedPath(destDir, cleanRel)
		if err != nil {
			return err
		}

		if _, err := os.Stat(dstPath); err == nil {
			if !force {
				if verbose {
					fx.Println("  {warning}Skipped {} (already exists){@}", dstPath)
				}
				continue
			}
		}

		data, err := fs.ReadFile(embeddedTemplates, srcPath)
		if err != nil {
			return fmt.Errorf("reading %s: %w", srcPath, err)
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
			return fmt.Errorf("creating directory for %s: %w", dstPath, err)
		}
		if err := os.WriteFile(dstPath, data, 0644); err != nil {
			return fmt.Errorf("writing %s: %w", dstPath, err)
		}
		if verbose {
			fx.Println("  {success}Created {}{@}", dstPath)
		}
	}
	return nil
}

func ApplyTemplate(t *Template, destDir string, extraVars map[string]string, force, verbose bool) error {
	vars := make(map[string]string)
	for k, v := range t.Vars {
		vars[k] = v
	}
	for k, v := range extraVars {
		vars[k] = v
	}

	fiatVars := make(map[string]*fiat.Var)
	for k, v := range vars {
		fiatVars[k] = &fiat.Var{Name: k, Value: v}
	}

	for _, file := range t.Files {
		cleanFile, err := safeRelPath(file)
		if err != nil {
			return err
		}
		srcName := cleanFile
		dstName := cleanFile
		shouldExpand := false
		if strings.HasSuffix(cleanFile, ".tmpl") {
			dstName = strings.TrimSuffix(cleanFile, ".tmpl")
			shouldExpand = true
			// Check for platform variant: file.darwin.tmpl, file.linux.tmpl
			platformFile := dstName + "." + runtime.GOOS + ".tmpl"
			var pErr error
			if isEmbedded(t.Dir) {
				_, pErr = fs.Stat(embeddedTemplates, path.Join(t.Dir, platformFile))
			} else {
				var platformPath string
				platformPath, pErr = containedPath(t.Dir, platformFile)
				if pErr == nil {
					_, pErr = os.Stat(platformPath)
				}
			}
			if pErr == nil {
				srcName = platformFile
			}
		}

		dstPath, err := containedPath(destDir, dstName)
		if err != nil {
			return err
		}

		if _, err := os.Stat(dstPath); err == nil && !force {
			if verbose {
				fx.Println("  {warning}Skipped {} (already exists){@}", dstName)
			}
			continue
		}

		var data []byte
		var rErr error
		if isEmbedded(t.Dir) {
			data, rErr = fs.ReadFile(embeddedTemplates, path.Join(t.Dir, srcName))
		} else {
			var srcPath string
			srcPath, rErr = containedPath(t.Dir, srcName)
			if rErr == nil {
				data, rErr = os.ReadFile(srcPath)
			}
		}
		if rErr != nil {
			return fmt.Errorf("reading template file %s: %w", srcName, rErr)
		}

		if shouldExpand {
			expanded := fiat.Expand(string(data), fiatVars, 0)
			data = []byte(expanded)
		}

		if err := os.MkdirAll(filepath.Dir(dstPath), 0755); err != nil {
			return fmt.Errorf("creating directory for %s: %w", dstName, err)
		}
		if err := os.WriteFile(dstPath, data, 0644); err != nil {
			return fmt.Errorf("writing %s: %w", dstName, err)
		}
		if verbose {
			fx.Println("  {success}Created {}{@}", dstName)
		}
	}
	return nil
}

func loadTemplate(dir string) (*Template, error) {
	iniPath := filepath.Join(dir, "template.ini")
	data, err := os.ReadFile(iniPath)
	if err != nil {
		return nil, fmt.Errorf("reading template.ini: %w", err)
	}
	t, err := parseTemplateINI(string(data), dir)
	if err != nil {
		return nil, err
	}
	for _, f := range t.Files {
		fp, err := containedPath(dir, f)
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(fp); err != nil {
			return nil, fmt.Errorf("template file %q listed in template.ini not found", f)
		}
	}
	return t, nil
}

func loadEmbeddedTemplate(prefix string) (*Template, error) {
	iniPath := path.Join(prefix, "template.ini")
	data, err := fs.ReadFile(embeddedTemplates, iniPath)
	if err != nil {
		return nil, fmt.Errorf("reading embedded template.ini: %w", err)
	}
	t, err := parseTemplateINI(string(data), prefix)
	if err != nil {
		return nil, err
	}
	for _, f := range t.Files {
		cleanRel, err := safeRelPath(f)
		if err != nil {
			return nil, err
		}
		if _, err := fs.Stat(embeddedTemplates, path.Join(prefix, cleanRel)); err != nil {
			return nil, fmt.Errorf("template file %q listed in template.ini not found", f)
		}
	}
	return t, nil
}

func parseTemplateINI(data, dir string) (*Template, error) {
	t := &Template{
		Vars: make(map[string]string),
		Dir:  dir,
	}

	var section string
	for _, raw := range strings.Split(data, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(line[1 : len(line)-1])
			continue
		}
		idx := strings.IndexByte(line, '=')
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		if key == "" {
			continue
		}
		value := strings.TrimSpace(line[idx+1:])
		switch section {
		case "template":
			switch strings.ToLower(key) {
			case "name":
				t.Name = value
			case "description":
				t.Description = value
			case "language":
				t.Language = value
			case "files":
				for _, f := range strings.Split(value, ",") {
					f = strings.TrimSpace(f)
					if f != "" {
						t.Files = append(t.Files, f)
					}
				}
			}
		case "vars":
			t.Vars[key] = value
		}
	}

	if t.Name == "" {
		return nil, fmt.Errorf("template.ini missing 'name' in [template]")
	}
	if t.Language == "" {
		return nil, fmt.Errorf("template.ini missing 'language' in [template]")
	}
	return t, nil
}
