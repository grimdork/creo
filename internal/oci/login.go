package oci

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

type dockerConfig struct {
	Auths map[string]dockerAuthEntry `json:"auths"`
}

type dockerAuthEntry struct {
	Auth string `json:"auth,omitempty"`
}

const dockerIOKey = "https://index.docker.io/v1/"

func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// Login stores OCI registry credentials in ~/.docker/config.json.
func Login() error {
	reader := bufio.NewReader(os.Stdin)

	fmt.Print("Registry (default: docker.io): ")
	registry, err := readLine(reader)
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("reading registry: %w", err)
	}
	registry = strings.TrimSpace(registry)
	if registry == "" {
		registry = DefDockerHub
	}
	if registry == DefDockerHub || registry == "index.docker.io" {
		registry = dockerIOKey
	}

	fmt.Print("Username: ")
	username, err := readLine(reader)
	if err != nil {
		return fmt.Errorf("reading username: %w", err)
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return fmt.Errorf("username required")
	}
	if strings.ContainsRune(username, ':') {
		return fmt.Errorf("username must not contain ':'")
	}

	fmt.Print("Password: ")
	var password string
	passwordBytes, err := term.ReadPassword(int(os.Stdin.Fd()))
	if err != nil {
		// term.ReadPassword fails on non-TTY (pipes, CI).
		// Read from the existing buffered reader — no terminal echo to suppress.
		password, err = readLine(reader)
		if err != nil {
			return fmt.Errorf("reading password: %w", err)
		}
	} else {
		password = string(passwordBytes)
	}
	fmt.Println()
	if password == "" {
		return fmt.Errorf("password required")
	}

	auth := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))

	dockerDir := os.Getenv("DOCKER_CONFIG")
	if dockerDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("home dir: %w", err)
		}
		dockerDir = filepath.Join(home, ".docker")
	}
	configPath := filepath.Join(dockerDir, "config.json")

	var raw map[string]any
	data, err := os.ReadFile(configPath)
	if err == nil {
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("parsing existing config: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("reading existing config: %w", err)
	}
	if raw == nil {
		raw = make(map[string]any)
	}
	auths, _ := raw["auths"].(map[string]any)
	if auths == nil {
		auths = make(map[string]any)
	}
	auths[registry] = dockerAuthEntry{Auth: auth}
	raw["auths"] = auths

	if err := os.MkdirAll(filepath.Dir(configPath), 0700); err != nil {
		return fmt.Errorf("creating config dir: %w", err)
	}

	outData, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding config: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(configPath), "config.json.*.tmp")
	if err != nil {
		return fmt.Errorf("creating temp config: %w", err)
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("chmod temp config: %w", err)
	}
	if _, err := tmp.Write(outData); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("writing config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("closing config: %w", err)
	}
	if err := os.Rename(tmpPath, configPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("replacing config: %w", err)
	}

	return nil
}
