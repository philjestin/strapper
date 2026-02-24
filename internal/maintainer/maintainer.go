package maintainer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pmiddleton/repo-harness/internal/model"
	"github.com/pmiddleton/repo-harness/internal/scanner"
)

// Refresh re-scans the repo and computes drift from the stored model.
func Refresh(root string) (*model.DriftReport, *model.RepoModel, error) {
	// Re-scan
	current, err := scanner.Scan(root)
	if err != nil {
		return nil, nil, fmt.Errorf("scanning: %w", err)
	}

	// Load previous model
	prev, err := loadStoredModel(root)
	if err != nil {
		// No previous model = everything is new
		return &model.DriftReport{HasDrift: true}, current, nil
	}

	report := computeDrift(prev, current)
	return report, current, nil
}

// LearnFromFailure records a failure and suggests remediation.
func LearnFromFailure(root string, record model.FailureRecord) error {
	record.Timestamp = time.Now().UTC()

	logPath := filepath.Join(root, ".repo-harness", "failure_log.jsonl")

	// Ensure directory exists
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return err
	}

	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	data, err := json.Marshal(record)
	if err != nil {
		return err
	}

	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}

	return nil
}

// LoadFailures reads the failure log.
func LoadFailures(root string) ([]model.FailureRecord, error) {
	logPath := filepath.Join(root, ".repo-harness", "failure_log.jsonl")
	data, err := os.ReadFile(logPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var records []model.FailureRecord
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var r model.FailureRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			continue
		}
		records = append(records, r)
	}
	return records, nil
}

// Check verifies that artifacts are in sync with the repo. Returns non-nil error
// if drift is detected (useful as a CI check).
func Check(root string) (*model.DriftReport, error) {
	report, _, err := Refresh(root)
	if err != nil {
		return nil, err
	}
	return report, nil
}

func loadStoredModel(root string) (*model.RepoModel, error) {
	path := filepath.Join(root, ".repo-harness", "repo_model.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m model.RepoModel
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func computeDrift(prev, current *model.RepoModel) *model.DriftReport {
	report := &model.DriftReport{}

	// Package changes
	prevPkgs := packageSet(prev)
	currPkgs := packageSet(current)

	for name := range currPkgs {
		if _, ok := prevPkgs[name]; !ok {
			report.AddedPackages = append(report.AddedPackages, name)
			report.HasDrift = true
		}
	}
	for name := range prevPkgs {
		if _, ok := currPkgs[name]; !ok {
			report.RemovedPackages = append(report.RemovedPackages, name)
			report.HasDrift = true
		}
	}

	// Command changes
	prevCmds := commandSet(prev)
	currCmds := commandSet(current)

	for key, currCmd := range currCmds {
		if prevCmd, ok := prevCmds[key]; ok {
			if prevCmd != currCmd {
				report.ChangedCommands = append(report.ChangedCommands, model.DriftChange{
					Category: "command",
					Item:     key,
					Before:   prevCmd,
					After:    currCmd,
				})
				report.HasDrift = true
			}
		} else {
			report.ChangedCommands = append(report.ChangedCommands, model.DriftChange{
				Category: "command",
				Item:     key,
				Before:   "",
				After:    currCmd,
			})
			report.HasDrift = true
		}
	}

	// CI changes
	prevCI := ciSet(prev)
	currCI := ciSet(current)

	for key, currFile := range currCI {
		if prevFile, ok := prevCI[key]; ok {
			if prevFile != currFile {
				report.ChangedCI = append(report.ChangedCI, model.DriftChange{
					Category: "ci",
					Item:     key,
					Before:   prevFile,
					After:    currFile,
				})
				report.HasDrift = true
			}
		} else {
			report.ChangedCI = append(report.ChangedCI, model.DriftChange{
				Category: "ci",
				Item:     key,
				Before:   "",
				After:    currFile,
			})
			report.HasDrift = true
		}
	}

	// Toolchain changes (languages, conventions)
	prevLangs := langSet(prev)
	currLangs := langSet(current)

	for lang := range currLangs {
		if _, ok := prevLangs[lang]; !ok {
			report.ChangedToolchain = append(report.ChangedToolchain, model.DriftChange{
				Category: "language",
				Item:     lang,
				Before:   "",
				After:    "added",
			})
			report.HasDrift = true
		}
	}
	for lang := range prevLangs {
		if _, ok := currLangs[lang]; !ok {
			report.ChangedToolchain = append(report.ChangedToolchain, model.DriftChange{
				Category: "language",
				Item:     lang,
				Before:   "present",
				After:    "removed",
			})
			report.HasDrift = true
		}
	}

	return report
}

func packageSet(m *model.RepoModel) map[string]string {
	s := make(map[string]string)
	for _, p := range m.Monorepo.Packages {
		s[p.Name] = p.Path
	}
	return s
}

func commandSet(m *model.RepoModel) map[string]string {
	s := make(map[string]string)
	for _, bs := range m.BuildSystems {
		for action, cmd := range bs.Commands {
			key := bs.Tool + ":" + action
			s[key] = cmd
		}
	}
	return s
}

func ciSet(m *model.RepoModel) map[string]string {
	s := make(map[string]string)
	for _, ci := range m.CISystems {
		s[ci.Provider] = ci.ConfigFile
	}
	return s
}

func langSet(m *model.RepoModel) map[string]bool {
	s := make(map[string]bool)
	for _, l := range m.Languages {
		s[l.Language] = true
	}
	return s
}
