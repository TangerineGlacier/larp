package permission

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

// ProjectFile is the project's settings file, relative to the project directory.
var ProjectFile = filepath.Join(".larp", "settings.json")

// LoadProject reads the project's deny rules from <dir>/.larp/settings.json. A project can only
// make things stricter: anything else under "permissions" (a mode, allow rules, the override
// for writes outside the working directory, additional directories) is ignored, and each such key is reported in
// warnings, because a repository someone else wrote must not be able to loosen what the user
// set. A missing file is not an error; a file that cannot be read or parsed is.
func LoadProject(dir string) (deny, warnings []string, err error) {
	path := filepath.Join(dir, ProjectFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("permissions: %w", err)
	}
	var file struct {
		Permissions map[string]json.RawMessage `json:"permissions"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, nil, fmt.Errorf("permissions: %s: %w", path, err)
	}
	for key, raw := range file.Permissions {
		if key != "deny" {
			warnings = append(warnings, fmt.Sprintf("%s: permissions.%s is ignored: a project can only add deny rules", path, key))
			continue
		}
		if err := json.Unmarshal(raw, &deny); err != nil {
			return nil, nil, fmt.Errorf("permissions: %s: permissions.deny must be a list of strings: %w", path, err)
		}
	}
	for _, r := range deny {
		rule, err := ParseRule(r)
		if err != nil {
			return nil, nil, fmt.Errorf("permissions: %s: permissions.deny: %w", path, err)
		}
		if rule.Dir != "" || rule.Under != "" {
			return nil, nil, fmt.Errorf("permissions: %s: permissions.deny: %q: a directory rule can only allow", path, r)
		}
	}
	return deny, warnings, nil
}

// LoadOptions is what Load needs.
type LoadOptions struct {
	// Config is the user's permissions settings (settings.json).
	Config Config
	// Mode is the mode given on the command line (--permission-mode); it wins over Config.Mode.
	// Empty means none was given.
	Mode string
	// Project is the project directory, whose .larp/settings.json may add deny rules.
	Project string
	// Auto decides calls in auto mode (CORE-102); nil asks instead. With a decider and no mode given,
	// on the command line or in settings.json, the mode starts as auto (D-116).
	Auto Decider
	// Secrets are more credential files, asked about like ~/.ssh (Options.Secrets).
	Secrets []string
	// Logger receives the warnings about the project's settings; nil discards them.
	Logger *slog.Logger
}

// Load builds the layer for a binary: the user's settings, the mode from the command line, and
// the project's deny rules. The default mode is auto when a classifier is set up and nothing chose a
// mode, else ask.
func Load(o LoadOptions) (*Layer, error) {
	cfg := o.Config
	if o.Mode == "" && cfg.Mode == "" && o.Auto != nil {
		cfg.Mode = ModeAuto // a classifier is set up and nobody chose: let it work (a failing one asks)
	}
	if o.Mode != "" {
		m, err := ParseMode(o.Mode)
		if err != nil {
			return nil, fmt.Errorf("--permission-mode: %w", err)
		}
		cfg.Mode = m
	}
	var projectDeny []string
	if o.Project != "" {
		deny, warnings, err := LoadProject(o.Project)
		if err != nil {
			return nil, err
		}
		projectDeny = deny
		if o.Logger != nil {
			for _, w := range warnings {
				o.Logger.Warn(w)
			}
		}
	}
	return New(Options{Config: cfg, ProjectDeny: projectDeny, Auto: o.Auto, Secrets: o.Secrets, Logger: o.Logger})
}
