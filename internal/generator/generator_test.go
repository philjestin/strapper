package generator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pmiddleton/repo-harness/internal/model"
)

func TestGenerate_MinimalGoProject(t *testing.T) {
	dir := t.TempDir()
	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
		Languages: []model.LanguageInfo{
			{Language: "go", Version: "1.21", ConfigFiles: []string{"go.mod"}},
		},
		BuildSystems: []model.BuildSystemInfo{
			{
				Tool:       "go",
				ConfigFile: "go.mod",
				Commands:   map[string]string{"build": "go build ./...", "test": "go test ./...", "format": "gofmt -w ."},
				Confidence: 0.95,
			},
		},
		Conventions: []model.ConventionInfo{
			{Type: "formatter", Tool: "gofmt"},
		},
	}

	answers := &model.InterviewAnswers{
		Answers:   map[string]string{},
		Timestamp: time.Now().UTC(),
	}

	result, err := Generate(m, answers, nil)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// Check AGENTS.md created
	agentsMD := filepath.Join(dir, "AGENTS.md")
	if _, err := os.Stat(agentsMD); err != nil {
		t.Error("AGENTS.md not created")
	}

	// Read and verify content
	data, _ := os.ReadFile(agentsMD)
	content := string(data)
	if !strings.Contains(content, "go build") {
		t.Error("AGENTS.md should contain build command")
	}
	if !strings.Contains(content, "go test") {
		t.Error("AGENTS.md should contain test command")
	}
	if !strings.Contains(content, "gofmt") {
		t.Error("AGENTS.md should mention gofmt")
	}

	// Check scripts created and executable
	for _, script := range []string{"agent-test", "agent-lint", "agent-build"} {
		path := filepath.Join(dir, "scripts", script)
		info, err := os.Stat(path)
		if err != nil {
			t.Errorf("script %s not created: %v", script, err)
			continue
		}
		if info.Mode()&0o111 == 0 {
			t.Errorf("script %s is not executable", script)
		}
	}

	// Check tracking artifacts
	statusPath := filepath.Join(dir, "agent", "feature_status.json")
	if _, err := os.Stat(statusPath); err != nil {
		t.Error("feature_status.json not created")
	}

	progressPath := filepath.Join(dir, "agent", "progress.md")
	if _, err := os.Stat(progressPath); err != nil {
		t.Error("progress.md not created")
	}

	// Check .repo-harness artifacts
	modelPath := filepath.Join(dir, ".repo-harness", "repo_model.json")
	if _, err := os.Stat(modelPath); err != nil {
		t.Error("repo_model.json not created")
	}

	// Verify result
	if len(result.FilesCreated) == 0 {
		t.Error("result should list created files")
	}
}

func TestGenerate_Monorepo(t *testing.T) {
	dir := t.TempDir()

	// Create package directories
	for _, name := range []string{"api", "web", "shared"} {
		os.MkdirAll(filepath.Join(dir, "packages", name), 0o755)
	}

	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
		Monorepo: model.MonorepoInfo{
			Tool:       "pnpm",
			ConfigFile: "pnpm-workspace.yaml",
			Packages: []model.PackageInfo{
				{Name: "api", Path: "packages/api", Type: "service", Language: "typescript"},
				{Name: "web", Path: "packages/web", Type: "app", Language: "typescript"},
				{Name: "shared", Path: "packages/shared", Type: "lib", Language: "typescript"},
			},
		},
		Languages: []model.LanguageInfo{
			{Language: "typescript"},
		},
		BuildSystems: []model.BuildSystemInfo{
			{Tool: "pnpm", Commands: map[string]string{"build": "pnpm run build", "test": "pnpm run test"}, Confidence: 0.8},
		},
	}

	result, err := Generate(m, nil, nil)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// Check root AGENTS.md mentions monorepo
	data, _ := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	content := string(data)
	if !strings.Contains(content, "pnpm monorepo") {
		t.Error("AGENTS.md should mention pnpm monorepo")
	}
	if !strings.Contains(content, "3 packages") {
		t.Error("AGENTS.md should mention package count")
	}

	// Check scoped AGENTS.md created for packages
	scopedCount := 0
	for _, f := range result.FilesCreated {
		if strings.HasSuffix(f, "AGENTS.md") && f != "AGENTS.md" {
			scopedCount++
		}
	}
	if scopedCount != 3 {
		t.Errorf("expected 3 scoped AGENTS.md files, got %d", scopedCount)
	}
}

func TestGenerate_DoesNotOverwriteExistingScopedDocs(t *testing.T) {
	dir := t.TempDir()

	pkgDir := filepath.Join(dir, "packages", "api")
	os.MkdirAll(pkgDir, 0o755)

	// Pre-create a scoped AGENTS.md
	existing := "# Custom AGENTS.md\nDo not overwrite me.\n"
	os.WriteFile(filepath.Join(pkgDir, "AGENTS.md"), []byte(existing), 0o644)

	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
		Monorepo: model.MonorepoInfo{
			Tool: "pnpm",
			Packages: []model.PackageInfo{
				{Name: "api", Path: "packages/api", Type: "service"},
			},
		},
	}

	_, err := Generate(m, nil, nil)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// Verify existing file was NOT overwritten
	data, _ := os.ReadFile(filepath.Join(pkgDir, "AGENTS.md"))
	if string(data) != existing {
		t.Error("existing scoped AGENTS.md was overwritten")
	}
}

func TestGenerate_FeatureStatusJSON(t *testing.T) {
	dir := t.TempDir()
	m := &model.RepoModel{
		Root:      dir,
		ScannedAt: time.Now().UTC(),
	}

	_, err := Generate(m, nil, nil)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "agent", "feature_status.json"))
	if err != nil {
		t.Fatalf("failed to read feature_status.json: %v", err)
	}

	var statuses []model.FeatureStatus
	if err := json.Unmarshal(data, &statuses); err != nil {
		t.Fatalf("invalid JSON in feature_status.json: %v", err)
	}
}
