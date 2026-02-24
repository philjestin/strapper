package validator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/model"
)

// Validate checks generated artifacts for correctness.
func Validate(m *model.RepoModel) (*model.ValidationResult, error) {
	result := &model.ValidationResult{}

	validateCommands(m, result)
	validateReferences(m, result)
	validateSecrets(m, result)
	validateConstraints(m, result)

	return result, nil
}

// validateCommands checks that detected commands can at least be found on PATH.
func validateCommands(m *model.RepoModel, result *model.ValidationResult) {
	checked := map[string]bool{}

	for _, bs := range m.BuildSystems {
		for action, cmd := range bs.Commands {
			if checked[cmd] {
				continue
			}
			checked[cmd] = true

			// Extract the base command (first word)
			base := extractBaseCommand(cmd)
			check := model.Check{
				Name: fmt.Sprintf("%s:%s (%s)", bs.Tool, action, cmd),
			}

			if base == "" {
				check.Passed = false
				check.Message = "could not parse command"
			} else if isExecPrefix(base) {
				// Commands like "npx", "bunx" always exist if the tool exists
				check.Passed = true
				check.Message = "runtime exec prefix"
			} else if _, err := exec.LookPath(base); err != nil {
				check.Passed = false
				check.Message = fmt.Sprintf("'%s' not found on PATH", base)
			} else {
				check.Passed = true
			}

			result.CommandChecks = append(result.CommandChecks, check)
		}
	}

	// Check wrapper scripts exist and are executable
	scripts := []string{"scripts/agent-test", "scripts/agent-lint", "scripts/agent-build"}
	for _, script := range scripts {
		scriptPath := filepath.Join(m.Root, script)
		check := model.Check{Name: script}

		info, err := os.Stat(scriptPath)
		if err != nil {
			check.Passed = false
			check.Message = "file does not exist"
		} else if info.Mode()&0o111 == 0 {
			check.Passed = false
			check.Message = "file is not executable"
		} else {
			check.Passed = true
		}

		result.CommandChecks = append(result.CommandChecks, check)
	}
}

// validateReferences checks that file references in AGENTS.md resolve to actual files.
func validateReferences(m *model.RepoModel, result *model.ValidationResult) {
	agentsPath := filepath.Join(m.Root, "AGENTS.md")
	data, err := os.ReadFile(agentsPath)
	if err != nil {
		result.ReferenceChecks = append(result.ReferenceChecks, model.Check{
			Name:    "AGENTS.md",
			Passed:  false,
			Message: "file does not exist",
		})
		return
	}

	// Extract markdown links to local files: [text](path)
	linkRe := regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	matches := linkRe.FindAllStringSubmatch(string(data), -1)

	for _, match := range matches {
		path := match[2]
		// Skip URLs
		if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "#") {
			continue
		}

		check := model.Check{
			Name: fmt.Sprintf("ref: %s -> %s", match[1], path),
		}

		fullPath := filepath.Join(m.Root, path)
		if _, err := os.Stat(fullPath); err != nil {
			check.Passed = false
			check.Message = fmt.Sprintf("'%s' does not exist", path)
		} else {
			check.Passed = true
		}

		result.ReferenceChecks = append(result.ReferenceChecks, check)
	}
}

// validateSecrets checks that no obvious secrets appear in generated artifacts.
func validateSecrets(m *model.RepoModel, result *model.ValidationResult) {
	secretPatterns := []*regexp.Regexp{
		regexp.MustCompile(`(?i)(api[_-]?key|secret[_-]?key|access[_-]?token|password)\s*[:=]\s*['\"][^'"]{8,}`),
		regexp.MustCompile(`(?i)(aws_access_key_id|aws_secret_access_key)\s*[:=]\s*\S+`),
		regexp.MustCompile(`(?i)-----BEGIN\s+(RSA\s+)?PRIVATE\s+KEY-----`),
		regexp.MustCompile(`ghp_[a-zA-Z0-9]{36}`),       // GitHub personal access token
		regexp.MustCompile(`sk-[a-zA-Z0-9]{20,}`),        // OpenAI/Anthropic-style keys
		regexp.MustCompile(`xoxb-[a-zA-Z0-9-]+`),         // Slack bot token
	}

	filesToCheck := []string{
		"AGENTS.md",
		"agent/progress.md",
	}

	// Add scoped AGENTS.md files
	for _, pkg := range m.Monorepo.Packages {
		filesToCheck = append(filesToCheck, filepath.Join(pkg.Path, "AGENTS.md"))
	}

	for _, file := range filesToCheck {
		fullPath := filepath.Join(m.Root, file)
		data, err := os.ReadFile(fullPath)
		if err != nil {
			continue // file doesn't exist, that's fine
		}

		check := model.Check{
			Name:   fmt.Sprintf("secrets: %s", file),
			Passed: true,
		}

		for _, pattern := range secretPatterns {
			if pattern.Match(data) {
				check.Passed = false
				check.Message = fmt.Sprintf("potential secret detected (pattern: %s)", pattern.String()[:30])
				break
			}
		}

		result.SecretChecks = append(result.SecretChecks, check)
	}
}

// validateConstraints checks whether detected conventions are mechanically enforced.
func validateConstraints(m *model.RepoModel, result *model.ValidationResult) {
	for _, c := range m.Conventions {
		check := model.Check{
			Name: fmt.Sprintf("constraint: %s (%s)", c.Tool, c.Type),
		}

		if c.ConfigFile != "" {
			// The constraint is backed by a config file = mechanically enforced
			check.Passed = true
			check.Message = fmt.Sprintf("enforced via %s", c.ConfigFile)
		} else {
			// Prose-only constraint
			check.Passed = false
			check.Message = "not mechanically enforced — consider adding a config or linter rule"
		}

		result.ConstraintChecks = append(result.ConstraintChecks, check)
	}
}

func extractBaseCommand(cmd string) string {
	parts := strings.Fields(cmd)
	if len(parts) == 0 {
		return ""
	}
	base := parts[0]
	// Handle relative paths like ./gradlew
	if strings.HasPrefix(base, "./") {
		return base
	}
	return base
}

func isExecPrefix(cmd string) bool {
	return cmd == "npx" || cmd == "bunx" || cmd == "pnpx" || cmd == "yarn" || cmd == "exec"
}
