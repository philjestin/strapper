package inference

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/vertex"
	"github.com/pmiddleton/repo-harness/internal/model"
)

// Result holds the structured output from the LLM inference.
type Result struct {
	ArchitectureSummary string            `json:"architecture_summary"`
	CommandMatrix       []CommandEntry     `json:"command_matrix"`
	Risks               []Risk             `json:"risks"`
	Constraints         []InferredConstraint `json:"constraints"`
}

// CommandEntry is a scope-specific set of commands inferred by the LLM.
type CommandEntry struct {
	Scope  string `json:"scope"`
	Build  string `json:"build,omitempty"`
	Test   string `json:"test,omitempty"`
	Lint   string `json:"lint,omitempty"`
	Format string `json:"format,omitempty"`
	Dev    string `json:"dev,omitempty"`
}

// Risk is an ambiguity or potential issue identified by the LLM.
type Risk struct {
	Category    string `json:"category"`
	Description string `json:"description"`
	Severity    string `json:"severity"` // "low" | "medium" | "high"
	Suggestion  string `json:"suggestion,omitempty"`
}

// InferredConstraint is an architectural rule the LLM infers from the codebase.
type InferredConstraint struct {
	Rule        string `json:"rule"`
	Rationale   string `json:"rationale"`
	Enforceable bool   `json:"enforceable"`
	Enforcement string `json:"enforcement,omitempty"` // how to enforce mechanically
}

// Config controls inference behavior.
type Config struct {
	APIKey     string // Anthropic API key (defaults to ANTHROPIC_API_KEY env)
	Model      string // model to use (defaults to claude-sonnet-4-5)
	Vertex     bool   // use Vertex AI with Google Cloud auth
	GCPProject string // GCP project ID (required when Vertex is true)
	GCPRegion  string // GCP region (required when Vertex is true, e.g. "us-east5")
}

// Infer runs LLM-assisted architecture inference on the repo model.
func Infer(ctx context.Context, m *model.RepoModel, files []SelectedFile, cfg Config) (*Result, error) {
	// Build client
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

	// Build the user message with repo context
	prompt := buildPrompt(m, files)

	// Define tools for structured output
	tools := buildTools()

	// Force the model to use our tools
	message, err := client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     modelID,
		MaxTokens: 8192,
		Temperature: anthropic.Float(0),
		System: []anthropic.TextBlockParam{
			{Text: systemPrompt},
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(prompt)),
		},
		Tools:      tools,
		ToolChoice: anthropic.ToolChoiceUnionParam{OfAny: &anthropic.ToolChoiceAnyParam{}},
	})
	if err != nil {
		return nil, fmt.Errorf("anthropic API call failed: %w", err)
	}

	// Parse tool use blocks from response
	return parseResponse(message)
}

const systemPrompt = `You are a repository architecture analyzer. Given a repository's structural model (JSON) and representative source files, you analyze the codebase and produce structured findings.

Your analysis must be:
- Grounded in the provided files and metadata only — never hallucinate details
- Focused on what an AI coding agent needs to know to work effectively in this repo
- Precise about commands (exact CLI invocations, not approximations)
- Honest about uncertainty — flag things you can't determine from the provided context

You MUST call the provided tools to report your findings. Call each tool exactly once.`

func buildPrompt(m *model.RepoModel, files []SelectedFile) string {
	var b strings.Builder

	b.WriteString("# Repository Analysis Request\n\n")

	// Repo model as JSON
	b.WriteString("## Structural Model (from deterministic scan)\n\n```json\n")
	modelJSON, _ := json.MarshalIndent(m, "", "  ")
	b.WriteString(string(modelJSON))
	b.WriteString("\n```\n\n")

	// Selected files
	if len(files) > 0 {
		b.WriteString("## Representative Files\n\n")
		for _, f := range files {
			fmt.Fprintf(&b, "### `%s`\n\n```\n%s\n```\n\n", f.RelPath, f.Content)
		}
	}

	b.WriteString("## Instructions\n\n")
	b.WriteString("Analyze this repository and call ALL of the following tools:\n\n")
	b.WriteString("1. `report_architecture` — high-level architecture summary\n")
	b.WriteString("2. `report_commands` — verified command matrix per scope\n")
	b.WriteString("3. `report_risks` — ambiguities, conflicts, and risks\n")
	b.WriteString("4. `report_constraints` — inferred architectural rules and boundaries\n\n")
	b.WriteString("Base your analysis ONLY on the provided structural model and file contents. If you're uncertain about something, flag it as a risk rather than guessing.\n")

	return b.String()
}

func buildTools() []anthropic.ToolUnionParam {
	return []anthropic.ToolUnionParam{
		{OfTool: &anthropic.ToolParam{
			Name:        "report_architecture",
			Description: anthropic.String("Report a high-level architecture summary of the repository. Describe the systems, domains, data flow, and how the pieces fit together. This should be 3-8 sentences that give an AI coding agent the mental model needed to work in this codebase."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"summary": map[string]any{
						"type":        "string",
						"description": "High-level architecture summary in markdown. Describe systems, domains, data flow, key patterns.",
					},
				},
				Required: []string{"summary"},
			},
		}},
		{OfTool: &anthropic.ToolParam{
			Name:        "report_commands",
			Description: anthropic.String("Report the canonical commands for building, testing, linting, formatting, and running the project. Group by scope (root or package name). Only include commands you're confident about based on the scan data and file contents."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"entries": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"scope":  map[string]any{"type": "string", "description": "Package name or 'root' for repo-wide commands"},
								"build":  map[string]any{"type": "string", "description": "Build command"},
								"test":   map[string]any{"type": "string", "description": "Test command"},
								"lint":   map[string]any{"type": "string", "description": "Lint command"},
								"format": map[string]any{"type": "string", "description": "Format command"},
								"dev":    map[string]any{"type": "string", "description": "Dev/watch command"},
							},
							"required": []string{"scope"},
						},
						"description": "Command entries grouped by scope",
					},
				},
				Required: []string{"entries"},
			},
		}},
		{OfTool: &anthropic.ToolParam{
			Name:        "report_risks",
			Description: anthropic.String("Report ambiguities, conflicts, and risks found in the repository setup. These are things that could cause confusion or failures for an AI coding agent."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"risks": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"category":    map[string]any{"type": "string", "description": "Category: 'build', 'test', 'convention', 'architecture', 'ci', 'dependency'"},
								"description": map[string]any{"type": "string", "description": "Clear description of the risk or ambiguity"},
								"severity":    map[string]any{"type": "string", "enum": []string{"low", "medium", "high"}, "description": "Impact severity"},
								"suggestion":  map[string]any{"type": "string", "description": "Suggested resolution or clarification to seek"},
							},
							"required": []string{"category", "description", "severity"},
						},
						"description": "List of identified risks and ambiguities",
					},
				},
				Required: []string{"risks"},
			},
		}},
		{OfTool: &anthropic.ToolParam{
			Name:        "report_constraints",
			Description: anthropic.String("Report inferred architectural constraints and rules. These are patterns, boundaries, or conventions visible in the code structure that should be respected."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"constraints": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"rule":        map[string]any{"type": "string", "description": "The constraint or rule, stated as an imperative (e.g., 'Do not import from internal/ outside of cmd/')"},
								"rationale":   map[string]any{"type": "string", "description": "Why this constraint exists based on observed patterns"},
								"enforceable": map[string]any{"type": "boolean", "description": "Whether this can be mechanically enforced via a linter/test"},
								"enforcement": map[string]any{"type": "string", "description": "How to enforce this mechanically, if possible"},
							},
							"required": []string{"rule", "rationale", "enforceable"},
						},
						"description": "List of inferred architectural constraints",
					},
				},
				Required: []string{"constraints"},
			},
		}},
	}
}

func parseResponse(msg *anthropic.Message) (*Result, error) {
	result := &Result{}

	for _, block := range msg.Content {
		toolUse := block.AsToolUse()
		if toolUse.Name == "" {
			continue
		}

		switch toolUse.Name {
		case "report_architecture":
			var input struct {
				Summary string `json:"summary"`
			}
			if err := json.Unmarshal(toolUse.Input, &input); err != nil {
				return nil, fmt.Errorf("parsing report_architecture: %w", err)
			}
			result.ArchitectureSummary = input.Summary

		case "report_commands":
			var input struct {
				Entries []CommandEntry `json:"entries"`
			}
			if err := json.Unmarshal(toolUse.Input, &input); err != nil {
				return nil, fmt.Errorf("parsing report_commands: %w", err)
			}
			result.CommandMatrix = input.Entries

		case "report_risks":
			var input struct {
				Risks []Risk `json:"risks"`
			}
			if err := json.Unmarshal(toolUse.Input, &input); err != nil {
				return nil, fmt.Errorf("parsing report_risks: %w", err)
			}
			result.Risks = input.Risks

		case "report_constraints":
			var input struct {
				Constraints []InferredConstraint `json:"constraints"`
			}
			if err := json.Unmarshal(toolUse.Input, &input); err != nil {
				return nil, fmt.Errorf("parsing report_constraints: %w", err)
			}
			result.Constraints = input.Constraints
		}
	}

	return result, nil
}
