// Package config loads and bootstraps the curl_proxy configuration file.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// AWS holds the static AWS credentials and region used for every request.
type AWS struct {
	AccessKeyID     string `yaml:"access_key_id"`
	SecretAccessKey string `yaml:"secret_access_key"`
	Region          string `yaml:"region"`
}

// Config is the top-level configuration structure.
type Config struct {
	AWS AWS `yaml:"aws"`
}

// template is written on first run with placeholder values.
const template = `aws:
  access_key_id: ""
  secret_access_key: ""
  region: us-east-1
`

// ErrCreatedTemplate is returned by Load when the config file did not exist and
// a template was created in its place. The caller should instruct the user to
// fill it in and exit non-zero without sending any request.
var ErrCreatedTemplate = errors.New("config template created")

// Dir returns the directory that holds the config and state files:
// ~/.config/curl_proxy.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".config", "curl_proxy"), nil
}

// Path returns the full path to config.yaml.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yaml"), nil
}

// Load reads the configuration file. If the file is missing it writes the
// template (mode 0600) and returns ErrCreatedTemplate together with the path.
func Load() (*Config, string, error) {
	path, err := Path()
	if err != nil {
		return nil, "", err
	}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if cerr := createTemplate(path); cerr != nil {
			return nil, path, cerr
		}
		return nil, path, ErrCreatedTemplate
	}
	if err != nil {
		return nil, path, fmt.Errorf("reading config %s: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, path, fmt.Errorf("parsing config %s: %w", path, err)
	}
	return &cfg, path, nil
}

// createTemplate creates the config directory and writes the placeholder file
// with restrictive permissions.
func createTemplate(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating config directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(template), 0o600); err != nil {
		return fmt.Errorf("writing config template: %w", err)
	}
	return nil
}

// Valid reports whether the credentials and region are all non-empty.
func (c *Config) Valid() bool {
	return c.AWS.AccessKeyID != "" && c.AWS.SecretAccessKey != "" && c.AWS.Region != ""
}
