package remediation

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/generator"
	"github.com/pmiddleton/repo-harness/internal/model"
)

// applyScriptFixes rewrites stub scripts using generator.GenerateScript.
func applyScriptFixes(root string, input json.RawMessage) ([]Fix, error) {
	var data struct {
		Scripts []struct {
			Name    string `json:"name"`
			Command string `json:"command"`
		} `json:"scripts"`
	}
	if err := json.Unmarshal(input, &data); err != nil {
		return nil, fmt.Errorf("parsing fix_scripts input: %w", err)
	}

	var fixes []Fix
	for _, s := range data.Scripts {
		desc := scriptDesc(s.Name)
		content := generator.GenerateScript(s.Name, s.Command, desc)

		scriptsDir := filepath.Join(root, "scripts")
		if err := os.MkdirAll(scriptsDir, 0o755); err != nil {
			return fixes, err
		}

		path := filepath.Join(scriptsDir, s.Name)
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			return fixes, err
		}

		fixes = append(fixes, Fix{
			Dimension:    "Script coverage",
			Description:  fmt.Sprintf("replaced stub %s with: %s", s.Name, s.Command),
			FilesChanged: []string{filepath.Join("scripts", s.Name)},
		})
	}

	return fixes, nil
}

func scriptDesc(name string) string {
	switch name {
	case "agent-test":
		return "Run tests"
	case "agent-lint":
		return "Run linter"
	case "agent-build":
		return "Run build"
	default:
		return "Run " + name
	}
}

// applyReferenceFixes inserts config file references into the Sources of Truth section of AGENTS.md.
func applyReferenceFixes(root string, input json.RawMessage) ([]Fix, error) {
	var data struct {
		References []struct {
			ConfigFile  string `json:"config_file"`
			Description string `json:"description"`
		} `json:"references"`
	}
	if err := json.Unmarshal(input, &data); err != nil {
		return nil, fmt.Errorf("parsing fix_references input: %w", err)
	}

	if len(data.References) == 0 {
		return nil, nil
	}

	agentsPath := filepath.Join(root, "AGENTS.md")
	content, err := os.ReadFile(agentsPath)
	if err != nil {
		return nil, fmt.Errorf("reading AGENTS.md: %w", err)
	}

	text := string(content)
	var newLines strings.Builder
	for _, ref := range data.References {
		newLines.WriteString(fmt.Sprintf("- **%s**: [`%s`](%s)\n", ref.Description, ref.ConfigFile, ref.ConfigFile))
	}

	// Find the "Sources of Truth" section and append references
	marker := "## Sources of Truth"
	idx := strings.Index(text, marker)
	if idx == -1 {
		// No Sources of Truth section — append one
		text += "\n" + marker + "\n\n" +
			"These files are the authoritative source for their respective concerns:\n\n" +
			newLines.String()
	} else {
		// Find the end of the section (next ## heading or end of file)
		rest := text[idx+len(marker):]
		nextSection := strings.Index(rest, "\n## ")
		if nextSection == -1 {
			// Append at end of file
			text = strings.TrimRight(text, "\n") + "\n" + newLines.String()
		} else {
			// Insert before the next section
			insertPoint := idx + len(marker) + nextSection
			text = text[:insertPoint] + newLines.String() + "\n" + text[insertPoint:]
		}
	}

	if err := os.WriteFile(agentsPath, []byte(text), 0o644); err != nil {
		return nil, err
	}

	changedFiles := []string{"AGENTS.md"}
	var descriptions []string
	for _, ref := range data.References {
		descriptions = append(descriptions, ref.ConfigFile)
	}

	return []Fix{{
		Dimension:    "Reference quality",
		Description:  fmt.Sprintf("added references: %s", strings.Join(descriptions, ", ")),
		FilesChanged: changedFiles,
	}}, nil
}

// applyAmbiguityFixes merges answers into .repo-harness/interview_answers.json.
func applyAmbiguityFixes(root string, input json.RawMessage) ([]Fix, error) {
	var data struct {
		Answers []struct {
			Key    string `json:"key"`
			Answer string `json:"answer"`
		} `json:"answers"`
	}
	if err := json.Unmarshal(input, &data); err != nil {
		return nil, fmt.Errorf("parsing fix_ambiguities input: %w", err)
	}

	if len(data.Answers) == 0 {
		return nil, nil
	}

	answersPath := filepath.Join(root, ".repo-harness", "interview_answers.json")

	// Load existing answers
	var existing model.InterviewAnswers
	if existingData, err := os.ReadFile(answersPath); err == nil {
		json.Unmarshal(existingData, &existing)
	}
	if existing.Answers == nil {
		existing.Answers = make(map[string]string)
	}

	var keys []string
	for _, a := range data.Answers {
		existing.Answers[a.Key] = a.Answer
		keys = append(keys, a.Key)
	}

	outData, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(filepath.Dir(answersPath), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(answersPath, append(outData, '\n'), 0o644); err != nil {
		return nil, err
	}

	return []Fix{{
		Dimension:    "Ambiguity resolution",
		Description:  fmt.Sprintf("resolved %d ambiguities: %s", len(keys), strings.Join(keys, ", ")),
		FilesChanged: []string{".repo-harness/interview_answers.json"},
	}}, nil
}

// applyMonorepoFixes creates scoped AGENTS.md files for uncovered packages.
func applyMonorepoFixes(root string, input json.RawMessage) ([]Fix, error) {
	var data struct {
		Docs []struct {
			PackageName string `json:"package_name"`
			PackagePath string `json:"package_path"`
			Content     string `json:"content"`
		} `json:"docs"`
	}
	if err := json.Unmarshal(input, &data); err != nil {
		return nil, fmt.Errorf("parsing fix_monorepo_docs input: %w", err)
	}

	var fixes []Fix
	for _, doc := range data.Docs {
		pkgDir := filepath.Join(root, doc.PackagePath)
		if err := os.MkdirAll(pkgDir, 0o755); err != nil {
			return fixes, err
		}

		agentsPath := filepath.Join(pkgDir, "AGENTS.md")
		// Don't overwrite existing
		if _, err := os.Stat(agentsPath); err == nil {
			continue
		}

		if err := os.WriteFile(agentsPath, []byte(doc.Content), 0o644); err != nil {
			return fixes, err
		}

		fixes = append(fixes, Fix{
			Dimension:    "Monorepo coverage",
			Description:  fmt.Sprintf("created scoped AGENTS.md for %s", doc.PackageName),
			FilesChanged: []string{filepath.Join(doc.PackagePath, "AGENTS.md")},
		})
	}

	return fixes, nil
}

// applyCommandFixes updates scripts that map to the fixed commands.
func applyCommandFixes(root string, input json.RawMessage) ([]Fix, error) {
	var data struct {
		Entries []struct {
			Scope   string `json:"scope"`
			Action  string `json:"action"`
			Command string `json:"command"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(input, &data); err != nil {
		return nil, fmt.Errorf("parsing fix_commands input: %w", err)
	}

	var fixes []Fix

	// Map actions to script names
	actionToScript := map[string]string{
		"test":  "agent-test",
		"lint":  "agent-lint",
		"build": "agent-build",
	}

	for _, entry := range data.Entries {
		// For root-scope commands, update the corresponding agent script if it exists
		if entry.Scope == "root" {
			if scriptName, ok := actionToScript[entry.Action]; ok {
				scriptPath := filepath.Join(root, "scripts", scriptName)
				if data, err := os.ReadFile(scriptPath); err == nil {
					content := string(data)
					// Only rewrite if the current script is a stub
					if isStubScript(content) {
						desc := scriptDesc(scriptName)
						newContent := generator.GenerateScript(scriptName, entry.Command, desc)
						if err := os.WriteFile(scriptPath, []byte(newContent), 0o755); err != nil {
							return fixes, err
						}
						fixes = append(fixes, Fix{
							Dimension:    "Command coverage",
							Description:  fmt.Sprintf("updated %s with command: %s", scriptName, entry.Command),
							FilesChanged: []string{filepath.Join("scripts", scriptName)},
						})
					}
				}
			}
		}

		fixes = append(fixes, Fix{
			Dimension:    "Command coverage",
			Description:  fmt.Sprintf("identified %s command for %s: %s", entry.Action, entry.Scope, entry.Command),
			FilesChanged: nil,
		})
	}

	return fixes, nil
}

// isStubScript detects the generator's stub pattern (mirrors scorer logic).
func isStubScript(content string) bool {
	return strings.Contains(content, "No ") &&
		strings.Contains(content, "command configured") &&
		strings.Contains(content, "exit 1")
}
