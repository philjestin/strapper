package inference

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/model"
)

const (
	maxTotalBytes = 80_000 // ~20k tokens budget
	maxFileBytes  = 15_000 // no single file dominates
)

// SelectedFile is a file chosen for LLM context.
type SelectedFile struct {
	RelPath string `json:"path"`
	Content string `json:"content"`
}

// SelectFiles picks the most representative files from the repo
// to give the LLM grounded context for architecture inference.
func SelectFiles(root string, m *model.RepoModel) []SelectedFile {
	var candidates []candidate

	// Priority 1: README files
	for _, name := range []string{"README.md", "README.rst", "README.txt", "README"} {
		if c, ok := tryFile(root, name); ok {
			c.priority = 1
			candidates = append(candidates, c)
			break
		}
	}

	// Priority 2: Root build/config files (always include if present)
	rootConfigs := []string{
		"package.json",
		"go.mod",
		"Cargo.toml",
		"pyproject.toml",
		"build.gradle",
		"build.gradle.kts",
		"pom.xml",
		"Makefile",
		"Gemfile",
		"mix.exs",
		"build.zig",
		"Package.swift",
	}
	for _, name := range rootConfigs {
		if c, ok := tryFile(root, name); ok {
			c.priority = 2
			candidates = append(candidates, c)
		}
	}

	// Priority 3: Monorepo config
	if m.Monorepo.ConfigFile != "" {
		if c, ok := tryFile(root, m.Monorepo.ConfigFile); ok {
			c.priority = 3
			candidates = append(candidates, c)
		}
	}

	// Priority 4: CI configs (first one only to save budget)
	for _, ci := range m.CISystems {
		if c, ok := tryFile(root, ci.ConfigFile); ok {
			c.priority = 4
			candidates = append(candidates, c)
			break
		}
	}

	// Priority 5: Convention/linter configs
	for _, conv := range m.Conventions {
		if conv.ConfigFile == "" {
			continue
		}
		if c, ok := tryFile(root, conv.ConfigFile); ok {
			c.priority = 5
			candidates = append(candidates, c)
		}
	}

	// Priority 6: Key source modules — pick entry points or main files
	sourceFiles := findKeySourceFiles(root, m)
	for _, sf := range sourceFiles {
		if c, ok := tryFile(root, sf); ok {
			c.priority = 6
			candidates = append(candidates, c)
		}
	}

	// Priority 7: Architecture docs (ADRs, ARCHITECTURE.md)
	archDocs := []string{"ARCHITECTURE.md", "DESIGN.md", "docs/architecture.md", "docs/ARCHITECTURE.md"}
	for _, name := range archDocs {
		if c, ok := tryFile(root, name); ok {
			c.priority = 7
			candidates = append(candidates, c)
			break
		}
	}

	// Sort by priority (lower = more important)
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].priority < candidates[j].priority
	})

	// Select files within budget
	var selected []SelectedFile
	totalBytes := 0

	for _, c := range candidates {
		if totalBytes+len(c.content) > maxTotalBytes {
			// Try truncating
			remaining := maxTotalBytes - totalBytes
			if remaining > 500 {
				truncated := c.content[:remaining] + "\n... (truncated)"
				selected = append(selected, SelectedFile{
					RelPath: c.relPath,
					Content: truncated,
				})
			}
			break
		}

		selected = append(selected, SelectedFile{
			RelPath: c.relPath,
			Content: c.content,
		})
		totalBytes += len(c.content)
	}

	return selected
}

type candidate struct {
	relPath  string
	content  string
	priority int // lower = more important
}

func tryFile(root, relPath string) (candidate, bool) {
	fullPath := filepath.Join(root, relPath)
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return candidate{}, false
	}

	content := string(data)

	// Skip binary-looking files
	if isBinary(content) {
		return candidate{}, false
	}

	// Truncate individual files
	if len(content) > maxFileBytes {
		content = content[:maxFileBytes] + "\n... (truncated)"
	}

	return candidate{
		relPath: relPath,
		content: content,
	}, true
}

func isBinary(content string) bool {
	// Check first 512 bytes for null bytes
	check := content
	if len(check) > 512 {
		check = check[:512]
	}
	return strings.Contains(check, "\x00")
}

// findKeySourceFiles identifies representative source files from the repo.
func findKeySourceFiles(root string, m *model.RepoModel) []string {
	var files []string

	// From entry points
	for _, ep := range m.Entrypoints {
		switch {
		case ep.Type == "cli" && strings.Contains(ep.Path, "cmd/"):
			files = append(files, filepath.Join(ep.Path, "main.go"))
		case ep.Path == ".":
			// Root main file
			for _, name := range []string{"main.go", "src/index.ts", "src/index.js", "src/main.ts", "src/main.js", "lib/main.rb", "main.py", "src/main.rs"} {
				if _, err := os.Stat(filepath.Join(root, name)); err == nil {
					files = append(files, name)
					break
				}
			}
		}
	}

	// From top-level source directory
	srcDirs := []string{"src", "lib", "app", "pkg", "internal"}
	for _, dir := range srcDirs {
		dirPath := filepath.Join(root, dir)
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			continue
		}

		// Pick first 2 non-test source files
		count := 0
		for _, entry := range entries {
			if entry.IsDir() || count >= 2 {
				continue
			}
			name := entry.Name()
			if isSourceFile(name) && !isTestFile(name) {
				files = append(files, filepath.Join(dir, name))
				count++
			}
		}
		if count > 0 {
			break // Only scan first matching src dir
		}
	}

	// From monorepo: pick one file from the first 2 packages
	for i, pkg := range m.Monorepo.Packages {
		if i >= 2 {
			break
		}
		pkgDir := filepath.Join(root, pkg.Path)

		// Try package-level index/main
		for _, name := range []string{"src/index.ts", "src/index.js", "src/main.ts", "index.ts", "index.js", "main.go", "lib.rs"} {
			full := filepath.Join(pkgDir, name)
			if _, err := os.Stat(full); err == nil {
				files = append(files, filepath.Join(pkg.Path, name))
				break
			}
		}
	}

	// Deduplicate
	seen := map[string]bool{}
	var unique []string
	for _, f := range files {
		if !seen[f] {
			seen[f] = true
			unique = append(unique, f)
		}
	}

	// Cap at 5 source files
	if len(unique) > 5 {
		unique = unique[:5]
	}

	return unique
}

func isSourceFile(name string) bool {
	exts := []string{".go", ".ts", ".js", ".tsx", ".jsx", ".py", ".rb", ".rs", ".java", ".kt", ".ex", ".exs", ".zig", ".swift"}
	for _, ext := range exts {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

func isTestFile(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "_test.") ||
		strings.Contains(lower, ".test.") ||
		strings.Contains(lower, ".spec.") ||
		strings.Contains(lower, "_spec.") ||
		strings.HasPrefix(lower, "test_")
}
