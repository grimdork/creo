package targets

import (
	"fmt"
	"path/filepath"

	"github.com/grimdork/creo/internal/fiat"
)

func applyArchive(f *fiat.File, t *fiat.Target) {
	m := lookupManifest(f, t)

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
		"mkdir -p " + staging,
		"cp $OUTPUT_" + dep + " " + staging + "/$PROJECT",
		"chmod +x " + staging + "/$PROJECT",
	}

	for _, ef := range m.Files {
		dstName := filepath.Base(ef.Dst)
		cmds = append(cmds, "cp "+ef.Src+" "+staging+"/"+dstName)
	}

	cmds = append(cmds,
		"test -f README.md && cp README.md "+staging+"/ || true",
		"test -f LICENSE && cp LICENSE "+staging+"/ || true",
	)

	if format == "zip" {
		cmds = append(cmds, `out="$bin"; case "$out" in /*) ;; *) out="$PWD/$out" ;; esac; (cd `+staging+` && zip -r "$out" .)`)
	} else {
		cmds = append(cmds, "tar -czf $bin -C "+staging+" .")
	}
	cmds = append(cmds, "rm -rf "+staging)

	t.Cmds = cmds
	if len(t.Tmp) == 0 {
		t.Tmp = []string{".creo/$THIS-*-staging"}
	}
}
