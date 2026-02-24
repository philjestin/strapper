package remediation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pmiddleton/repo-harness/internal/model"
)

func TestCollectDeficiencies(t *testing.T) {
	scoreResult := &model.ScoreResult{
		Total:    45,
		MaxScore: 100,
		Dimensions: []model.DimensionScore{
			{Name: "Command coverage", Score: 12, MaxScore: 25, Details: []string{"missing in root: lint", "missing in root: format"}},
			{Name: "Script coverage", Score: 7, MaxScore: 15, Details: []string{"agent-lint: stub", "agent-build: missing"}},
			{Name: "Reference quality", Score: 10, MaxScore: 15, Details: []string{"not referenced: .eslintrc.json"}},
			{Name: "Freshness", Score: 16, MaxScore: 20, Details: []string{"added package: new-pkg"}},
			{Name: "Constraint enforcement", Score: 5, MaxScore: 10, Details: []string{"unenforced: prettier"}},
			{Name: "Monorepo coverage", Score: 5, MaxScore: 10, Details: []string{"missing AGENTS.md: web-app"}},
			{Name: "Ambiguity resolution", Score: 0, MaxScore: 5, Details: []string{"unresolved: Multiple test frameworks detected"}},
		},
	}

	defs := collectDeficiencies(scoreResult)

	// Should skip Freshness and Constraint enforcement
	for _, d := range defs {
		if d.Dimension == "Freshness" || d.Dimension == "Constraint enforcement" {
			t.Errorf("should skip non-remediable dimension %q", d.Dimension)
		}
	}

	// Should include deficiencies from other dimensions
	expectedDimensions := map[string]bool{
		"Command coverage":   false,
		"Script coverage":    false,
		"Reference quality":  false,
		"Monorepo coverage":  false,
		"Ambiguity resolution": false,
	}
	for _, d := range defs {
		expectedDimensions[d.Dimension] = true
	}
	for dim, found := range expectedDimensions {
		if !found {
			t.Errorf("expected deficiency from dimension %q", dim)
		}
	}

	// Verify count: 2 + 2 + 1 + 1 + 1 = 7 (excluding Freshness and Constraint enforcement)
	if len(defs) != 7 {
		t.Errorf("expected 7 deficiencies, got %d", len(defs))
	}
}

func TestCollectDeficiencies_FullScore(t *testing.T) {
	scoreResult := &model.ScoreResult{
		Total:    100,
		MaxScore: 100,
		Dimensions: []model.DimensionScore{
			{Name: "Command coverage", Score: 25, MaxScore: 25},
			{Name: "Script coverage", Score: 15, MaxScore: 15},
			{Name: "Reference quality", Score: 15, MaxScore: 15},
			{Name: "Freshness", Score: 20, MaxScore: 20},
			{Name: "Constraint enforcement", Score: 10, MaxScore: 10},
			{Name: "Monorepo coverage", Score: 10, MaxScore: 10},
			{Name: "Ambiguity resolution", Score: 5, MaxScore: 5},
		},
	}

	defs := collectDeficiencies(scoreResult)
	if len(defs) != 0 {
		t.Errorf("expected 0 deficiencies for perfect score, got %d", len(defs))
	}
}

func TestApplyScriptFixes(t *testing.T) {
	root := t.TempDir()
	scriptsDir := filepath.Join(root, "scripts")
	os.MkdirAll(scriptsDir, 0o755)

	// Write a stub script
	stubContent := `#!/usr/bin/env bash
echo 'No test command configured. Update this script or AGENTS.md.' && exit 1
`
	os.WriteFile(filepath.Join(scriptsDir, "agent-test"), []byte(stubContent), 0o755)

	input, _ := json.Marshal(map[string]any{
		"scripts": []map[string]string{
			{"name": "agent-test", "command": "npm test"},
		},
	})

	fixes, err := applyScriptFixes(root, json.RawMessage(input))
	if err != nil {
		t.Fatalf("applyScriptFixes: %v", err)
	}

	if len(fixes) != 1 {
		t.Fatalf("expected 1 fix, got %d", len(fixes))
	}

	// Verify the script was rewritten
	data, err := os.ReadFile(filepath.Join(scriptsDir, "agent-test"))
	if err != nil {
		t.Fatalf("reading script: %v", err)
	}

	content := string(data)
	if strings.Contains(content, "No test command configured") {
		t.Error("script should no longer be a stub")
	}
	if !strings.Contains(content, "npm test") {
		t.Error("script should contain the new command")
	}
	if !strings.Contains(content, "exec npm test") {
		t.Error("script should use exec for the command")
	}
}

func TestApplyReferenceFixes(t *testing.T) {
	root := t.TempDir()

	// Write a minimal AGENTS.md with Sources of Truth section
	agentsContent := `# AGENTS.md

## Repository Overview

This is a test repo.

## Sources of Truth

These files are the authoritative source for their respective concerns:

- **CI configuration**: [` + "`" + `.github/workflows/ci.yml` + "`" + `](.github/workflows/ci.yml)

## Scoped Documentation

Sub-packages may have their own AGENTS.md.
`
	os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(agentsContent), 0o644)

	input, _ := json.Marshal(map[string]any{
		"references": []map[string]string{
			{"config_file": ".eslintrc.json", "description": "ESLint configuration"},
			{"config_file": "tsconfig.json", "description": "TypeScript configuration"},
		},
	})

	fixes, err := applyReferenceFixes(root, json.RawMessage(input))
	if err != nil {
		t.Fatalf("applyReferenceFixes: %v", err)
	}

	if len(fixes) != 1 {
		t.Fatalf("expected 1 fix, got %d", len(fixes))
	}

	data, err := os.ReadFile(filepath.Join(root, "AGENTS.md"))
	if err != nil {
		t.Fatalf("reading AGENTS.md: %v", err)
	}

	content := string(data)
	if !strings.Contains(content, ".eslintrc.json") {
		t.Error("AGENTS.md should contain .eslintrc.json reference")
	}
	if !strings.Contains(content, "tsconfig.json") {
		t.Error("AGENTS.md should contain tsconfig.json reference")
	}
	if !strings.Contains(content, "ESLint configuration") {
		t.Error("AGENTS.md should contain the description")
	}
}

func TestApplyAmbiguityFixes(t *testing.T) {
	root := t.TempDir()
	harnessDir := filepath.Join(root, ".repo-harness")
	os.MkdirAll(harnessDir, 0o755)

	// Write existing interview answers
	existing := model.InterviewAnswers{
		Answers: map[string]string{
			"existing_key": "existing_value",
		},
	}
	data, _ := json.MarshalIndent(existing, "", "  ")
	os.WriteFile(filepath.Join(harnessDir, "interview_answers.json"), data, 0o644)

	input, _ := json.Marshal(map[string]any{
		"answers": []map[string]string{
			{"key": "test_framework:Multiple test fra", "answer": "Use jest for unit tests, playwright for e2e"},
		},
	})

	fixes, err := applyAmbiguityFixes(root, json.RawMessage(input))
	if err != nil {
		t.Fatalf("applyAmbiguityFixes: %v", err)
	}

	if len(fixes) != 1 {
		t.Fatalf("expected 1 fix, got %d", len(fixes))
	}

	// Read back and verify merge
	answersData, err := os.ReadFile(filepath.Join(harnessDir, "interview_answers.json"))
	if err != nil {
		t.Fatalf("reading answers: %v", err)
	}

	var merged model.InterviewAnswers
	json.Unmarshal(answersData, &merged)

	if merged.Answers["existing_key"] != "existing_value" {
		t.Error("existing answer should be preserved")
	}
	if merged.Answers["test_framework:Multiple test fra"] != "Use jest for unit tests, playwright for e2e" {
		t.Error("new answer should be merged in")
	}
}

func TestApplyMonorepoFixes(t *testing.T) {
	root := t.TempDir()

	// Create the package directory
	pkgDir := filepath.Join(root, "packages", "web-app")
	os.MkdirAll(pkgDir, 0o755)

	input, _ := json.Marshal(map[string]any{
		"docs": []map[string]string{
			{
				"package_name": "web-app",
				"package_path": "packages/web-app",
				"content":      "# AGENTS.md — web-app\n\n**Type**: app\n**Language**: TypeScript\n\n## Commands\n\n| Action | Command |\n|--------|---------|\n| build | `npm run build` |\n| test | `npm test` |\n",
			},
		},
	})

	fixes, err := applyMonorepoFixes(root, json.RawMessage(input))
	if err != nil {
		t.Fatalf("applyMonorepoFixes: %v", err)
	}

	if len(fixes) != 1 {
		t.Fatalf("expected 1 fix, got %d", len(fixes))
	}

	// Verify file was created
	agentsPath := filepath.Join(pkgDir, "AGENTS.md")
	data, err := os.ReadFile(agentsPath)
	if err != nil {
		t.Fatalf("reading scoped AGENTS.md: %v", err)
	}

	content := string(data)
	if !strings.Contains(content, "web-app") {
		t.Error("scoped AGENTS.md should contain package name")
	}
	if !strings.Contains(content, "npm run build") {
		t.Error("scoped AGENTS.md should contain build command")
	}

	// Running again should not overwrite
	fixes2, err := applyMonorepoFixes(root, json.RawMessage(input))
	if err != nil {
		t.Fatalf("second applyMonorepoFixes: %v", err)
	}
	if len(fixes2) != 0 {
		t.Errorf("should not create fix for existing file, got %d", len(fixes2))
	}
}

func TestApplyCommandFixes(t *testing.T) {
	root := t.TempDir()
	scriptsDir := filepath.Join(root, "scripts")
	os.MkdirAll(scriptsDir, 0o755)

	// Write a stub script
	stubContent := `#!/usr/bin/env bash
echo 'No Run linter command configured. Update this script or AGENTS.md.' && exit 1
`
	os.WriteFile(filepath.Join(scriptsDir, "agent-lint"), []byte(stubContent), 0o755)

	input, _ := json.Marshal(map[string]any{
		"entries": []map[string]string{
			{"scope": "root", "action": "lint", "command": "eslint ."},
		},
	})

	fixes, err := applyCommandFixes(root, json.RawMessage(input))
	if err != nil {
		t.Fatalf("applyCommandFixes: %v", err)
	}

	// Should have 2 fixes: one for script update, one for command identification
	if len(fixes) < 1 {
		t.Fatalf("expected at least 1 fix, got %d", len(fixes))
	}

	// Verify the script was updated
	data, err := os.ReadFile(filepath.Join(scriptsDir, "agent-lint"))
	if err != nil {
		t.Fatalf("reading script: %v", err)
	}

	content := string(data)
	if strings.Contains(content, "No ") {
		t.Error("script should no longer be a stub")
	}
	if !strings.Contains(content, "eslint .") {
		t.Error("script should contain the new lint command")
	}
}
