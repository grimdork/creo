package oci

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
)

func cleanTarPath(p string) (string, error) {
	p = strings.ReplaceAll(p, `\`, "/")
	p = strings.TrimLeft(p, "/")
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("invalid tar path %q", p)
	}
	return cleaned, nil
}

func certsLayer(caCert string) (v1.Layer, error) {
	data, err := os.ReadFile(caCert)
	if err != nil {
		return nil, err
	}
	return layerFromBytes(caCertPath, data, 0644)
}

func binaryLayer(binary, appDir, name string) (v1.Layer, error) {
	data, err := os.ReadFile(binary)
	if err != nil {
		return nil, err
	}
	return layerFromBytes(path.Join(appDir, name), data, 0755)
}

func directoryLayer(srcDir, appDir string) (v1.Layer, error) {
	if appDir == "" {
		appDir = DefAppDir
	}

	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)

	walkErr := filepath.WalkDir(srcDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target, err := cleanTarPath(path.Join(appDir, filepath.ToSlash(rel)))
		if err != nil {
			return err
		}

		fi, err := d.Info()
		if err != nil {
			return err
		}

		link := ""
		if fi.Mode()&os.ModeSymlink != 0 {
			link, err = os.Readlink(p)
			if err != nil {
				return err
			}
		}

		header, err := tar.FileInfoHeader(fi, link)
		if err != nil {
			return err
		}
		header.Name = target
		header.ModTime = time.Time{}

		if fi.IsDir() {
			header.Name += "/"
		}

		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		if fi.Mode().IsRegular() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if _, err := tw.Write(data); err != nil {
				return err
			}
		}
		return nil
	})
	if closeErr := tw.Close(); closeErr != nil && walkErr == nil {
		walkErr = closeErr
	}
	if walkErr != nil {
		return nil, fmt.Errorf("taring %q: %w", srcDir, walkErr)
	}

	raw := buf.Bytes()
	return tarball.LayerFromOpener(func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(raw)), nil
	})
}

func extraFileLayer(src, dst string, isURL bool) (v1.Layer, error) {
	var data []byte
	var mode int64 = 0644

	if isURL {
		u, err := url.Parse(src)
		if err != nil {
			return nil, fmt.Errorf("invalid URL %q: %w", src, err)
		}
		host := u.Hostname()
		if u.Scheme != "https" && !(u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1")) {
			return nil, fmt.Errorf("refusing non-HTTPS download URL %q", src)
		}
		resp, err := httpClient.Get(src)
		if err != nil {
			return nil, fmt.Errorf("downloading %s: %w", src, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("downloading %s: %s", src, resp.Status)
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, maxDownloadBytes+1))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", src, err)
		}
		if len(data) > maxDownloadBytes {
			return nil, fmt.Errorf("downloading %s: response exceeds %d bytes", src, maxDownloadBytes)
		}
	} else {
		fi, err := os.Stat(src)
		if err != nil {
			return nil, fmt.Errorf("stat %s: %w", src, err)
		}
		mode = int64(fi.Mode().Perm())
		data, err = os.ReadFile(src)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", src, err)
		}
	}

	return layerFromBytes(dst, data, mode)
}
