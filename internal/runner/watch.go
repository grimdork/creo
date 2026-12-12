package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/grimdork/climate/fx"
	"github.com/grimdork/creo/internal/fiat"
	"github.com/grimdork/creo/internal/targets"
)

// RunWatch watches target sources and rebuilds on every change.
func RunWatch(f *fiat.File, name string, opts RunOpts) {
	dir := filepath.Dir(f.Path())

	t := fiat.FindTarget(f, name)
	if t == nil {
		fx.Fprint(os.Stderr, "{red}target {:q} not found{@}\n", name)
		return
	}

	if t.IsVirtual || t.Sources == "" {
		fx.Fprint(os.Stderr, "{red}target {:q} has no sources to watch{@}\n", name)
		return
	}

	if err := RunTarget(f, name, opts); err != nil {
		fx.Fprint(os.Stderr, "{red}error: {}{@}\n", err)
	}

	fx.Println(`{cyan}Watching target "{}" for changes...{@}`, name)

	prevHash, _ := fileHash(t, f, dir)

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		curFiat, err := fiat.Parse(f.Path())
		if err != nil {
			if opts.Verbose {
				fx.Fprint(os.Stderr, "  {red}re-parse: {}{@}\n", err)
			}
			continue
		}
		if opts.BuildDir != "" {
			curFiat.Vars["BUILDDIR"] = &fiat.Var{Name: "BUILDDIR", Value: opts.BuildDir}
		}
		if err := targets.Apply(curFiat); err != nil {
			if opts.Verbose {
				fx.Fprint(os.Stderr, "  {red}apply: {}{@}\n", err)
			}
			continue
		}

		curT := fiat.FindTarget(curFiat, name)
		if curT == nil {
			if opts.Verbose {
				fx.Fprint(os.Stderr, "  {red}target {:q}: no longer exists{@}\n", name)
			}
			continue
		}

		curHash, hashErr := fileHash(curT, curFiat, dir)
		if hashErr != nil {
			if opts.Verbose {
				fx.Fprint(os.Stderr, "  {warning}watch hash: {}{@}\n", hashErr)
			}
			continue
		}

		if curHash != prevHash {
			fx.Println("{warning}  Change detected, rebuilding...{@}")
			if err := RunTarget(curFiat, name, opts); err != nil {
				fx.Fprint(os.Stderr, "  {red}error: {}{@}\n", err)
			}
			prevHash = curHash
		}
	}
}

func fileHash(t *fiat.Target, f *fiat.File, dir string) (string, error) {
	paths, err := collectFilePaths(t, f, dir)
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
