package util

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// GlobFiles returns files matching a glob pattern, optionally with ** recursive matching.
func GlobFiles(pattern, dir string) ([]string, error) {
	if !strings.Contains(pattern, "**") {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			return nil, err
		}
		return matches, nil
	}

	normPattern := strings.TrimPrefix(filepath.ToSlash(pattern), "./")
	walkRoot := dir
	if idx := strings.Index(normPattern, "**"); idx > 0 {
		prefix := strings.TrimSuffix(normPattern[:idx], "/")
		if prefix != "" && !strings.ContainsAny(prefix, "*?[") {
			walkRoot = filepath.Join(dir, filepath.FromSlash(prefix))
			normPattern = strings.TrimPrefix(normPattern[idx:], "/")
		}
	}

	var files []string
	err := filepath.WalkDir(walkRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(walkRoot, path)
		if err != nil {
			return nil
		}
		if matchGlob(normPattern, filepath.ToSlash(rel)) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return files, err
	}
	return files, nil
}

func matchGlob(pattern, name string) bool {
	parts := strings.Split(pattern, "/")
	nameParts := strings.Split(name, "/")

	var match func(pi, ni int) bool
	match = func(pi, ni int) bool {
		for pi < len(parts) && ni < len(nameParts) {
			if parts[pi] == "**" {
				for pi < len(parts) && parts[pi] == "**" {
					pi++
				}
				if pi >= len(parts) {
					return true
				}
				for ni <= len(nameParts) {
					if match(pi, ni) {
						return true
					}
					ni++
				}
				return false
			}
			m, _ := filepath.Match(parts[pi], nameParts[ni])
			if !m {
				return false
			}
			pi++
			ni++
		}
		for pi < len(parts) && parts[pi] == "**" {
			pi++
		}
		return pi == len(parts) && ni == len(nameParts)
	}
	return match(0, 0)
}

// CopyFile copies a file from src to dest, using a temporary file and rename for atomicity.
func CopyFile(src, dest string) (err error) {
	absSrc, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	absDest, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	if absSrc == absDest {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return err
	}

	sf, err := os.Open(src)
	if err != nil {
		return err
	}
	defer sf.Close()

	si, err := sf.Stat()
	if err != nil {
		return err
	}

	df, err := os.CreateTemp(filepath.Dir(dest), filepath.Base(dest)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := df.Name()
	if err := df.Chmod(si.Mode()); err != nil {
		df.Close()
		os.Remove(tmpPath)
		return err
	}

	if _, err := io.Copy(df, sf); err != nil {
		df.Close()
		os.Remove(tmpPath)
		return err
	}

	if err := df.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}

	if err := os.Rename(tmpPath, dest); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}
