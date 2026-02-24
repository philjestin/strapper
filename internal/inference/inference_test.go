package inference

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pmiddleton/repo-harness/internal/model"
)

func TestSelectFiles_GoProject(t *testing.T) {
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/test\n\ngo 1.21\n")
	writeFile(t, filepath.Join(dir, "main.go"), "package main\n\nfunc main() {}\n")
	writeFile(t, filepath.Join(dir, "README.md"), "# Test Project\n\nA test project.\n")
	writeFile(t, filepath.Join(dir, "Makefile"), "build:\n\tgo build ./...\n\ntest:\n\tgo test ./...\n")

	m := &model.RepoModel{
		Root: dir,
		Languages: []model.LanguageInfo{
			{Language: "go", ConfigFiles: []string{"go.mod"}},
		},
		Entrypoints: []model.EntrypointInfo{
			{Name: "test", Type: "app", Path: "."},
		},
	}

	files := SelectFiles(dir, m)

	if len(files) == 0 {
		t.Fatal("expected at least one file selected")
	}

	// README should be first (highest priority)
	hasReadme := false
	hasGoMod := false
	for _, f := range files {
		if f.RelPath == "README.md" {
			hasReadme = true
		}
		if f.RelPath == "go.mod" {
			hasGoMod = true
		}
	}
	if !hasReadme {
		t.Error("expected README.md to be selected")
	}
	if !hasGoMod {
		t.Error("expected go.mod to be selected")
	}
}

func TestSelectFiles_RespectsTokenBudget(t *testing.T) {
	dir := t.TempDir()

	// Create a large file that exceeds per-file limit
	largeContent := strings.Repeat("x", maxFileBytes+1000)
	writeFile(t, filepath.Join(dir, "README.md"), largeContent)

	m := &model.RepoModel{Root: dir}
	files := SelectFiles(dir, m)

	if len(files) == 0 {
		t.Fatal("expected at least one file")
	}
	if len(files[0].Content) > maxFileBytes+50 { // +50 for truncation message
		t.Errorf("file content should be truncated, got %d bytes", len(files[0].Content))
	}
	if !strings.Contains(files[0].Content, "truncated") {
		t.Error("expected truncation marker in content")
	}
}

func TestSelectFiles_SkipsBinaryFiles(t *testing.T) {
	dir := t.TempDir()

	// Write a binary file
	writeFile(t, filepath.Join(dir, "README.md"), "hello\x00world")

	m := &model.RepoModel{Root: dir}
	files := SelectFiles(dir, m)

	for _, f := range files {
		if f.RelPath == "README.md" {
			t.Error("binary file should not be selected")
		}
	}
}

func TestSelectFiles_MonorepoPackages(t *testing.T) {
	dir := t.TempDir()

	writeFile(t, filepath.Join(dir, "package.json"), `{"name": "root"}`)
	os.MkdirAll(filepath.Join(dir, "packages", "api", "src"), 0o755)
	writeFile(t, filepath.Join(dir, "packages", "api", "src", "index.ts"), "export const api = true;")

	m := &model.RepoModel{
		Root: dir,
		Monorepo: model.MonorepoInfo{
			Packages: []model.PackageInfo{
				{Name: "api", Path: "packages/api"},
			},
		},
	}

	files := SelectFiles(dir, m)

	hasApiIndex := false
	for _, f := range files {
		if strings.Contains(f.RelPath, "api") && strings.Contains(f.RelPath, "index.ts") {
			hasApiIndex = true
		}
	}
	if !hasApiIndex {
		t.Error("expected api package index.ts to be selected")
	}
}

func TestSelectFiles_CIConfig(t *testing.T) {
	dir := t.TempDir()

	os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755)
	writeFile(t, filepath.Join(dir, ".github", "workflows", "ci.yml"), "name: CI\non: push\njobs:\n  test:\n    runs-on: ubuntu-latest\n")

	m := &model.RepoModel{
		Root: dir,
		CISystems: []model.CIInfo{
			{Provider: "github_actions", ConfigFile: ".github/workflows/ci.yml"},
		},
	}

	files := SelectFiles(dir, m)

	hasCI := false
	for _, f := range files {
		if strings.Contains(f.RelPath, "ci.yml") {
			hasCI = true
		}
	}
	if !hasCI {
		t.Error("expected CI config to be selected")
	}
}

func TestBuildPrompt(t *testing.T) {
	m := &model.RepoModel{
		Root:      "/test",
		ScannedAt: time.Now().UTC(),
		Languages: []model.LanguageInfo{
			{Language: "go", Version: "1.21"},
		},
		BuildSystems: []model.BuildSystemInfo{
			{Tool: "go", Commands: map[string]string{"build": "go build ./..."}, Confidence: 0.95},
		},
	}

	files := []SelectedFile{
		{RelPath: "go.mod", Content: "module test\n\ngo 1.21\n"},
	}

	prompt := buildPrompt(m, files)

	if !strings.Contains(prompt, "Repository Analysis Request") {
		t.Error("prompt should contain analysis request header")
	}
	if !strings.Contains(prompt, "go.mod") {
		t.Error("prompt should contain file reference")
	}
	if !strings.Contains(prompt, "report_architecture") {
		t.Error("prompt should mention required tools")
	}
}

func TestParseResponse_HandlesToolUseBlocks(t *testing.T) {
	// This tests the parsing logic with a simulated response structure.
	// We can't easily construct an anthropic.Message directly,
	// so we test that our result types serialize/deserialize correctly.
	result := &Result{
		ArchitectureSummary: "A Go CLI tool for scanning repositories.",
		CommandMatrix: []CommandEntry{
			{Scope: "root", Build: "go build ./...", Test: "go test ./..."},
		},
		Risks: []Risk{
			{Category: "test", Description: "No CI configured", Severity: "medium"},
		},
		Constraints: []InferredConstraint{
			{Rule: "Use gofmt", Rationale: "Go convention", Enforceable: true, Enforcement: "gofmt -l ."},
		},
	}

	// Test serialization round-trip
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	var parsed Result
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}

	if parsed.ArchitectureSummary != result.ArchitectureSummary {
		t.Error("architecture summary mismatch")
	}
	if len(parsed.CommandMatrix) != 1 {
		t.Error("command matrix mismatch")
	}
	if len(parsed.Risks) != 1 {
		t.Error("risks mismatch")
	}
	if len(parsed.Constraints) != 1 {
		t.Error("constraints mismatch")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
