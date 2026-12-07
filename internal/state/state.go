// Package state persists created API Gateway identifiers per target origin so
// that gateways are reused across runs instead of recreated.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/r9Mody/curl_proxy/internal/config"
)

// Gateway records an API Gateway created for a single origin.
type Gateway struct {
	APIID string `json:"api_id"`
	Stage string `json:"stage"`
}

// State maps "region|origin" keys to the gateway created for that origin.
type State struct {
	// Gateways is keyed by region and origin so that switching regions does
	// not reuse a gateway that lives elsewhere.
	Gateways map[string]Gateway `json:"gateways"`

	path string
}

func key(region, origin string) string {
	return region + "|" + origin
}

// Path returns the full path to state.json.
func Path() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "state.json"), nil
}

// Load reads state.json. A missing file yields an empty, ready-to-use State.
func Load() (*State, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	s := &State{Gateways: map[string]Gateway{}, path: path}

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading state %s: %w", path, err)
	}
	if len(data) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("parsing state %s: %w", path, err)
	}
	if s.Gateways == nil {
		s.Gateways = map[string]Gateway{}
	}
	return s, nil
}

// Get returns the stored gateway for an origin in a region, if any.
func (s *State) Get(region, origin string) (Gateway, bool) {
	g, ok := s.Gateways[key(region, origin)]
	return g, ok
}

// Set records a gateway for an origin in a region and persists the state.
func (s *State) Set(region, origin string, g Gateway) error {
	s.Gateways[key(region, origin)] = g
	return s.save()
}

// save writes the state atomically with restrictive permissions.
func (s *State) save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("creating state directory: %w", err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding state: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("writing state: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("replacing state: %w", err)
	}
	return nil
}
