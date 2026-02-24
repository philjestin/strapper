package remediation

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/vertex"
	"github.com/pmiddleton/repo-harness/internal/inference"
	"github.com/pmiddleton/repo-harness/internal/model"
)

// Result captures the outcome of a remediation attempt.
type Result struct {
	Attempt      int   `json:"attempt"`
	FixesApplied []Fix `json:"fixes_applied"`
	ScoreBefore  int   `json:"score_before"`
	ScoreAfter   int   `json:"score_after"`
}

// Fix describes a single remediation action that was applied.
type Fix struct {
	Dimension    string   `json:"dimension"`
	Description  string   `json:"description"`
	FilesChanged []string `json:"files_changed"`
}

// deficiency represents a specific gap identified from scoring.
type deficiency struct {
	Dimension string
	Detail    string
}

// Remediate attempts to fix scoring deficiencies by calling the LLM for guidance
// and applying the suggested fixes to disk.
func Remediate(ctx context.Context, root string, scoreResult *model.ScoreResult, m *model.RepoModel, cfg inference.Config) (*Result, error) {
	deficiencies := collectDeficiencies(scoreResult)
	if len(deficiencies) == 0 {
		return &Result{
			Attempt:     1,
			ScoreBefore: scoreResult.Total,
			ScoreAfter:  scoreResult.Total,
		}, nil
	}

	prompt := buildRemediationPrompt(root, m, deficiencies)
	tools := buildRemediationTools()

	// Build client (same pattern as inference.go)
	opts := []option.RequestOption{}
	if cfg.Vertex {
		if cfg.GCPProject == "" {
			cfg.GCPProject = os.Getenv("GOOGLE_CLOUD_PROJECT")
		}
		if cfg.GCPProject == "" {
			cfg.GCPProject = os.Getenv("ANTHROPIC_VERTEX_PROJECT_ID")
		}
		if cfg.GCPProject == "" {
			return nil, fmt.Errorf("--gcp-project is required when using --vertex (or set GOOGLE_CLOUD_PROJECT / ANTHROPIC_VERTEX_PROJECT_ID)")
		}
		if cfg.GCPRegion == "" {
			cfg.GCPRegion = os.Getenv("GOOGLE_CLOUD_REGION")
		}
		if cfg.GCPRegion == "" {
			cfg.GCPRegion = os.Getenv("CLOUD_ML_REGION")
		}
		if cfg.GCPRegion == "" {
			return nil, fmt.Errorf("--gcp-region is required when using --vertex (or set GOOGLE_CLOUD_REGION / CLOUD_ML_REGION)")
		}
		opts = append(opts, vertex.WithGoogleAuth(ctx, cfg.GCPRegion, cfg.GCPProject))
	} else if cfg.APIKey != "" {
		opts = append(opts, option.WithAPIKey(cfg.APIKey))
	}
	client := anthropic.NewClient(opts...)

	modelID := anthropic.Model(cfg.Model)
	if cfg.Model == "" {
		modelID = anthropic.ModelClaudeSonnet4_5
	}

	message, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     modelID,
		MaxTokens: 8192,
		Temperature: anthropic.Float(0),
		System: []anthropic.TextBlockParam{
			{Text: remediationSystemPrompt},
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(prompt)),
		},
		Tools:      tools,
		ToolChoice: anthropic.ToolChoiceUnionParam{OfAny: &anthropic.ToolChoiceAnyParam{}},
	})
	if err != nil {
		return nil, fmt.Errorf("remediation API call failed: %w", err)
	}

	fixes, err := parseAndApplyFixes(root, message)
	if err != nil {
		return nil, fmt.Errorf("applying fixes: %w", err)
	}

	return &Result{
		Attempt:      1,
		FixesApplied: fixes,
		ScoreBefore:  scoreResult.Total,
	}, nil
}

const remediationSystemPrompt = `You are a repository harness remediation agent. You are given a scoring breakdown of generated harness artifacts (AGENTS.md files, wrapper scripts, tracking state) along with the specific deficiencies found.

Your job is to fix these deficiencies by calling the provided tools. Each tool handles a specific type of fix. Only call tools for issues you can actually fix.

Rules:
- Only fix what is broken — do not change things that are working
- Be precise with file paths and commands
- For scripts, provide the exact shell command that should be run
- For AGENTS.md references, provide the exact config file path and a description line
- For ambiguity answers, provide a clear, actionable answer`

// collectDeficiencies extracts actionable deficiency items from the score result.
// Skips "Freshness" (handled by re-scan) and "Constraint enforcement" (can't create config files).
func collectDeficiencies(scoreResult *model.ScoreResult) []deficiency {
	var result []deficiency
	for _, dim := range scoreResult.Dimensions {
		if dim.Score >= dim.MaxScore {
			continue
		}
		// Skip non-remediable dimensions
		if dim.Name == "Freshness" || dim.Name == "Constraint enforcement" {
			continue
		}
		for _, detail := range dim.Details {
			result = append(result, deficiency{
				Dimension: dim.Name,
				Detail:    detail,
			})
		}
	}
	return result
}

func buildRemediationPrompt(root string, m *model.RepoModel, deficiencies []deficiency) string {
	var b strings.Builder

	b.WriteString("# Remediation Request\n\n")

	// Score breakdown
	b.WriteString("## Deficiencies to Fix\n\n")
	for _, d := range deficiencies {
		fmt.Fprintf(&b, "- **%s**: %s\n", d.Dimension, d.Detail)
	}

	// Current AGENTS.md content
	agentsPath := filepath.Join(root, "AGENTS.md")
	if data, err := os.ReadFile(agentsPath); err == nil {
		b.WriteString("\n## Current AGENTS.md\n\n```markdown\n")
		content := string(data)
		if len(content) > 10000 {
			content = content[:10000] + "\n... (truncated)"
		}
		b.WriteString(content)
		b.WriteString("\n```\n")
	}

	// Current script contents
	scriptsDir := filepath.Join(root, "scripts")
	for _, name := range []string{"agent-test", "agent-lint", "agent-build"} {
		scriptPath := filepath.Join(scriptsDir, name)
		if data, err := os.ReadFile(scriptPath); err == nil {
			fmt.Fprintf(&b, "\n## Current scripts/%s\n\n```bash\n%s\n```\n", name, string(data))
		}
	}

	// Project files for context
	files := inference.SelectFiles(root, m)
	if len(files) > 0 {
		b.WriteString("\n## Project Files (for context)\n\n")
		for _, f := range files {
			fmt.Fprintf(&b, "### `%s`\n\n```\n%s\n```\n\n", f.RelPath, f.Content)
		}
	}

	// Repo model summary
	b.WriteString("\n## Repository Model\n\n```json\n")
	modelJSON, _ := json.MarshalIndent(m, "", "  ")
	b.WriteString(string(modelJSON))
	b.WriteString("\n```\n")

	b.WriteString("\n## Instructions\n\n")
	b.WriteString("Fix the deficiencies listed above by calling the appropriate tools. ")
	b.WriteString("Only call tools for issues you can actually address. ")
	b.WriteString("Skip deficiencies you cannot resolve.\n")

	return b.String()
}

func buildRemediationTools() []anthropic.ToolUnionParam {
	return []anthropic.ToolUnionParam{
		{OfTool: &anthropic.ToolParam{
			Name:        "fix_commands",
			Description: anthropic.String("Fix missing commands by providing the correct command for each scope and action."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"entries": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"scope":   map[string]any{"type": "string", "description": "Package name or 'root'"},
								"action":  map[string]any{"type": "string", "description": "Action name: build, test, lint, format"},
								"command": map[string]any{"type": "string", "description": "The shell command to run"},
							},
							"required": []string{"scope", "action", "command"},
						},
					},
				},
				Required: []string{"entries"},
			},
		}},
		{OfTool: &anthropic.ToolParam{
			Name:        "fix_scripts",
			Description: anthropic.String("Fix stub or missing agent scripts by providing the actual command each script should run."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"scripts": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name":    map[string]any{"type": "string", "description": "Script name: agent-test, agent-lint, or agent-build"},
								"command": map[string]any{"type": "string", "description": "The shell command the script should execute"},
							},
							"required": []string{"name", "command"},
						},
					},
				},
				Required: []string{"scripts"},
			},
		}},
		{OfTool: &anthropic.ToolParam{
			Name:        "fix_references",
			Description: anthropic.String("Fix unreferenced config files by adding them to the Sources of Truth section in AGENTS.md."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"references": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"config_file": map[string]any{"type": "string", "description": "Path to the config file (relative to repo root)"},
								"description": map[string]any{"type": "string", "description": "What this config file is for"},
							},
							"required": []string{"config_file", "description"},
						},
					},
				},
				Required: []string{"references"},
			},
		}},
		{OfTool: &anthropic.ToolParam{
			Name:        "fix_ambiguities",
			Description: anthropic.String("Resolve unresolved ambiguities by providing answers."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"answers": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"key":    map[string]any{"type": "string", "description": "Ambiguity key in format 'category:description[:30]'"},
								"answer": map[string]any{"type": "string", "description": "The resolution/answer for this ambiguity"},
							},
							"required": []string{"key", "answer"},
						},
					},
				},
				Required: []string{"answers"},
			},
		}},
		{OfTool: &anthropic.ToolParam{
			Name:        "fix_monorepo_docs",
			Description: anthropic.String("Create scoped AGENTS.md files for uncovered monorepo packages."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"docs": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"package_name": map[string]any{"type": "string", "description": "Name of the package"},
								"package_path": map[string]any{"type": "string", "description": "Path to the package (relative to repo root)"},
								"content":      map[string]any{"type": "string", "description": "Markdown content for the scoped AGENTS.md"},
							},
							"required": []string{"package_name", "package_path", "content"},
						},
					},
				},
				Required: []string{"docs"},
			},
		}},
	}
}

func parseAndApplyFixes(root string, msg *anthropic.Message) ([]Fix, error) {
	var allFixes []Fix

	for _, block := range msg.Content {
		toolUse := block.AsToolUse()
		if toolUse.Name == "" {
			continue
		}

		var fixes []Fix
		var err error

		switch toolUse.Name {
		case "fix_commands":
			fixes, err = applyCommandFixes(root, toolUse.Input)
		case "fix_scripts":
			fixes, err = applyScriptFixes(root, toolUse.Input)
		case "fix_references":
			fixes, err = applyReferenceFixes(root, toolUse.Input)
		case "fix_ambiguities":
			fixes, err = applyAmbiguityFixes(root, toolUse.Input)
		case "fix_monorepo_docs":
			fixes, err = applyMonorepoFixes(root, toolUse.Input)
		}

		if err != nil {
			return allFixes, fmt.Errorf("applying %s: %w", toolUse.Name, err)
		}
		allFixes = append(allFixes, fixes...)
	}

	return allFixes, nil
}
