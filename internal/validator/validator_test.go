package validator

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pmiddleton/repo-harness/internal/model"
)

func TestValidate_CommandsOnPath(t *testing.T) {
	dir := t.TempDir()

	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
		BuildSystems: []model.BuildSystemInfo{
			{
				Tool: "go",
				Commands: map[string]string{
					"build": "go build ./...",
				},
				Confidence: 0.95,
			},
		},
	}

	// Create dummy scripts so the script check doesn't fail
	scriptsDir := filepath.Join(dir, "scripts")
	os.MkdirAll(scriptsDir, 0o755)
	for _, name := range []string{"agent-test", "agent-lint", "agent-build"} {
		path := filepath.Join(scriptsDir, name)
		os.WriteFile(path, []byte("#!/bin/bash\n"), 0o755)
	}

	result, err := Validate(m)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	// "go" should be on PATH in test environment
	for _, c := range result.CommandChecks {
		if c.Name == "go:build (go build ./...)" && !c.Passed {
			t.Errorf("expected 'go' to be found on PATH")
		}
	}
}

func TestValidate_MissingCommand(t *testing.T) {
	dir := t.TempDir()

	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
		BuildSystems: []model.BuildSystemInfo{
			{
				Tool: "fake",
				Commands: map[string]string{
					"build": "nonexistent-tool-xyz build",
				},
				Confidence: 0.5,
			},
		},
	}

	result, err := Validate(m)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	found := false
	for _, c := range result.CommandChecks {
		if c.Name == "fake:build (nonexistent-tool-xyz build)" {
			found = true
			if c.Passed {
				t.Error("expected nonexistent command to fail validation")
			}
		}
	}
	if !found {
		t.Error("expected to find command check for nonexistent tool")
	}
}

func TestValidate_SecretDetection(t *testing.T) {
	dir := t.TempDir()

	// Write AGENTS.md with a fake secret
	os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(`# Test
api_key = "super_secret_key_12345678"
`), 0o644)

	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
	}

	result, err := Validate(m)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	for _, c := range result.SecretChecks {
		if !c.Passed {
			return // Good, secret was detected
		}
	}
	t.Error("expected secret to be detected in AGENTS.md")
}

func TestValidate_CleanFile(t *testing.T) {
	dir := t.TempDir()

	os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("# Clean file\nNo secrets here.\n"), 0o644)

	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
	}

	result, err := Validate(m)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	for _, c := range result.SecretChecks {
		if !c.Passed {
			t.Errorf("false positive secret detection: %s", c.Message)
		}
	}
}

func TestValidate_ReferenceChecks(t *testing.T) {
	dir := t.TempDir()

	// Create a file that AGENTS.md will reference
	os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755)
	os.WriteFile(filepath.Join(dir, ".github", "workflows", "ci.yml"), []byte("test"), 0o644)

	// Write AGENTS.md with both valid and invalid references
	os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(`# Test
- [CI config](.github/workflows/ci.yml)
- [Missing file](nonexistent/file.txt)
- [External](https://example.com)
`), 0o644)

	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
	}

	result, err := Validate(m)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	if len(result.ReferenceChecks) != 2 { // should skip external URL
		t.Fatalf("expected 2 reference checks (excluding URL), got %d", len(result.ReferenceChecks))
	}

	passed := 0
	failed := 0
	for _, c := range result.ReferenceChecks {
		if c.Passed {
			passed++
		} else {
			failed++
		}
	}
	if passed != 1 || failed != 1 {
		t.Errorf("expected 1 passed and 1 failed reference check, got %d passed %d failed", passed, failed)
	}
}

func TestValidate_ScriptExecutability(t *testing.T) {
	dir := t.TempDir()

	scriptsDir := filepath.Join(dir, "scripts")
	os.MkdirAll(scriptsDir, 0o755)

	// Create one executable and one non-executable script
	os.WriteFile(filepath.Join(scriptsDir, "agent-test"), []byte("#!/bin/bash\n"), 0o755)
	os.WriteFile(filepath.Join(scriptsDir, "agent-lint"), []byte("#!/bin/bash\n"), 0o644) // not executable
	// agent-build missing entirely

	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
	}

	result, err := Validate(m)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	scriptChecks := map[string]bool{}
	for _, c := range result.CommandChecks {
		if c.Name == "scripts/agent-test" {
			scriptChecks["test"] = c.Passed
		}
		if c.Name == "scripts/agent-lint" {
			scriptChecks["lint"] = c.Passed
		}
		if c.Name == "scripts/agent-build" {
			scriptChecks["build"] = c.Passed
		}
	}

	if !scriptChecks["test"] {
		t.Error("agent-test should pass (executable)")
	}
	if scriptChecks["lint"] {
		t.Error("agent-lint should fail (not executable)")
	}
	if scriptChecks["build"] {
		t.Error("agent-build should fail (missing)")
	}
}
