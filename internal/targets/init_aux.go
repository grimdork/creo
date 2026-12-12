package targets

import (
	"os/exec"
	"strings"

	"github.com/grimdork/climate/fx"
	"github.com/grimdork/creo/internal/fiat"
)

func gitConfigUser() string {
	out, err := exec.Command("git", "config", "--global", "user.name").Output()
	if err != nil {
		return ""
	}
	name := strings.TrimSpace(string(out))
	out, err = exec.Command("git", "config", "--global", "user.email").Output()
	if err != nil {
		return name
	}
	email := strings.TrimSpace(string(out))
	if email != "" {
		return name + " <" + email + ">"
	}
	return name
}

func upsertTarget(file *fiat.File, nt *fiat.Target, force, verbose bool) {
	existing := fiat.FindTarget(file, nt.Name)
	if existing == nil {
		file.AddTarget(nt)
		if verbose {
			fx.Println("  {success}Added {} target{@}", nt.Name)
		}
		return
	}
	if force {
		*existing = *nt
		if verbose {
			fx.Println("  {success}Replaced {} target{@}", nt.Name)
		}
		return
	}
	if verbose {
		fx.Println("  {warning}Skipped {} target (already exists){@}", nt.Name)
	}
}

// InitArchive adds an archive target to the fiat file.
func InitArchive(dir string, force, verbose bool) ([]string, error) {
	file, err := ensureFiat(dir)
	if err != nil {
		return nil, err
	}
	at := &fiat.Target{
		Name:     "archive",
		Language: "archive",
		Desc:     "Create release archive",
		Requires: []string{"build"},
	}
	upsertTarget(file, at, force, verbose)
	if err := file.Write(); err != nil {
		return nil, err
	}
	return nil, nil
}

// InitDeb adds a deb packaging target to the fiat file.
func InitDeb(dir string, force, verbose bool) ([]string, error) {
	file, err := ensureFiat(dir)
	if err != nil {
		return nil, err
	}
	maint := gitConfigUser()
	if maint == "" {
		maint = DefMaintainer
	}
	dt := &fiat.Target{
		Name:     "deb",
		Language: "deb",
		Desc:     "Create .deb package",
		Requires: []string{"build"},
		Vars:     []*fiat.Var{{Name: "maintainer", Value: maint}},
	}
	upsertTarget(file, dt, force, verbose)
	if err := file.Write(); err != nil {
		return nil, err
	}
	return nil, nil
}

// InitRpm adds an RPM packaging target to the fiat file.
func InitRpm(dir string, force, verbose bool) ([]string, error) {
	file, err := ensureFiat(dir)
	if err != nil {
		return nil, err
	}
	maint := gitConfigUser()
	if maint == "" {
		maint = DefMaintainer
	}
	rt := &fiat.Target{
		Name:     "rpm",
		Language: "rpm",
		Desc:     "Create .rpm package",
		Requires: []string{"build"},
		Vars:     []*fiat.Var{{Name: "maintainer", Value: maint}},
	}
	upsertTarget(file, rt, force, verbose)
	if err := file.Write(); err != nil {
		return nil, err
	}
	return nil, nil
}

// InitBrew adds a Homebrew formula target to the fiat file.
func InitBrew(dir string, force, verbose bool) ([]string, error) {
	file, err := ensureFiat(dir)
	if err != nil {
		return nil, err
	}
	bt := &fiat.Target{
		Name:     "brew",
		Language: "brew",
		Desc:     "Create Homebrew formula",
		Requires: []string{"archive"},
		Vars:     []*fiat.Var{{Name: "tap", Value: "user/homebrew-tools"}},
	}
	upsertTarget(file, bt, force, verbose)
	if err := file.Write(); err != nil {
		return nil, err
	}
	return nil, nil
}
