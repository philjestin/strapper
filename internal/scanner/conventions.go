package scanner

import (
	"os"
	"path/filepath"

	"github.com/pmiddleton/repo-harness/internal/model"
)

type conventionSignature struct {
	ctype      string // "formatter" | "linter" | "dep_constraint" | "architecture"
	tool       string
	configFiles []string
}

var conventionSignatures = []conventionSignature{
	// Formatters
	{"formatter", "prettier", []string{".prettierrc", ".prettierrc.json", ".prettierrc.yml", ".prettierrc.yaml", ".prettierrc.js", ".prettierrc.cjs", ".prettierrc.mjs", "prettier.config.js", "prettier.config.cjs", "prettier.config.mjs"}},
	{"formatter", "biome", []string{"biome.json", "biome.jsonc"}},
	{"formatter", "dprint", []string{"dprint.json", ".dprint.json"}},
	{"formatter", "gofmt", []string{"go.mod"}}, // gofmt is implied by Go
	{"formatter", "rustfmt", []string{"rustfmt.toml", ".rustfmt.toml"}},
	{"formatter", "black", []string{"pyproject.toml"}}, // need to check for [tool.black]
	{"formatter", "rubocop", []string{".rubocop.yml"}},

	// Linters
	{"linter", "eslint", []string{".eslintrc", ".eslintrc.js", ".eslintrc.cjs", ".eslintrc.json", ".eslintrc.yml", ".eslintrc.yaml", "eslint.config.js", "eslint.config.mjs", "eslint.config.cjs", "eslint.config.ts", "eslint.config.mts"}},
	{"linter", "biome", []string{"biome.json", "biome.jsonc"}},
	{"linter", "golangci-lint", []string{".golangci.yml", ".golangci.yaml", ".golangci.toml", ".golangci.json"}},
	{"linter", "clippy", []string{"Cargo.toml"}}, // clippy is implied by Rust
	{"linter", "rubocop", []string{".rubocop.yml"}},
	{"linter", "flake8", []string{".flake8", "setup.cfg"}},
	{"linter", "ruff", []string{"ruff.toml", ".ruff.toml"}},
	{"linter", "pylint", []string{".pylintrc", "pylintrc"}},
	{"linter", "stylelint", []string{".stylelintrc", ".stylelintrc.json", ".stylelintrc.yml", "stylelint.config.js", "stylelint.config.cjs"}},
	{"linter", "shellcheck", []string{".shellcheckrc"}},

	// Dep constraints
	{"dep_constraint", "dep-cruiser", []string{".dependency-cruiser.js", ".dependency-cruiser.cjs", ".dependency-cruiser.json"}},

	// EditorConfig
	{"formatter", "editorconfig", []string{".editorconfig"}},
}

func detectConventions(root string, m *model.RepoModel) error {
	seen := map[string]bool{}

	for _, sig := range conventionSignatures {
		key := sig.ctype + ":" + sig.tool
		if seen[key] {
			continue
		}

		// Special cases where presence of a file doesn't necessarily mean the tool is in use
		if sig.tool == "gofmt" || sig.tool == "clippy" || sig.tool == "black" {
			continue // These are detected implicitly via language detection
		}

		for _, cf := range sig.configFiles {
			if _, err := os.Stat(filepath.Join(root, cf)); err == nil {
				seen[key] = true
				m.Conventions = append(m.Conventions, model.ConventionInfo{
					Type:       sig.ctype,
					Tool:       sig.tool,
					ConfigFile: cf,
				})
				break
			}
		}
	}

	// Detect gofmt if Go is present (it's always used in Go projects)
	for _, lang := range m.Languages {
		if lang.Language == "go" && !seen["formatter:gofmt"] {
			m.Conventions = append(m.Conventions, model.ConventionInfo{
				Type: "formatter",
				Tool: "gofmt",
			})
		}
		if lang.Language == "rust" && !seen["linter:clippy"] {
			m.Conventions = append(m.Conventions, model.ConventionInfo{
				Type: "linter",
				Tool: "clippy",
			})
		}
	}

	return nil
}
