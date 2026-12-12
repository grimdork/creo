package targets

import (
	"fmt"
	"path"
	"strings"

	"github.com/grimdork/creo/internal/fiat"
)

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func cleanArchiveDst(dst string) (string, error) {
	p := strings.TrimPrefix(strings.ReplaceAll(dst, "\\", "/"), "/")
	p = path.Clean(p)
	if p == "." || p == "" || p == ".." || strings.HasPrefix(p, "../") {
		return "", fmt.Errorf("invalid archive destination %q", dst)
	}
	return p, nil
}

func applyArchive(f *fiat.File, t *fiat.Target) error {
	m, err := lookupManifest(f, t)
	if err != nil {
		return err
	}

	format := "tar.gz"
	for _, v := range t.Vars {
		if v.Name == "format" && v.Value != "" {
			format = fiat.Expand(v.Value, f.Vars, 0)
		}
	}

	proj := projectName(f)
	ver := versionClean(f)
	bd := BuildDir(f)
	defBin := fmt.Sprintf("%s/%s_%s_$os_$arch.tar.gz", bd, proj, ver)
	if format == "zip" {
		defBin = fmt.Sprintf("%s/%s_%s_$os_$arch.zip", bd, proj, ver)
	}
	t.Bin = expandBin(f, t, defBin)

	dep := firstDep(t)
	staging := ".creo/$THIS-$os-$arch-staging"
	cmds := []string{
		`mkdir -p "` + staging + `"`,
		`cp "$OUTPUT_` + dep + `" "` + staging + `/$PROJECT"`,
		`chmod +x "` + staging + `/$PROJECT"`,
	}

	hasReadme := false
	hasLicense := false
	for _, ef := range m.Files {
		dstRel, err := cleanArchiveDst(ef.Dst)
		if err != nil {
			return err
		}
		lower := strings.ToLower(dstRel)
		if lower == "readme.md" || lower == "readme" {
			hasReadme = true
		}
		if lower == "license" || lower == "license.md" {
			hasLicense = true
		}
		dstDir := path.Dir(dstRel)
		if dstDir != "." {
			cmds = append(cmds, `mkdir -p "`+staging+`/"`+shellQuote(dstDir))
		}
		cmds = append(cmds, `cp `+shellQuote(ef.Src)+` "`+staging+`/"`+shellQuote(dstRel))
	}

	if !hasReadme {
		cmds = append(cmds, `test -f README.md && cp README.md "`+staging+`/" || true`)
	}
	if !hasLicense {
		cmds = append(cmds, `test -f LICENSE && cp LICENSE "`+staging+`/" || true`)
	}

	if format == "zip" {
		cmds = append(cmds, `out="$bin"; case "$out" in /*) ;; *) out="$PWD/$out" ;; esac; (cd "`+staging+`" && zip -r "$out" .)`)
	} else {
		cmds = append(cmds, `tar -czf "$bin" -C "`+staging+`" .`)
	}
	cmds = append(cmds, `rm -rf "`+staging+`"`)

	t.Cmds = cmds
	if len(t.Tmp) == 0 {
		t.Tmp = []string{".creo/$THIS-*-staging"}
	}
	return nil
}
