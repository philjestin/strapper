package scanner

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/model"
)

type langSignature struct {
	language    string
	configFiles []string // if any of these exist, the language is present
	extensions  []string // scan top-level + src/ for these
}

var langSignatures = []langSignature{
	{
		language:    "typescript",
		configFiles: []string{"tsconfig.json", "tsconfig.base.json"},
	},
	{
		language:    "javascript",
		configFiles: []string{"package.json", "jsconfig.json"},
	},
	{
		language:    "go",
		configFiles: []string{"go.mod", "go.work"},
	},
	{
		language:    "rust",
		configFiles: []string{"Cargo.toml"},
	},
	{
		language:    "python",
		configFiles: []string{"pyproject.toml", "setup.py", "setup.cfg", "Pipfile", "requirements.txt"},
	},
	{
		language:    "ruby",
		configFiles: []string{"Gemfile", ".ruby-version"},
	},
	{
		language:    "java",
		configFiles: []string{"pom.xml", "build.gradle", "build.gradle.kts"},
	},
	{
		language:    "kotlin",
		configFiles: []string{"build.gradle.kts"},
	},
	{
		language:    "zig",
		configFiles: []string{"build.zig", "build.zig.zon"},
	},
	{
		language:    "elixir",
		configFiles: []string{"mix.exs"},
	},
	{
		language:    "swift",
		configFiles: []string{"Package.swift"},
	},
	{
		language:    "csharp",
		configFiles: []string{"*.csproj", "*.sln"},
	},
	{
		language:    "php",
		configFiles: []string{"composer.json"},
	},
}

func detectLanguages(root string, m *model.RepoModel) error {
	seen := map[string]bool{}

	for _, sig := range langSignatures {
		for _, cf := range sig.configFiles {
			if strings.Contains(cf, "*") {
				matches, err := filepath.Glob(filepath.Join(root, cf))
				if err == nil && len(matches) > 0 {
					if !seen[sig.language] {
						lang := model.LanguageInfo{
							Language:    sig.language,
							ConfigFiles: findExistingFiles(root, sig.configFiles),
						}
						lang.Version = tryDetectVersion(root, sig.language)
						m.Languages = append(m.Languages, lang)
						seen[sig.language] = true
					}
				}
				continue
			}

			configPath := filepath.Join(root, cf)
			if _, err := os.Stat(configPath); err == nil {
				if !seen[sig.language] {
					lang := model.LanguageInfo{
						Language:    sig.language,
						ConfigFiles: findExistingFiles(root, sig.configFiles),
					}
					lang.Version = tryDetectVersion(root, sig.language)
					m.Languages = append(m.Languages, lang)
					seen[sig.language] = true
				}
				break
			}
		}
	}

	// If both typescript and javascript are detected, drop javascript
	// since TS implies JS
	if seen["typescript"] && seen["javascript"] {
		filtered := m.Languages[:0]
		for _, l := range m.Languages {
			if l.Language != "javascript" {
				filtered = append(filtered, l)
			}
		}
		m.Languages = filtered
	}

	return nil
}

func findExistingFiles(root string, candidates []string) []string {
	var found []string
	for _, c := range candidates {
		if strings.Contains(c, "*") {
			matches, err := filepath.Glob(filepath.Join(root, c))
			if err == nil {
				for _, match := range matches {
					rel, _ := filepath.Rel(root, match)
					found = append(found, rel)
				}
			}
			continue
		}
		if _, err := os.Stat(filepath.Join(root, c)); err == nil {
			found = append(found, c)
		}
	}
	return found
}

func tryDetectVersion(root string, language string) string {
	switch language {
	case "go":
		return readFirstLineMatch(filepath.Join(root, "go.mod"), "go ")
	case "ruby":
		return readFileContents(filepath.Join(root, ".ruby-version"))
	case "python":
		return readFileContents(filepath.Join(root, ".python-version"))
	case "typescript":
		// Try to get TS version from package.json
		pkg, err := readPackageJSON(filepath.Join(root, "package.json"))
		if err == nil && pkg.Scripts != nil {
			// Could parse devDependencies but that requires more JSON work
			_ = pkg
		}
	case "java":
		return readFirstLineMatch(filepath.Join(root, ".java-version"), "")
	}
	return ""
}

func readFileContents(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func readFirstLineMatch(path string, prefix string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if prefix == "" {
			return line
		}
		if strings.HasPrefix(line, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(line, prefix))
		}
	}
	return ""
}
