package oci

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/tarball"
	"github.com/grimdork/climate/fx"
	"github.com/grimdork/climate/paths"
)

const maxDownloadBytes = 64 << 20 // 64 MiB

var (
	ociCacheMu sync.Mutex
	httpClient = &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			if len(via) > 0 && via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
				return fmt.Errorf("refusing redirect from https to %s", req.URL.Scheme)
			}
			return nil
		},
	}
)

const caCertPath = "etc/ssl/certs/ca-certificates.crt"

var caCertURL = "https://curl.se/ca/cacert.pem"

// Config holds parameters for building an OCI container image.
type Config struct {
	Binary     string
	AppDir     string
	Name       string
	CACert     string
	BaseImage  string
	Arch       string
	OS         string
	SBOM       bool
	Entrypoint []string
	Files      []ExtraFile
}

// ExtraFile describes a file to include in the image. Src is a local path
// or URL; Dst is the destination path inside the image.
type ExtraFile struct {
	Src   string
	Dst   string
	IsURL bool
}

func digestPath(path string) string {
	if len(path) < 4 || !strings.HasSuffix(path, ".tar") {
		return path + ".digest"
	}
	return path[:len(path)-4] + ".digest"
}

// Build creates an OCI container image from the given configuration.
func Build(cfg Config) (v1.Image, error) {
	var img v1.Image
	if cfg.BaseImage != "" {
		var err error
		img, err = pullImage(cfg)
		if err != nil {
			return nil, fmt.Errorf("base image: %w", err)
		}
	} else {
		img = empty.Image
	}

	fi, err := os.Stat(cfg.Binary)
	if err != nil {
		return nil, fmt.Errorf("binary %q: %w", cfg.Binary, err)
	}

	appDir := cfg.AppDir
	if appDir == "" {
		appDir = DefAppDir
	}

	if fi.IsDir() {
		layer, err := directoryLayer(cfg.Binary, appDir)
		if err != nil {
			return nil, err
		}
		img, err = mutate.AppendLayers(img, layer)
		if err != nil {
			return nil, err
		}
	} else {
		layer, err := binaryLayer(cfg.Binary, appDir, cfg.Name)
		if err != nil {
			return nil, err
		}
		img, err = mutate.AppendLayers(img, layer)
		if err != nil {
			return nil, err
		}

		if cfg.SBOM {
			sbomData, err := generateSBOM(cfg.Binary, appDir, cfg.Name)
			if err != nil {
				return nil, fmt.Errorf("SBOM: %w", err)
			}
			sl, err := sbomLayer(sbomData)
			if err != nil {
				return nil, fmt.Errorf("SBOM layer: %w", err)
			}
			img, err = mutate.AppendLayers(img, sl)
			if err != nil {
				return nil, err
			}
		}
	}

	if cfg.CACert != "" {
		cl, err := certsLayer(cfg.CACert)
		if err != nil {
			return nil, fmt.Errorf("CA certs: %w", err)
		}
		img, err = mutate.AppendLayers(img, cl)
		if err != nil {
			return nil, err
		}
	}

	for _, ef := range cfg.Files {
		fl, err := extraFileLayer(ef.Src, ef.Dst, ef.IsURL)
		if err != nil {
			return nil, fmt.Errorf("extra file %q: %w", ef.Dst, err)
		}
		img, err = mutate.AppendLayers(img, fl)
		if err != nil {
			return nil, err
		}
	}

	entrypoint := cfg.Entrypoint
	if len(entrypoint) == 0 {
		entrypoint = []string{path.Join(appDir, cfg.Name)}
	}

	cf, err := img.ConfigFile()
	if err != nil {
		return nil, err
	}
	cf = cf.DeepCopy()
	cf.Config.Entrypoint = entrypoint
	if cfg.Arch != "" {
		cf.Architecture = cfg.Arch
	}
	if cfg.OS != "" {
		cf.OS = cfg.OS
	}
	img, err = mutate.ConfigFile(img, cf)
	if err != nil {
		return nil, err
	}

	img, err = mutate.Time(img, time.Time{})
	if err != nil {
		return nil, err
	}

	return img, nil
}

func pullImage(cfg Config) (v1.Image, error) {
	ref, err := name.ParseReference(cfg.BaseImage)
	if err != nil {
		return nil, fmt.Errorf(errInvalidRef, cfg.BaseImage, err)
	}

	cacheDir, err := cacheDirectory()
	if err != nil {
		return nil, err
	}

	cacheKey := cacheKeyName(cfg.BaseImage, cfg.Arch, cfg.OS)
	cachePath := filepath.Join(cacheDir, cacheKey+".tar")

	auth, err := authn.DefaultKeychain.Resolve(ref.Context())
	if err != nil {
		return nil, fmt.Errorf(errAuth, err)
	}

	var plat *v1.Platform
	if cfg.Arch != "" && cfg.OS != "" {
		plat = &v1.Platform{Architecture: cfg.Arch, OS: cfg.OS}
	}

	if img := loadFromCache(cachePath, ref, auth, plat); img != nil {
		return img, nil
	}

	opts := []remote.Option{remote.WithAuth(auth)}
	if plat != nil {
		opts = append(opts, remote.WithPlatform(*plat))
	}

	img, err := remote.Image(ref, opts...)
	if err != nil {
		return nil, fmt.Errorf("pulling %q: %w", cfg.BaseImage, err)
	}

	if err := saveToCache(img, cachePath); err != nil {
		fx.Fprint(os.Stderr, "  {warning}OCI cache write: {}{@}\n", err)
	}

	return img, nil
}

var ociCacheDirFn = defaultOCICacheDir

func defaultOCICacheDir() (string, error) {
	p, err := paths.New("creo")
	if err != nil {
		return "", err
	}
	return filepath.Join(p.UserBase, "oci"), nil
}

// OCICachePath returns the path to the OCI image cache directory.
func OCICachePath() (string, error) {
	return ociCacheDirFn()
}

func cacheDirectory() (string, error) {
	dir, err := ociCacheDirFn()
	if err != nil {
		return "", fmt.Errorf("paths: %w", err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("creating cache dir %q: %w", dir, err)
	}
	return dir, nil
}

func cacheKeyName(ref, arch, os string) string {
	s := ref + "|" + arch + "|" + os
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h[:16])
}

func loadFromCache(cachePath string, ref name.Reference, auth authn.Authenticator, plat *v1.Platform) v1.Image {
	ociCacheMu.Lock()
	defer ociCacheMu.Unlock()

	if _, err := os.Stat(cachePath); err != nil {
		return nil
	}

	dp := digestPath(cachePath)
	data, err := os.ReadFile(dp)
	if err != nil {
		os.Remove(cachePath)
		return nil
	}
	storedDigest := strings.TrimSpace(string(data))

	opts := []remote.Option{remote.WithAuth(auth)}
	if plat != nil {
		opts = append(opts, remote.WithPlatform(*plat))
	}
	desc, err := remote.Get(ref, opts...)
	if err != nil {
		return nil
	}

	remoteDigest := desc.Digest.String()
	if resolvedImg, err := desc.Image(); err == nil {
		if d, err := resolvedImg.Digest(); err == nil {
			remoteDigest = d.String()
		}
	}

	if remoteDigest != storedDigest {
		os.Remove(cachePath)
		os.Remove(dp)
		return nil
	}

	img, err := tarball.ImageFromPath(cachePath, nil)
	if err != nil {
		os.Remove(cachePath)
		os.Remove(dp)
		return nil
	}
	return img
}

func saveToCache(img v1.Image, cachePath string) error {
	ociCacheMu.Lock()
	defer ociCacheMu.Unlock()

	if err := os.MkdirAll(filepath.Dir(cachePath), 0755); err != nil {
		return err
	}

	raw, err := img.RawManifest()
	if err != nil {
		return err
	}
	h := sha256.Sum256(raw)
	digest := "sha256:" + hex.EncodeToString(h[:])

	tmpFile, err := os.CreateTemp(filepath.Dir(cachePath), filepath.Base(cachePath)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	tmpFile.Close()

	ref, err := name.NewTag("creo-cache:latest")
	if err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := tarball.WriteToFile(tmpPath, ref, img); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, cachePath); err != nil {
		os.Remove(tmpPath)
		return err
	}

	dp := digestPath(cachePath)
	dTmp, err := os.CreateTemp(filepath.Dir(dp), filepath.Base(dp)+".*.tmp")
	if err != nil {
		return err
	}
	dTmpPath := dTmp.Name()
	if _, err := dTmp.WriteString(digest + "\n"); err != nil {
		dTmp.Close()
		os.Remove(dTmpPath)
		return err
	}
	if err := dTmp.Close(); err != nil {
		os.Remove(dTmpPath)
		return err
	}
	if err := os.Rename(dTmpPath, dp); err != nil {
		os.Remove(dTmpPath)
		return err
	}
	return nil
}

// FetchCACert downloads the Mozilla CA certificate bundle from curl.se.
func FetchCACert() ([]byte, error) {
	resp, err := httpClient.Get(caCertURL)
	if err != nil {
		return nil, fmt.Errorf("downloading %s: %w", caCertURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading %s: %s", caCertURL, resp.Status)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	if len(data) > maxDownloadBytes {
		return nil, fmt.Errorf("downloading %s: response exceeds %d bytes", caCertURL, maxDownloadBytes)
	}

	return data, nil
}

// WriteTarball writes an OCI image to a tar file at the given path with the given tag.
func WriteTarball(img v1.Image, path, tag string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	ref, err := name.NewTag(tag)
	if err != nil {
		return err
	}

	return tarball.WriteToFile(path, ref, img)
}
