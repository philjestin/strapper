package scorer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pmiddleton/repo-harness/internal/model"
)

func TestScoreCommandCoverage_Full(t *testing.T) {
	m := &model.RepoModel{
		Root: t.TempDir(),
		BuildSystems: []model.BuildSystemInfo{
			{
				Tool: "go",
				Commands: map[string]string{
					"build":  "go build ./...",
					"test":   "go test ./...",
					"lint":   "golangci-lint run",
					"format": "gofmt -w .",
				},
			},
		},
	}
	d := scoreCommandCoverage(m)
	if d.Score != 25 {
		t.Errorf("expected 25, got %d (details: %v)", d.Score, d.Details)
	}
}

func TestScoreCommandCoverage_Partial(t *testing.T) {
	m := &model.RepoModel{
		Root: t.TempDir(),
		BuildSystems: []model.BuildSystemInfo{
			{
				Tool: "go",
				Commands: map[string]string{
					"build": "go build ./...",
					"test":  "go test ./...",
				},
			},
		},
	}
	d := scoreCommandCoverage(m)
	// 2 out of 4 expected = 25 * 2 / 4 = 12
	if d.Score != 12 {
		t.Errorf("expected 12, got %d (details: %v)", d.Score, d.Details)
	}
	if len(d.Details) != 2 {
		t.Errorf("expected 2 missing details, got %d", len(d.Details))
	}
}

func TestScoreCommandCoverage_Monorepo(t *testing.T) {
	root := t.TempDir()

	// Create package with package.json
	pkgDir := filepath.Join(root, "packages", "web")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	pkgJSON := map[string]any{
		"scripts": map[string]string{
			"build":  "tsc",
			"test":   "vitest",
			"lint":   "eslint .",
			"format": "prettier --write .",
		},
	}
	data, _ := json.Marshal(pkgJSON)
	os.WriteFile(filepath.Join(pkgDir, "package.json"), data, 0o644)

	m := &model.RepoModel{
		Root: root,
		BuildSystems: []model.BuildSystemInfo{
			{
				Tool: "npm",
				Commands: map[string]string{
					"build":  "npm run build",
					"test":   "npm test",
					"lint":   "npm run lint",
					"format": "npm run format",
				},
			},
		},
		Monorepo: model.MonorepoInfo{
			Tool: "npm",
			Packages: []model.PackageInfo{
				{Name: "web", Path: "packages/web"},
			},
		},
	}
	d := scoreCommandCoverage(m)
	// 2 scopes * 4 actions = 8 total, all present = 25
	if d.Score != 25 {
		t.Errorf("expected 25, got %d (details: %v)", d.Score, d.Details)
	}
}

func TestScoreScriptCoverage_Functional(t *testing.T) {
	root := t.TempDir()
	scriptsDir := filepath.Join(root, "scripts")
	os.MkdirAll(scriptsDir, 0o755)

	for _, name := range []string{"agent-test", "agent-lint", "agent-build"} {
		content := "#!/usr/bin/env bash\nset -euo pipefail\nexec go test ./...\n"
		os.WriteFile(filepath.Join(scriptsDir, name), []byte(content), 0o755)
	}

	m := &model.RepoModel{Root: root}
	d := scoreScriptCoverage(m)
	if d.Score != 15 {
		t.Errorf("expected 15, got %d (details: %v)", d.Score, d.Details)
	}
}

func TestScoreScriptCoverage_Stub(t *testing.T) {
	root := t.TempDir()
	scriptsDir := filepath.Join(root, "scripts")
	os.MkdirAll(scriptsDir, 0o755)

	// Two functional, one stub
	os.WriteFile(filepath.Join(scriptsDir, "agent-test"), []byte("#!/bin/bash\nexec go test ./...\n"), 0o755)
	os.WriteFile(filepath.Join(scriptsDir, "agent-build"), []byte("#!/bin/bash\nexec go build ./...\n"), 0o755)
	os.WriteFile(filepath.Join(scriptsDir, "agent-lint"),
		[]byte("#!/bin/bash\necho 'No Run linter command configured. Update this script or AGENTS.md.' && exit 1\n"), 0o755)

	m := &model.RepoModel{Root: root}
	d := scoreScriptCoverage(m)
	// 2 * 5 + 0.5 * 5 = 12.5, int = 12
	if d.Score != 12 {
		t.Errorf("expected 12, got %d (details: %v)", d.Score, d.Details)
	}
}

func TestScoreScriptCoverage_Missing(t *testing.T) {
	root := t.TempDir()
	m := &model.RepoModel{Root: root}
	d := scoreScriptCoverage(m)
	if d.Score != 0 {
		t.Errorf("expected 0, got %d", d.Score)
	}
	if len(d.Details) != 3 {
		t.Errorf("expected 3 missing details, got %d", len(d.Details))
	}
}

func TestScoreReferenceQuality_AllReferenced(t *testing.T) {
	root := t.TempDir()
	m := &model.RepoModel{
		Root: root,
		CISystems: []model.CIInfo{
			{Provider: "github_actions", ConfigFile: ".github/workflows/ci.yml"},
		},
		Conventions: []model.ConventionInfo{
			{Type: "linter", Tool: "eslint", ConfigFile: ".eslintrc.json"},
		},
	}

	agentsMD := "# AGENTS.md\n\n" +
		"CI: [`.github/workflows/ci.yml`](.github/workflows/ci.yml)\n" +
		"Linter: `.eslintrc.json`\n"
	os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(agentsMD), 0o644)

	d := scoreReferenceQuality(m)
	if d.Score != 15 {
		t.Errorf("expected 15, got %d (details: %v)", d.Score, d.Details)
	}
}

func TestScoreReferenceQuality_NoneReferenced(t *testing.T) {
	root := t.TempDir()
	m := &model.RepoModel{
		Root: root,
		CISystems: []model.CIInfo{
			{Provider: "github_actions", ConfigFile: ".github/workflows/ci.yml"},
		},
		Conventions: []model.ConventionInfo{
			{Type: "linter", Tool: "eslint", ConfigFile: ".eslintrc.json"},
		},
	}

	os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# AGENTS.md\n\nNothing here.\n"), 0o644)

	d := scoreReferenceQuality(m)
	if d.Score != 0 {
		t.Errorf("expected 0, got %d", d.Score)
	}
}

func TestScoreReferenceQuality_NoConfigs(t *testing.T) {
	root := t.TempDir()
	m := &model.RepoModel{Root: root}
	d := scoreReferenceQuality(m)
	if d.Score != 15 {
		t.Errorf("expected 15 (no configs), got %d", d.Score)
	}
}

func TestScoreFreshness_NoDrift(t *testing.T) {
	report := &model.DriftReport{HasDrift: false}
	d := scoreFreshness(report)
	if d.Score != 20 {
		t.Errorf("expected 20, got %d", d.Score)
	}
}

func TestScoreFreshness_WithDrift(t *testing.T) {
	report := &model.DriftReport{
		HasDrift:      true,
		AddedPackages: []string{"new-pkg"},
		ChangedCommands: []model.DriftChange{
			{Item: "npm:build", Before: "tsc", After: "esbuild"},
			{Item: "npm:test", Before: "jest", After: "vitest"},
		},
	}
	d := scoreFreshness(report)
	// 3 items * 4 = 12 penalty, 20 - 12 = 8
	if d.Score != 8 {
		t.Errorf("expected 8, got %d", d.Score)
	}
}

func TestScoreConstraintEnforcement_AllEnforced(t *testing.T) {
	v := &model.ValidationResult{
		ConstraintChecks: []model.Check{
			{Name: "eslint (linter)", Passed: true},
			{Name: "prettier (formatter)", Passed: true},
		},
	}
	d := scoreConstraintEnforcement(v)
	if d.Score != 10 {
		t.Errorf("expected 10, got %d", d.Score)
	}
}

func TestScoreConstraintEnforcement_None(t *testing.T) {
	v := &model.ValidationResult{
		ConstraintChecks: []model.Check{
			{Name: "gofmt (formatter)", Passed: false, Message: "not enforced"},
			{Name: "golangci-lint (linter)", Passed: false, Message: "not enforced"},
		},
	}
	d := scoreConstraintEnforcement(v)
	if d.Score != 0 {
		t.Errorf("expected 0, got %d", d.Score)
	}
}

func TestScoreMonorepoCoverage_NotMonorepo(t *testing.T) {
	m := &model.RepoModel{Root: t.TempDir()}
	d := scoreMonorepoCoverage(m)
	if d.Score != 10 {
		t.Errorf("expected 10, got %d", d.Score)
	}
}

func TestScoreMonorepoCoverage_PartialDocs(t *testing.T) {
	root := t.TempDir()

	// Create two packages, only one with AGENTS.md
	pkg1Dir := filepath.Join(root, "packages", "web")
	pkg2Dir := filepath.Join(root, "packages", "api")
	os.MkdirAll(pkg1Dir, 0o755)
	os.MkdirAll(pkg2Dir, 0o755)
	os.WriteFile(filepath.Join(pkg1Dir, "AGENTS.md"), []byte("# AGENTS.md\n"), 0o644)

	m := &model.RepoModel{
		Root: root,
		Monorepo: model.MonorepoInfo{
			Tool: "pnpm",
			Packages: []model.PackageInfo{
				{Name: "web", Path: "packages/web"},
				{Name: "api", Path: "packages/api"},
			},
		},
	}
	d := scoreMonorepoCoverage(m)
	// 1/2 = 5
	if d.Score != 5 {
		t.Errorf("expected 5, got %d (details: %v)", d.Score, d.Details)
	}
}

func TestScoreAmbiguityResolution_None(t *testing.T) {
	m := &model.RepoModel{Root: t.TempDir()}
	d := scoreAmbiguityResolution(m, nil)
	if d.Score != 5 {
		t.Errorf("expected 5 (no ambiguities), got %d", d.Score)
	}
}

func TestScoreAmbiguityResolution_Unresolved(t *testing.T) {
	m := &model.RepoModel{
		Root: t.TempDir(),
		Ambiguities: []model.Ambiguity{
			{Category: "test_framework", Description: "Multiple JS test frameworks detected in project"},
		},
	}
	d := scoreAmbiguityResolution(m, nil)
	if d.Score != 0 {
		t.Errorf("expected 0, got %d", d.Score)
	}
}

func TestScoreAmbiguityResolution_Resolved(t *testing.T) {
	m := &model.RepoModel{
		Root: t.TempDir(),
		Ambiguities: []model.Ambiguity{
			{Category: "test_framework", Description: "Multiple JS test frameworks detected in project"},
		},
	}
	answers := &model.InterviewAnswers{
		Answers: map[string]string{
			"test_framework:Multiple JS test frameworks de": "vitest",
		},
	}
	d := scoreAmbiguityResolution(m, answers)
	if d.Score != 5 {
		t.Errorf("expected 5, got %d (details: %v)", d.Score, d.Details)
	}
}
