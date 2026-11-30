package mcp

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// trustFile, in $LARP_HOME, remembers the projects whose servers the person allowed for good:
// project directory → SHA-256 of its mcp.json when it was allowed. A changed file is asked about
// again, so a pull cannot swap in another command unnoticed.
const trustFile = "mcp-trust.json"

func trusted(home, project, digest string) bool {
	if home == "" || digest == "" {
		return false
	}
	m, err := readTrust(home)
	return err == nil && m[project] == digest
}

func readTrust(home string) (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(home, trustFile))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// trust records that the person allowed project's servers as its file is now.
func trust(home, project, digest string) error {
	m, err := readTrust(home)
	if err != nil {
		m = map[string]string{} // an unreadable file is replaced
	}
	m[project] = digest
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(home, trustFile+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(home, trustFile))
}
