package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/grimdork/climate/fx"
	"github.com/grimdork/creo/internal/fiat"
	"github.com/grimdork/creo/internal/targets"
	"github.com/grimdork/creo/internal/util"
)

func runCombo(bt *buildTask) {
	bt.comboEnv = os.Environ()
	bt.activeArch = ensureArch(bt.c.arch)
	bt.activeOS = ensureOS(bt.c.osval)
	bt.comboEnv = append(bt.comboEnv, targets.CrossEnv(bt.t.Language, bt.c.arch, bt.c.osval)...)

	bt.comboVars = baseComboVars(bt.f, bt.t, bt.activeArch, bt.activeOS, bt.outputs)
	resolvedBin := resolvePath(bt.dir, bt.c.bin)
	comboCmds := expandedCmds(bt.f, bt.t, bt.activeArch, bt.activeOS, bt.outputs)

	if bt.multi && !bt.opts.Rebuild && !bt.t.IsVirtual && bt.c.bin != "" && len(bt.t.Install) == 0 && bt.t.Brew == nil && bt.t.OCI == nil && bt.t.Sources != "" {
		if _, err := os.Stat(resolvedBin); err == nil {
			comboKey := bt.name + "_" + bt.activeArch + "_" + bt.activeOS
			cached := checkCache(bt.dir, comboKey, bt.sources, comboCmds)
			if bt.opts.CacheStats != nil {
				if cached {
					bt.opts.CacheStats.L1Hit()
				} else {
					bt.opts.CacheStats.L1Miss()
				}
			}
			if cached {
				if bt.opts.Verbose {
					fx.Println(`  {warning}{} up to date (cached){@}`, bt.c.bin)
				}
				bt.outputs.Store(bt.name, bt.activeArch, bt.activeOS, bt.c.bin)
				return
			}
		}
		if bt.opts.CacheRemote != "" {
			comboKey := bt.name + "_" + bt.activeArch + "_" + bt.activeOS
			hash, ok := tryRemoteCache(bt.opts.CacheRemote, comboKey, bt.sources, comboCmds)
			if bt.opts.CacheStats != nil {
				if ok {
					bt.opts.CacheStats.L2Hit()
				} else {
					bt.opts.CacheStats.L2Miss()
				}
			}
			if ok {
				if pullAndSave(bt.opts.CacheRemote, hash, comboKey, resolvedBin) {
					if err := writeCache(bt.dir, comboKey, bt.sources, comboCmds); err != nil && bt.opts.Verbose {
						fx.Fprint(os.Stderr, "  {red}{}: cache write: {}{@}\n", comboKey, err)
					}
					bt.outputs.Store(bt.name, bt.activeArch, bt.activeOS, bt.c.bin)
					if bt.opts.Verbose {
						fx.Println(`  {warning}{} up to date (remote cache){@}`, bt.c.bin)
					}
					return
				}
			}
		}
	}

	if bt.t.Bin != "" {
		bt.comboVars["bin"] = &fiat.Var{Name: "bin", Value: bt.c.bin}
		if !bt.opts.DryRun && bt.opts.Rebuild && len(bt.t.Cmds) > 0 {
			if err := os.Remove(resolvedBin); err != nil && !os.IsNotExist(err) && bt.opts.Verbose {
				fx.Fprint(os.Stderr, "  {red}{}: remove binary {:q}: {}{@}\n", bt.name, bt.c.bin, err)
			}
		}
	}
	if bt.t.Sources != "" {
		bt.comboVars["sources"] = &fiat.Var{Name: "sources", Value: fiat.Expand(bt.t.Sources, bt.comboVars, 0)}
	}

	if len(bt.t.Cmds) > 0 && (bt.opts.DryRun || bt.opts.Verbose) {
		if bt.t.Bin != "" {
			fx.Println(`  {cyan}Building {} ...{@}`, bt.c.bin)
		}
	}
	for _, cmd := range bt.t.Cmds {
		expanded := fiat.Expand(cmd, bt.comboVars, 0)
		if bt.opts.DryRun || bt.opts.Verbose {
			fx.Println(`  {cyan}{}{@}`, expanded)
		}
		if bt.opts.DryRun {
			continue
		}
		if err := execCmd(expanded, bt.dir, bt.comboEnv); err != nil {
			bt.errCh <- fmt.Errorf("%s: command failed: %w", bt.f.Path(), err)
			return
		}
	}

	if !bt.opts.DryRun && len(bt.t.Cmds) > 0 && bt.t.Bin != "" {
		if _, err := os.Stat(resolvedBin); os.IsNotExist(err) {
			bt.errCh <- fmt.Errorf("%s: binary %q was not created by target %q", bt.f.Path(), bt.c.bin, bt.name)
			return
		}
		bt.outputs.Store(bt.name, bt.activeArch, bt.activeOS, bt.c.bin)
		if bt.t.Sources != "" && bt.multi {
			comboKey := bt.name + "_" + bt.activeArch + "_" + bt.activeOS
			if err := writeCache(bt.dir, comboKey, bt.sources, comboCmds); err != nil && bt.opts.Verbose {
				fx.Fprint(os.Stderr, "  {red}{}: cache write: {}{@}\n", bt.name, err)
			}
			if bt.opts.CacheRemote != "" {
				key, err := computeCacheKey(bt.sources, comboCmds)
				if err != nil {
					if bt.opts.Verbose {
						fx.Fprint(os.Stderr, "  {red}{}: cache key: {}{@}\n", bt.name, err)
					}
				} else {
					bt.wg.Add(1)
					go func() {
						defer bt.wg.Done()
						pushRemote(bt.opts.CacheRemote, key, comboKey, resolvedBin, bt.dir, bt.sources, comboCmds)
					}()
				}
			}
		}
	}

	for _, inst := range bt.t.Install {
		expanded := fiat.Expand(inst, bt.comboVars, 0)
		expanded = os.ExpandEnv(expanded)
		src := resolvedBin
		dest := expanded
		if idx := strings.IndexByte(expanded, ':'); idx >= 0 {
			src = resolvePath(bt.dir, expanded[:idx])
			dest = expanded[idx+1:]
		}
		dest = resolvePath(bt.dir, dest)
		if si, err := os.Stat(dest); err == nil && si.IsDir() {
			dest = filepath.Join(dest, filepath.Base(src))
		}
		fx.Println(`  {cyan}Installed {} -> {}{@}`, src, dest)
		if bt.opts.DryRun {
			continue
		}
		if err := util.CopyFile(src, dest); err != nil {
			bt.errCh <- fmt.Errorf("%s: install of %s: %w", bt.f.Path(), src, err)
			return
		}
	}

	if bt.t.Brew != nil && !bt.opts.DryRun {
		handleBrew(bt)
	}

	if bt.t.OCI != nil && !bt.opts.DryRun {
		handleOCI(bt)
	}
}
