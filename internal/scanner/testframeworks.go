package scanner

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/model"
)

type testDetector struct {
	framework  string
	configFiles []string
	command    string
}

var testDetectors = []testDetector{
	{
		framework:  "jest",
		configFiles: []string{"jest.config.js", "jest.config.ts", "jest.config.mjs", "jest.config.cjs", "jest.config.json"},
		command:    "npx jest",
	},
	{
		framework:  "vitest",
		configFiles: []string{"vitest.config.ts", "vitest.config.js", "vitest.config.mts", "vitest.config.mjs", "vite.config.ts"},
		command:    "npx vitest run",
	},
	{
		framework:  "mocha",
		configFiles: []string{".mocharc.yml", ".mocharc.yaml", ".mocharc.json", ".mocharc.js"},
		command:    "npx mocha",
	},
	{
		framework:  "pytest",
		configFiles: []string{"pytest.ini", "conftest.py"},
		command:    "pytest",
	},
	{
		framework:  "rspec",
		configFiles: []string{".rspec", "spec/spec_helper.rb"},
		command:    "bundle exec rspec",
	},
	{
		framework:  "minitest",
		configFiles: []string{"test/test_helper.rb"},
		command:    "bundle exec rake test",
	},
	{
		framework:  "junit",
		configFiles: []string{"src/test/java"},
		command:    "",
	},
	{
		framework:  "playwright",
		configFiles: []string{"playwright.config.ts", "playwright.config.js"},
		command:    "npx playwright test",
	},
	{
		framework:  "cypress",
		configFiles: []string{"cypress.config.ts", "cypress.config.js", "cypress.json"},
		command:    "npx cypress run",
	},
}

func detectTestFrameworks(root string, m *model.RepoModel) error {
	for _, d := range testDetectors {
		for _, cf := range d.configFiles {
			cfPath := filepath.Join(root, cf)
			info, err := os.Stat(cfPath)
			if err != nil {
				continue
			}

			// Special case: vitest config might be in a vite.config.ts
			// Only count vite.config.ts as vitest if it contains "test"
			if d.framework == "vitest" && strings.HasPrefix(filepath.Base(cf), "vite.config") {
				data, err := os.ReadFile(cfPath)
				if err != nil || !strings.Contains(string(data), "test") {
					continue
				}
			}

			// Special case: directories
			if info.IsDir() {
				m.TestFrameworks = append(m.TestFrameworks, model.TestFrameworkInfo{
					Framework:  d.framework,
					ConfigFile: cf,
					Command:    d.command,
					Confidence: 0.7,
				})
				break
			}

			m.TestFrameworks = append(m.TestFrameworks, model.TestFrameworkInfo{
				Framework:  d.framework,
				ConfigFile: cf,
				Command:    d.command,
				Confidence: 0.9,
			})
			break
		}
	}

	// Check for Go tests by looking for _test.go files in root or top-level dirs
	if hasGoTests(root) {
		m.TestFrameworks = append(m.TestFrameworks, model.TestFrameworkInfo{
			Framework:  "go_test",
			Command:    "go test ./...",
			Confidence: 0.95,
		})
	}

	// Check for Cargo tests
	if _, err := os.Stat(filepath.Join(root, "Cargo.toml")); err == nil {
		m.TestFrameworks = append(m.TestFrameworks, model.TestFrameworkInfo{
			Framework:  "cargo_test",
			ConfigFile: "Cargo.toml",
			Command:    "cargo test",
			Confidence: 0.95,
		})
	}

	// Check for Zig tests
	if _, err := os.Stat(filepath.Join(root, "build.zig")); err == nil {
		m.TestFrameworks = append(m.TestFrameworks, model.TestFrameworkInfo{
			Framework:  "zig_test",
			ConfigFile: "build.zig",
			Command:    "zig build test",
			Confidence: 0.9,
		})
	}

	return nil
}

func hasGoTests(root string) bool {
	entries, err := os.ReadDir(root)
	if err != nil {
		return false
	}

	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), "_test.go") {
			return true
		}
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") && e.Name() != "vendor" && e.Name() != "node_modules" {
			subEntries, err := os.ReadDir(filepath.Join(root, e.Name()))
			if err != nil {
				continue
			}
			for _, se := range subEntries {
				if !se.IsDir() && strings.HasSuffix(se.Name(), "_test.go") {
					return true
				}
			}
		}
	}
	return false
}
