package targets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/grimdork/creo/internal/fiat"
)

// NodeProjectName reads the project name from package.json.
func NodeProjectName(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return filepath.Base(dir)
	}
	var pkg struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &pkg); err == nil && pkg.Name != "" {
		name := pkg.Name
		if strings.HasPrefix(name, "@") {
			if parts := strings.SplitN(name, "/", 2); len(parts) == 2 && parts[1] != "" {
				return parts[1]
			}
		}
		return name
	}
	return filepath.Base(dir)
}

func detectPackageManager(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, "pnpm-lock.yaml")); err == nil {
		return "pnpm"
	}
	if _, err := os.Stat(filepath.Join(dir, "yarn.lock")); err == nil {
		return "yarn"
	}
	return "npm"
}

func applyNode(f *fiat.File, t *fiat.Target) {
	absDir := absDir(f)

	proj := NodeProjectName(absDir)
	setDefaultVar(f.Vars, "PROJECT", proj)

	pm := detectPackageManager(absDir)
	pmVar := strings.ToUpper(pm)
	setDefaultVar(f.Vars, pmVar, pm)

	if t.Sources == "" {
		t.Sources = "*.js *.jsx *.ts *.tsx src/**/*.js src/**/*.jsx src/**/*.ts src/**/*.tsx package.json tsconfig.json"
	}

	t.Bin = expandBin(f, t, "dist")

	if len(t.Cmds) == 0 {
		t.Cmds = append(t.Cmds, "$"+pmVar+" run build")
	}
}
