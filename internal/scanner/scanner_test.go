package scanner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestScan_EmptyDir(t *testing.T) {
	dir := t.TempDir()
	m, err := Scan(dir)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}
	if m.Root != dir {
		t.Errorf("Root = %q, want %q", m.Root, dir)
	}
	if m.Monorepo.Tool != "" {
		t.Errorf("expected no monorepo tool, got %q", m.Monorepo.Tool)
	}
	if len(m.Languages) != 0 {
		t.Errorf("expected no languages, got %v", m.Languages)
	}
}

func TestScan_GoProject(t *testing.T) {
	dir := t.TempDir()

	// Create go.mod
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module example.com/test\n\ngo 1.21\n")
	// Create main.go
	writeTestFile(t, filepath.Join(dir, "main.go"), "package main\n\nfunc main() {}\n")
	// Create a test file
	writeTestFile(t, filepath.Join(dir, "main_test.go"), "package main\n\nimport \"testing\"\n\nfunc TestMain(t *testing.T) {}\n")

	m, err := Scan(dir)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	// Check language
	if len(m.Languages) != 1 {
		t.Fatalf("expected 1 language, got %d", len(m.Languages))
	}
	if m.Languages[0].Language != "go" {
		t.Errorf("expected go, got %s", m.Languages[0].Language)
	}
	if m.Languages[0].Version != "1.21" {
		t.Errorf("expected version 1.21, got %s", m.Languages[0].Version)
	}

	// Check build system
	if len(m.BuildSystems) != 1 {
		t.Fatalf("expected 1 build system, got %d", len(m.BuildSystems))
	}
	if m.BuildSystems[0].Tool != "go" {
		t.Errorf("expected go build system, got %s", m.BuildSystems[0].Tool)
	}
	if m.BuildSystems[0].Commands["build"] != "go build ./..." {
		t.Errorf("expected 'go build ./...', got %q", m.BuildSystems[0].Commands["build"])
	}

	// Check test framework
	if len(m.TestFrameworks) != 1 {
		t.Fatalf("expected 1 test framework, got %d", len(m.TestFrameworks))
	}
	if m.TestFrameworks[0].Framework != "go_test" {
		t.Errorf("expected go_test, got %s", m.TestFrameworks[0].Framework)
	}

	// Check entrypoint
	if len(m.Entrypoints) != 1 {
		t.Fatalf("expected 1 entrypoint, got %d", len(m.Entrypoints))
	}
	if m.Entrypoints[0].Type != "app" {
		t.Errorf("expected app entrypoint, got %s", m.Entrypoints[0].Type)
	}

	// Check conventions (gofmt should be auto-detected for Go)
	hasGofmt := false
	for _, c := range m.Conventions {
		if c.Tool == "gofmt" {
			hasGofmt = true
		}
	}
	if !hasGofmt {
		t.Error("expected gofmt convention for Go project")
	}
}

func TestScan_NodeProject(t *testing.T) {
	dir := t.TempDir()

	pkg := map[string]interface{}{
		"name":    "test-app",
		"version": "1.0.0",
		"scripts": map[string]string{
			"build": "tsc",
			"test":  "jest",
			"lint":  "eslint .",
			"dev":   "ts-node src/index.ts",
		},
	}
	pkgData, _ := json.Marshal(pkg)
	writeTestFile(t, filepath.Join(dir, "package.json"), string(pkgData))
	writeTestFile(t, filepath.Join(dir, "tsconfig.json"), "{}")
	writeTestFile(t, filepath.Join(dir, "jest.config.js"), "module.exports = {}")
	writeTestFile(t, filepath.Join(dir, ".eslintrc.json"), "{}")
	writeTestFile(t, filepath.Join(dir, ".prettierrc"), "{}")

	m, err := Scan(dir)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	// Should detect TypeScript (not JavaScript, since TS implies JS)
	if len(m.Languages) != 1 {
		t.Fatalf("expected 1 language (typescript), got %d: %v", len(m.Languages), m.Languages)
	}
	if m.Languages[0].Language != "typescript" {
		t.Errorf("expected typescript, got %s", m.Languages[0].Language)
	}

	// Should detect npm
	hasNpm := false
	for _, bs := range m.BuildSystems {
		if bs.Tool == "npm" {
			hasNpm = true
			if bs.Commands["test"] != "npm run test" {
				t.Errorf("expected 'npm run test', got %q", bs.Commands["test"])
			}
		}
	}
	if !hasNpm {
		t.Error("expected npm build system")
	}

	// Should detect jest
	hasJest := false
	for _, tf := range m.TestFrameworks {
		if tf.Framework == "jest" {
			hasJest = true
		}
	}
	if !hasJest {
		t.Error("expected jest test framework")
	}

	// Should detect eslint and prettier
	hasEslint := false
	hasPrettier := false
	for _, c := range m.Conventions {
		if c.Tool == "eslint" {
			hasEslint = true
		}
		if c.Tool == "prettier" {
			hasPrettier = true
		}
	}
	if !hasEslint {
		t.Error("expected eslint convention")
	}
	if !hasPrettier {
		t.Error("expected prettier convention")
	}
}

func TestScan_PnpmMonorepo(t *testing.T) {
	dir := t.TempDir()

	// Create pnpm-workspace.yaml
	writeTestFile(t, filepath.Join(dir, "pnpm-workspace.yaml"), "packages:\n  - 'packages/*'\n")
	writeTestFile(t, filepath.Join(dir, "package.json"), `{"name": "root", "private": true}`)

	// Create sub-packages
	for _, name := range []string{"api", "web", "shared"} {
		pkgDir := filepath.Join(dir, "packages", name)
		os.MkdirAll(pkgDir, 0o755)
		pkg := map[string]interface{}{
			"name":    "@test/" + name,
			"version": "1.0.0",
		}
		if name == "api" {
			pkg["scripts"] = map[string]string{"start": "node server.js"}
		}
		pkgData, _ := json.Marshal(pkg)
		writeTestFile(t, filepath.Join(pkgDir, "package.json"), string(pkgData))
	}

	m, err := Scan(dir)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	if m.Monorepo.Tool != "pnpm" {
		t.Errorf("expected pnpm monorepo, got %q", m.Monorepo.Tool)
	}
	if len(m.Monorepo.Packages) != 3 {
		t.Errorf("expected 3 packages, got %d", len(m.Monorepo.Packages))
	}

	// Check package types
	for _, pkg := range m.Monorepo.Packages {
		switch pkg.Name {
		case "@test/api":
			if pkg.Type != "service" {
				t.Errorf("expected api to be 'service', got %q", pkg.Type)
			}
		case "@test/shared":
			if pkg.Type != "lib" {
				t.Errorf("expected shared to be 'lib', got %q", pkg.Type)
			}
		case "@test/web":
			if pkg.Type != "app" {
				t.Errorf("expected web to be 'app', got %q", pkg.Type)
			}
		}
	}
}

func TestScan_GitHubActions(t *testing.T) {
	dir := t.TempDir()

	workflowDir := filepath.Join(dir, ".github", "workflows")
	os.MkdirAll(workflowDir, 0o755)
	writeTestFile(t, filepath.Join(workflowDir, "ci.yml"), `
name: CI
on: [push]
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
  lint:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
`)

	m, err := Scan(dir)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	if len(m.CISystems) != 1 {
		t.Fatalf("expected 1 CI system, got %d", len(m.CISystems))
	}
	if m.CISystems[0].Provider != "github_actions" {
		t.Errorf("expected github_actions, got %s", m.CISystems[0].Provider)
	}
	if len(m.CISystems[0].Jobs) != 2 {
		t.Errorf("expected 2 jobs, got %d", len(m.CISystems[0].Jobs))
	}
}

func TestScan_Ambiguities_MultipleTestFrameworks(t *testing.T) {
	dir := t.TempDir()

	writeTestFile(t, filepath.Join(dir, "package.json"), `{"name": "test"}`)
	writeTestFile(t, filepath.Join(dir, "jest.config.js"), "module.exports = {}")
	writeTestFile(t, filepath.Join(dir, "vitest.config.ts"), `import { defineConfig } from 'vitest/config'; export default defineConfig({ test: {} })`)

	m, err := Scan(dir)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	hasTestAmbiguity := false
	for _, a := range m.Ambiguities {
		if a.Category == "test_framework" {
			hasTestAmbiguity = true
		}
	}
	if !hasTestAmbiguity {
		t.Error("expected test framework ambiguity when both jest and vitest are present")
	}
}

func TestScan_GoWorkspace(t *testing.T) {
	dir := t.TempDir()

	writeTestFile(t, filepath.Join(dir, "go.work"), `go 1.21

use (
	./cmd/api
	./pkg/shared
)
`)
	// Create the module dirs
	os.MkdirAll(filepath.Join(dir, "cmd", "api"), 0o755)
	os.MkdirAll(filepath.Join(dir, "pkg", "shared"), 0o755)

	m, err := Scan(dir)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	if m.Monorepo.Tool != "go" {
		t.Errorf("expected go workspace, got %q", m.Monorepo.Tool)
	}
	if len(m.Monorepo.Packages) != 2 {
		t.Errorf("expected 2 packages, got %d", len(m.Monorepo.Packages))
	}
}

func TestScan_RustProject(t *testing.T) {
	dir := t.TempDir()

	writeTestFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name = "test"
version = "0.1.0"
`)
	writeTestFile(t, filepath.Join(dir, "rustfmt.toml"), "max_width = 100\n")

	m, err := Scan(dir)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	if len(m.Languages) != 1 || m.Languages[0].Language != "rust" {
		t.Errorf("expected rust language, got %v", m.Languages)
	}

	hasCargo := false
	for _, bs := range m.BuildSystems {
		if bs.Tool == "cargo" {
			hasCargo = true
		}
	}
	if !hasCargo {
		t.Error("expected cargo build system")
	}

	hasClippy := false
	hasRustfmt := false
	for _, c := range m.Conventions {
		if c.Tool == "clippy" {
			hasClippy = true
		}
		if c.Tool == "rustfmt" {
			hasRustfmt = true
		}
	}
	if !hasClippy {
		t.Error("expected clippy convention for Rust project")
	}
	if !hasRustfmt {
		t.Error("expected rustfmt convention")
	}
}

func TestScan_SerializesToJSON(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "go.mod"), "module example.com/test\n\ngo 1.21\n")

	m, err := Scan(dir)
	if err != nil {
		t.Fatalf("Scan failed: %v", err)
	}

	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("JSON marshal failed: %v", err)
	}

	// Verify round-trip
	var m2 struct {
		Root       string `json:"root"`
		Languages  []struct{ Language string } `json:"languages"`
	}
	if err := json.Unmarshal(data, &m2); err != nil {
		t.Fatalf("JSON unmarshal failed: %v", err)
	}
	if m2.Root != m.Root {
		t.Errorf("root mismatch after round-trip")
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("failed to create dir %s: %v", dir, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", path, err)
	}
}
