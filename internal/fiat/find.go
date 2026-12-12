package fiat

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/grimdork/creo/internal/picker"
)

func isRegularFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// FindFiat locates a fiat file by explicit path, or by searching the current directory for "fiat" or "*.fiat" files.
func FindFiat(explicitPath string) (string, bool) {
	if explicitPath != "" {
		if isRegularFile(explicitPath) {
			return explicitPath, true
		}
		return "", false
	}
	if isRegularFile("fiat") {
		return "fiat", true
	}

	rawMatches, err := filepath.Glob("*.fiat")
	if err != nil {
		return "", false
	}

	var matches []string
	for _, m := range rawMatches {
		if isRegularFile(m) {
			matches = append(matches, m)
		}
	}

	if len(matches) == 0 {
		return "", false
	}

	sort.Strings(matches)

	if len(matches) == 1 {
		return matches[0], true
	}

	selected, err := picker.Run(matches)
	if err != nil {
		return "", false
	}
	if selected == "" {
		return "", false
	}
	return selected, true
}
