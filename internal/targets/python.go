package targets

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/grimdork/creo/internal/fiat"
)

// ProjectName reads the project name from pyproject.toml.
func ProjectName(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "pyproject.toml"))
	if err != nil {
		return filepath.Base(dir)
	}
	inProject := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "[project]" {
			inProject = true
			continue
		}
		if inProject {
			if strings.HasPrefix(line, "[") {
				break
			}
			if strings.HasPrefix(line, "name") {
				parts := strings.SplitN(line, "=", 2)
				if len(parts) == 2 && strings.TrimSpace(parts[0]) == "name" {
					if name := stripTOMLValue(parts[1]); name != "" {
						return name
					}
				}
			}
		}
	}
	return filepath.Base(dir)
}

func applyPython(f *fiat.File, t *fiat.Target) {
	absDir := absDir(f)

	proj := ProjectName(absDir)
	setDefaultVar(f.Vars, "PROJECT", proj)
	setDefaultVar(f.Vars, "PYTHON", "python3")
	setDefaultVar(f.Vars, "UV", "uv")

	if t.Sources == "" {
		t.Sources = "*.py src/**/*.py pyproject.toml setup.py setup.cfg"
	}

	t.Bin = expandBin(f, t, "src")

	if len(t.Cmds) == 0 {
		if _, err := os.Stat(filepath.Join(absDir, "uv.lock")); err == nil {
			t.Cmds = append(t.Cmds, "$UV sync --frozen")
		} else {
			t.Cmds = append(t.Cmds, "$UV sync")
		}
	}
}
