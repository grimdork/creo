package targets

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/grimdork/creo/internal/fiat"
)

// stripTOMLValue extracts a TOML string value, stripping any trailing # comment outside quotes.
func stripTOMLValue(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) > 0 && (s[0] == '"' || s[0] == '\'') {
		q := s[0]
		if end := strings.IndexByte(s[1:], q); end >= 0 {
			return s[1 : 1+end]
		}
	}
	if idx := strings.IndexByte(s, '#'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return strings.Trim(s, "'\"")
}

// CrateName reads the crate name from Cargo.toml.
func CrateName(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "Cargo.toml"))
	if err != nil {
		return filepath.Base(dir)
	}
	inPackage := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "[package]" {
			inPackage = true
			continue
		}
		if inPackage {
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

func rustTriple(arch, os string) string {
	a := strings.ToLower(arch)
	o := strings.ToLower(os)

	var triple string
	switch a {
	case "amd64", "x86_64":
		triple = "x86_64"
	case "arm64", "aarch64":
		triple = "aarch64"
	case "arm":
		triple = "armv7"
	default:
		return ""
	}

	switch o {
	case "linux":
		if a == "arm" {
			triple += "-unknown-linux-gnueabihf"
		} else {
			triple += "-unknown-linux-gnu"
		}
	case "darwin", "macos":
		triple += "-apple-darwin"
	case "freebsd":
		triple += "-unknown-freebsd"
	case "windows":
		triple += "-pc-windows-msvc"
	default:
		return ""
	}

	return triple
}

func applyRust(f *fiat.File, t *fiat.Target) {
	absDir := absDir(f)

	crateName := CrateName(absDir)

	setDefaultVar(f.Vars, "CARGO", "cargo")
	setDefaultVar(f.Vars, "PROJECT", crateName)
	proj := f.Vars["PROJECT"].Value

	bd := BuildDir(f)
	defBin := bd + "/release/" + proj
	if isDebug(t) {
		defBin = bd + "/debug/" + proj
	}
	t.Bin = expandBin(f, t, defBin)

	if t.Sources == "" {
		t.Sources = "src/**/*.rs Cargo.toml Cargo.lock"
	}

	if len(t.Tmp) == 0 {
		t.Tmp = []string{"target"}
	}

	if len(t.Cmds) == 0 {
		release := " --release"
		profile := "release"
		if isDebug(t) {
			release = ""
			profile = "debug"
		}
		t.Cmds = append(t.Cmds, `ext=""; [ "$os" = "windows" ] && ext=".exe"; $CARGO build`+release+` $args 2>&1 && mkdir -p "$(dirname "$bin")" && cp "target/${CARGO_BUILD_TARGET:+$CARGO_BUILD_TARGET/}`+profile+`/`+crateName+`${ext}" "$bin"`)
	}
}
