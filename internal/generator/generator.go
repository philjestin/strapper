package generator

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pmiddleton/repo-harness/internal/inference"
	"github.com/pmiddleton/repo-harness/internal/model"
)

// Result captures what was generated and any issues encountered.
type Result struct {
	FilesCreated  []string `json:"files_created"`
	FilesUpdated  []string `json:"files_updated"`
	Warnings      []string `json:"warnings,omitempty"`
}

// Generate produces all harness artifacts from the repo model, interview answers,
// and optional LLM inference results.
func Generate(m *model.RepoModel, answers *model.InterviewAnswers, inf *inference.Result) (*Result, error) {
	result := &Result{}

	// Ensure .repo-harness directory exists
	harnessDir := filepath.Join(m.Root, ".repo-harness")
	if err := os.MkdirAll(harnessDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating .repo-harness dir: %w", err)
	}

	// Ensure agent/ directory exists
	agentDir := filepath.Join(m.Root, "agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating agent dir: %w", err)
	}

	// Ensure scripts/ directory exists
	scriptsDir := filepath.Join(m.Root, "scripts")
	if err := os.MkdirAll(scriptsDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating scripts dir: %w", err)
	}

	// 1. Write root AGENTS.md
	if err := writeRootAgentsMD(m, answers, inf, result); err != nil {
		return nil, fmt.Errorf("writing root AGENTS.md: %w", err)
	}

	// 2. Write scoped AGENTS.md for top packages
	if err := writeScopedAgentsMD(m, answers, result); err != nil {
		return nil, fmt.Errorf("writing scoped AGENTS.md: %w", err)
	}

	// 3. Write wrapper scripts
	if err := writeScripts(m, result); err != nil {
		return nil, fmt.Errorf("writing scripts: %w", err)
	}

	// 4. Write tracking artifacts
	if err := writeTrackingArtifacts(m, result); err != nil {
		return nil, fmt.Errorf("writing tracking artifacts: %w", err)
	}

	// 5. Store repo model for future diffing
	if err := writeRepoModel(m, harnessDir, result); err != nil {
		return nil, fmt.Errorf("writing repo model: %w", err)
	}

	// 6. Store interview answers
	if answers != nil {
		if err := writeInterviewAnswers(answers, harnessDir, result); err != nil {
			return nil, fmt.Errorf("writing interview answers: %w", err)
		}
	}

	return result, nil
}

func writeRootAgentsMD(m *model.RepoModel, answers *model.InterviewAnswers, inf *inference.Result, result *Result) error {
	var b strings.Builder

	b.WriteString("# AGENTS.md\n\n")

	// Repository Overview (enhanced with inference if available)
	b.WriteString("## Repository Overview\n\n")
	writeRepoOverview(&b, m, inf)

	// Repository Map
	b.WriteString("\n## Repository Map\n\n")
	writeRepoMap(&b, m)

	// Commands (enhanced with inference if available)
	b.WriteString("\n## Commands\n\n")
	writeCommands(&b, m)
	if inf != nil && len(inf.CommandMatrix) > 0 {
		writeInferredCommands(&b, inf)
	}

	// Conventions & Constraints (enhanced with inference if available)
	b.WriteString("\n## Conventions & Constraints\n\n")
	writeConstraints(&b, m, answers)
	if inf != nil && len(inf.Constraints) > 0 {
		writeInferredConstraints(&b, inf)
	}

	// Risks (from inference)
	if inf != nil && len(inf.Risks) > 0 {
		b.WriteString("\n## Known Risks & Ambiguities\n\n")
		writeInferredRisks(&b, inf)
	}

	// Sources of Truth
	b.WriteString("\n## Sources of Truth\n\n")
	writeSourcesOfTruth(&b, m)

	// Scoped Docs
	if len(m.Monorepo.Packages) > 0 {
		b.WriteString("\n## Scoped Documentation\n\n")
		b.WriteString("Sub-packages may have their own `AGENTS.md` with local context:\n\n")
		for _, pkg := range m.Monorepo.Packages {
			agentsPath := filepath.Join(pkg.Path, "AGENTS.md")
			if _, err := os.Stat(filepath.Join(m.Root, agentsPath)); err == nil {
				b.WriteString(fmt.Sprintf("- [`%s`](%s)\n", pkg.Name, agentsPath))
			}
		}
		b.WriteString("\n### Adding/Updating Scoped AGENTS.md\n\n")
		b.WriteString("When creating a new package or modifying an existing one, add or update its\n")
		b.WriteString("`AGENTS.md` with:\n")
		b.WriteString("- Package-specific build/test/lint commands\n")
		b.WriteString("- Local architectural constraints or gotchas\n")
		b.WriteString("- Subsystem-specific pointers\n")
	}

	path := filepath.Join(m.Root, "AGENTS.md")
	if err := writeFile(path, b.String()); err != nil {
		return err
	}
	result.FilesCreated = append(result.FilesCreated, "AGENTS.md")
	return nil
}

func writeRepoOverview(b *strings.Builder, m *model.RepoModel, inf *inference.Result) {
	langs := make([]string, 0, len(m.Languages))
	for _, l := range m.Languages {
		langs = append(langs, l.Language)
	}

	if m.Monorepo.Tool != "" {
		b.WriteString(fmt.Sprintf("This is a **%s monorepo** ", m.Monorepo.Tool))
		if len(m.Monorepo.Packages) > 0 {
			b.WriteString(fmt.Sprintf("with **%d packages**", len(m.Monorepo.Packages)))
		}
		b.WriteString(".\n")
	} else {
		b.WriteString("This is a **single-package repository**.\n")
	}

	if len(langs) > 0 {
		b.WriteString(fmt.Sprintf("Primary language(s): %s.\n", strings.Join(langs, ", ")))
	}

	if len(m.CISystems) > 0 {
		providers := make([]string, 0, len(m.CISystems))
		seen := map[string]bool{}
		for _, ci := range m.CISystems {
			if !seen[ci.Provider] {
				providers = append(providers, ci.Provider)
				seen[ci.Provider] = true
			}
		}
		b.WriteString(fmt.Sprintf("CI: %s.\n", strings.Join(providers, ", ")))
	}

	// Add LLM-inferred architecture summary if available
	if inf != nil && inf.ArchitectureSummary != "" {
		b.WriteString("\n### Architecture\n\n")
		b.WriteString(inf.ArchitectureSummary)
		b.WriteString("\n")
	}
}

func writeInferredCommands(b *strings.Builder, inf *inference.Result) {
	b.WriteString("\n### Inferred Command Matrix\n\n")
	b.WriteString("The following commands were identified by analyzing project configuration:\n\n")
	b.WriteString("| Scope | Build | Test | Lint | Format | Dev |\n")
	b.WriteString("|-------|-------|------|------|--------|-----|\n")
	for _, entry := range inf.CommandMatrix {
		b.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s | %s |\n",
			entry.Scope,
			fmtCmd(entry.Build), fmtCmd(entry.Test), fmtCmd(entry.Lint),
			fmtCmd(entry.Format), fmtCmd(entry.Dev)))
	}
}

func writeInferredConstraints(b *strings.Builder, inf *inference.Result) {
	b.WriteString("\n### Inferred Architectural Constraints\n\n")
	for _, c := range inf.Constraints {
		enforced := ""
		if c.Enforceable && c.Enforcement != "" {
			enforced = fmt.Sprintf(" *(enforced via: %s)*", c.Enforcement)
		}
		b.WriteString(fmt.Sprintf("- **%s** — %s%s\n", c.Rule, c.Rationale, enforced))
	}
}

func writeInferredRisks(b *strings.Builder, inf *inference.Result) {
	for _, r := range inf.Risks {
		icon := "ℹ️"
		switch r.Severity {
		case "high":
			icon = "🔴"
		case "medium":
			icon = "🟡"
		}
		b.WriteString(fmt.Sprintf("- %s **[%s]** %s", icon, r.Category, r.Description))
		if r.Suggestion != "" {
			b.WriteString(fmt.Sprintf(" — *%s*", r.Suggestion))
		}
		b.WriteString("\n")
	}
}

func fmtCmd(cmd string) string {
	if cmd == "" {
		return "-"
	}
	return "`" + cmd + "`"
}

func writeRepoMap(b *strings.Builder, m *model.RepoModel) {
	if len(m.Monorepo.Packages) == 0 {
		b.WriteString("Single package at repository root.\n")
		return
	}

	b.WriteString("| Package | Path | Type | Language |\n")
	b.WriteString("|---------|------|------|----------|\n")
	for _, pkg := range m.Monorepo.Packages {
		ptype := pkg.Type
		if ptype == "" {
			ptype = "-"
		}
		lang := pkg.Language
		if lang == "" {
			lang = "-"
		}
		b.WriteString(fmt.Sprintf("| %s | `%s` | %s | %s |\n", pkg.Name, pkg.Path, ptype, lang))
	}
}

func writeCommands(b *strings.Builder, m *model.RepoModel) {
	if len(m.BuildSystems) == 0 {
		b.WriteString("No build systems detected.\n")
		return
	}

	b.WriteString("### Quick Reference\n\n")
	b.WriteString("| Action | Command |\n")
	b.WriteString("|--------|---------|\n")

	// Collect all unique actions across build systems, in preferred order
	actions := []string{"install", "build", "test", "lint", "format", "dev", "start", "typecheck", "check"}

	written := map[string]bool{}
	for _, action := range actions {
		for _, bs := range m.BuildSystems {
			if cmd, ok := bs.Commands[action]; ok && !written[action] {
				b.WriteString(fmt.Sprintf("| %s | `%s` |\n", action, cmd))
				written[action] = true
			}
		}
	}

	// Write remaining commands not in the preferred order
	for _, bs := range m.BuildSystems {
		for action, cmd := range bs.Commands {
			if !written[action] {
				b.WriteString(fmt.Sprintf("| %s | `%s` |\n", action, cmd))
				written[action] = true
			}
		}
	}

	// Test frameworks
	if len(m.TestFrameworks) > 0 {
		b.WriteString("\n### Test Frameworks\n\n")
		for _, tf := range m.TestFrameworks {
			if tf.Command != "" {
				b.WriteString(fmt.Sprintf("- **%s**: `%s`", tf.Framework, tf.Command))
				if tf.ConfigFile != "" {
					b.WriteString(fmt.Sprintf(" (config: `%s`)", tf.ConfigFile))
				}
				b.WriteString("\n")
			}
		}
	}

	// Wrapper scripts
	b.WriteString("\n### Agent Scripts\n\n")
	b.WriteString("Use these wrapper scripts for deterministic, machine-readable output:\n\n")
	b.WriteString("- `scripts/agent-test` — run tests with structured output\n")
	b.WriteString("- `scripts/agent-lint` — run linter with structured output\n")
	b.WriteString("- `scripts/agent-build` — run build and capture results\n")
}

func writeConstraints(b *strings.Builder, m *model.RepoModel, answers *model.InterviewAnswers) {
	if len(m.Conventions) == 0 && (answers == nil || len(answers.Answers) == 0) {
		b.WriteString("No specific conventions detected.\n")
		return
	}

	b.WriteString("### Do\n\n")
	for _, c := range m.Conventions {
		switch c.Type {
		case "formatter":
			b.WriteString(fmt.Sprintf("- **Use %s** for formatting", c.Tool))
			if c.ConfigFile != "" {
				b.WriteString(fmt.Sprintf(" (config: `%s`)", c.ConfigFile))
			}
			b.WriteString("\n")
		case "linter":
			b.WriteString(fmt.Sprintf("- **Run %s** before committing", c.Tool))
			if c.ConfigFile != "" {
				b.WriteString(fmt.Sprintf(" (config: `%s`)", c.ConfigFile))
			}
			b.WriteString("\n")
		case "dep_constraint":
			b.WriteString(fmt.Sprintf("- **Respect dependency constraints** enforced by %s (`%s`)\n", c.Tool, c.ConfigFile))
		}
	}

	b.WriteString("\n### Don't\n\n")
	b.WriteString("- Don't bypass linter rules without team discussion\n")
	b.WriteString("- Don't add new dependencies without checking for existing alternatives\n")

	if answers != nil {
		if constraints, ok := answers.Answers["constraints"]; ok && constraints != "" {
			b.WriteString(fmt.Sprintf("- %s\n", constraints))
		}
	}
}

func writeSourcesOfTruth(b *strings.Builder, m *model.RepoModel) {
	b.WriteString("These files are the authoritative source for their respective concerns:\n\n")

	for _, ci := range m.CISystems {
		b.WriteString(fmt.Sprintf("- **CI configuration**: [`%s`](%s)\n", ci.ConfigFile, ci.ConfigFile))
	}

	for _, c := range m.Conventions {
		if c.ConfigFile != "" {
			b.WriteString(fmt.Sprintf("- **%s config (%s)**: [`%s`](%s)\n", c.Type, c.Tool, c.ConfigFile, c.ConfigFile))
		}
	}

	// Check for ADRs
	adrDirs := []string{"docs/adr", "docs/decisions", "adr", "doc/adr"}
	for _, dir := range adrDirs {
		if _, err := os.Stat(filepath.Join(m.Root, dir)); err == nil {
			b.WriteString(fmt.Sprintf("- **Architecture Decision Records**: [`%s/`](%s/)\n", dir, dir))
			break
		}
	}
}

func writeScopedAgentsMD(m *model.RepoModel, answers *model.InterviewAnswers, result *Result) error {
	if len(m.Monorepo.Packages) == 0 {
		return nil
	}

	// Only generate scoped docs for the top N most significant packages
	maxScoped := 10
	count := 0

	for _, pkg := range m.Monorepo.Packages {
		if count >= maxScoped {
			break
		}

		// Skip test-only packages
		if pkg.Type == "test" {
			continue
		}

		pkgDir := filepath.Join(m.Root, pkg.Path)
		if _, err := os.Stat(pkgDir); err != nil {
			continue
		}

		var b strings.Builder
		b.WriteString(fmt.Sprintf("# AGENTS.md — %s\n\n", pkg.Name))

		if pkg.Type != "" {
			b.WriteString(fmt.Sprintf("**Type**: %s\n", pkg.Type))
		}
		if pkg.Language != "" {
			b.WriteString(fmt.Sprintf("**Language**: %s\n\n", pkg.Language))
		}

		// Check for local package.json or go.mod for commands
		localPkg, err := readLocalPackageJSON(filepath.Join(pkgDir, "package.json"))
		if err == nil && localPkg != nil {
			b.WriteString("## Commands\n\n")
			b.WriteString("| Action | Command |\n")
			b.WriteString("|--------|---------|\n")
			for _, script := range []string{"build", "test", "lint", "dev", "start"} {
				if _, ok := localPkg[script]; ok {
					b.WriteString(fmt.Sprintf("| %s | `npm run %s` |\n", script, script))
				}
			}
			b.WriteString("\n")
		}

		b.WriteString("## Notes\n\n")
		b.WriteString("<!-- Add package-specific gotchas, constraints, and pointers here -->\n")

		path := filepath.Join(pkgDir, "AGENTS.md")
		// Don't overwrite existing scoped AGENTS.md
		if _, err := os.Stat(path); err == nil {
			continue
		}

		if err := writeFile(path, b.String()); err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("failed to write %s/AGENTS.md: %v", pkg.Path, err))
			continue
		}
		result.FilesCreated = append(result.FilesCreated, filepath.Join(pkg.Path, "AGENTS.md"))
		count++
	}

	return nil
}

func readLocalPackageJSON(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil, err
	}
	return pkg.Scripts, nil
}

func writeScripts(m *model.RepoModel, result *Result) error {
	scriptsDir := filepath.Join(m.Root, "scripts")

	// Determine commands
	testCmd := ""
	lintCmd := ""
	buildCmd := ""

	for _, bs := range m.BuildSystems {
		if cmd, ok := bs.Commands["test"]; ok && testCmd == "" {
			testCmd = cmd
		}
		if cmd, ok := bs.Commands["lint"]; ok && lintCmd == "" {
			lintCmd = cmd
		}
		if cmd, ok := bs.Commands["build"]; ok && buildCmd == "" {
			buildCmd = cmd
		}
	}

	// Fallback to test framework commands
	if testCmd == "" {
		for _, tf := range m.TestFrameworks {
			if tf.Command != "" {
				testCmd = tf.Command
				break
			}
		}
	}

	scripts := []struct {
		name    string
		command string
		desc    string
	}{
		{"agent-test", testCmd, "Run tests"},
		{"agent-lint", lintCmd, "Run linter"},
		{"agent-build", buildCmd, "Run build"},
	}

	for _, s := range scripts {
		if s.command == "" {
			result.Warnings = append(result.Warnings, fmt.Sprintf("no command found for %s — script will be a stub", s.name))
			s.command = fmt.Sprintf("echo 'No %s command configured. Update this script or AGENTS.md.' && exit 1", s.desc)
		}

		content := GenerateScript(s.name, s.command, s.desc)
		path := filepath.Join(scriptsDir, s.name)
		if err := writeFile(path, content); err != nil {
			return err
		}
		if err := os.Chmod(path, 0o755); err != nil {
			return err
		}
		result.FilesCreated = append(result.FilesCreated, filepath.Join("scripts", s.name))
	}

	return nil
}

// GenerateScript produces the shell script content for a named wrapper script.
func GenerateScript(name, command, desc string) string {
	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\n")
	b.WriteString(fmt.Sprintf("# %s — %s\n", name, desc))
	b.WriteString("# Generated by repo-harness. Edit as needed.\n")
	b.WriteString("set -euo pipefail\n\n")
	b.WriteString("SCRIPT_DIR=\"$(cd \"$(dirname \"${BASH_SOURCE[0]}\")\" && pwd)\"\n")
	b.WriteString("REPO_ROOT=\"$(cd \"$SCRIPT_DIR/..\" && pwd)\"\n")
	b.WriteString("cd \"$REPO_ROOT\"\n\n")
	b.WriteString(fmt.Sprintf("echo \"[%s] Running: %s\"\n", name, command))
	b.WriteString(fmt.Sprintf("exec %s \"$@\"\n", command))
	return b.String()
}

func writeTrackingArtifacts(m *model.RepoModel, result *Result) error {
	agentDir := filepath.Join(m.Root, "agent")

	// feature_status.json
	status := []model.FeatureStatus{}
	statusJSON, err := json.MarshalIndent(status, "", "  ")
	if err != nil {
		return err
	}
	statusPath := filepath.Join(agentDir, "feature_status.json")
	// Don't overwrite existing
	if _, err := os.Stat(statusPath); err != nil {
		if err := writeFile(statusPath, string(statusJSON)+"\n"); err != nil {
			return err
		}
		result.FilesCreated = append(result.FilesCreated, "agent/feature_status.json")
	}

	// progress.md
	progressPath := filepath.Join(agentDir, "progress.md")
	if _, err := os.Stat(progressPath); err != nil {
		var b strings.Builder
		b.WriteString("# Agent Progress Log\n\n")
		b.WriteString(fmt.Sprintf("## %s — Initial Bootstrap\n\n", time.Now().UTC().Format("2006-01-02 15:04 UTC")))
		b.WriteString("- Harness artifacts generated by `repo-harness bootstrap`\n")
		b.WriteString("- See `AGENTS.md` for commands and constraints\n")
		b.WriteString("- See `agent/feature_status.json` for feature tracking\n")
		if err := writeFile(progressPath, b.String()); err != nil {
			return err
		}
		result.FilesCreated = append(result.FilesCreated, "agent/progress.md")
	}

	return nil
}

func writeRepoModel(m *model.RepoModel, harnessDir string, result *Result) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(harnessDir, "repo_model.json")
	if err := writeFile(path, string(data)+"\n"); err != nil {
		return err
	}
	result.FilesCreated = append(result.FilesCreated, ".repo-harness/repo_model.json")
	return nil
}

func writeInterviewAnswers(answers *model.InterviewAnswers, harnessDir string, result *Result) error {
	data, err := json.MarshalIndent(answers, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(harnessDir, "interview_answers.json")
	if err := writeFile(path, string(data)+"\n"); err != nil {
		return err
	}
	result.FilesCreated = append(result.FilesCreated, ".repo-harness/interview_answers.json")
	return nil
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}
