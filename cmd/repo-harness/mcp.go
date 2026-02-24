package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/pmiddleton/repo-harness/internal/inference"
	"github.com/pmiddleton/repo-harness/internal/interview"
	"github.com/pmiddleton/repo-harness/internal/generator"
	"github.com/pmiddleton/repo-harness/internal/maintainer"
	"github.com/pmiddleton/repo-harness/internal/remediation"
	"github.com/pmiddleton/repo-harness/internal/scanner"
	"github.com/pmiddleton/repo-harness/internal/scorer"
	"github.com/pmiddleton/repo-harness/internal/validator"
	"github.com/spf13/cobra"
)

func mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Start MCP server on stdio (for Claude Code integration)",
		RunE: func(cmd *cobra.Command, args []string) error {
			s := server.NewMCPServer(
				"repo-harness",
				version,
				server.WithToolCapabilities(true),
				server.WithRecovery(),
			)

			// repo_scan
			s.AddTool(
				mcp.NewTool("repo_scan",
					mcp.WithDescription("Scan a repository and return its structural model (languages, build systems, test frameworks, CI, conventions, monorepo packages)."),
					mcp.WithString("path", mcp.Required(), mcp.Description("Path to the repository root")),
				),
				handleRepoScan,
			)

			// repo_score
			s.AddTool(
				mcp.NewTool("repo_score",
					mcp.WithDescription("Score the effectiveness of generated harness artifacts (0-100 across 7 dimensions)."),
					mcp.WithString("path", mcp.Required(), mcp.Description("Path to the repository root")),
				),
				handleRepoScore,
			)

			// repo_bootstrap
			s.AddTool(
				mcp.NewTool("repo_bootstrap",
					mcp.WithDescription("Run the full bootstrap pipeline: scan → infer → interview → generate → validate → score → remediate. Always runs non-interactive."),
					mcp.WithString("path", mcp.Required(), mcp.Description("Path to the repository root")),
					mcp.WithNumber("min_score", mcp.Description("Minimum acceptable score (0-100, default 60)")),
					mcp.WithBoolean("skip_inference", mcp.Description("Skip LLM inference (deterministic output only)")),
				),
				handleRepoBootstrap,
			)

			// repo_check
			s.AddTool(
				mcp.NewTool("repo_check",
					mcp.WithDescription("Check if harness artifacts are in sync with the repository (drift detection)."),
					mcp.WithString("path", mcp.Required(), mcp.Description("Path to the repository root")),
				),
				handleRepoCheck,
			)

			// repo_remediate
			s.AddTool(
				mcp.NewTool("repo_remediate",
					mcp.WithDescription("Attempt to fix scoring deficiencies using LLM-powered remediation."),
					mcp.WithString("path", mcp.Required(), mcp.Description("Path to the repository root")),
				),
				handleRepoRemediate,
			)

			return server.ServeStdio(s)
		},
	}
}

func handleRepoScan(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path, err := requiredString(request, "path")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	m, err := scanner.Scan(path)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("scan failed: %v", err)), nil
	}

	return jsonResult(m)
}

func handleRepoScore(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path, err := requiredString(request, "path")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	result, err := scorer.Score(path)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("scoring failed: %v", err)), nil
	}

	return jsonResult(result)
}

func handleRepoBootstrap(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path, err := requiredString(request, "path")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	minScore := 60
	if v, ok := request.GetArguments()["min_score"]; ok {
		if f, ok := v.(float64); ok {
			minScore = int(f)
		}
	}

	skipInference := false
	if v, ok := request.GetArguments()["skip_inference"]; ok {
		if b, ok := v.(bool); ok {
			skipInference = b
		}
	}

	// Phase 1: Scan
	m, err := scanner.Scan(path)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("scan failed: %v", err)), nil
	}

	// Phase 2: LLM Inference (optional)
	var infResult *inference.Result
	cfg := inference.Config{} // uses env vars for auth
	if !skipInference {
		files := inference.SelectFiles(m.Root, m)
		infResult, err = inference.Infer(ctx, m, files, cfg)
		if err != nil {
			infResult = nil // continue without inference
		}
	}

	// Phase 3: Interview (always non-interactive in MCP)
	answers := interview.RunNonInteractive(m)

	// Phase 4: Generate
	genResult, err := generator.Generate(m, answers, infResult)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("generation failed: %v", err)), nil
	}

	// Phase 5: Validate
	valResult, err := validator.Validate(m)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("validation failed: %v", err)), nil
	}

	// Phase 6: Score
	scoreResult, err := scorer.Score(path)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("scoring failed: %v", err)), nil
	}

	// Phase 7: Remediation (if needed and LLM available)
	var remResult *remediation.Result
	if scoreResult.Total < minScore && !skipInference {
		const maxAttempts = 2
		for attempt := 1; attempt <= maxAttempts; attempt++ {
			r, remErr := remediation.Remediate(ctx, path, scoreResult, m, cfg)
			if remErr != nil {
				break
			}

			newScore, scoreErr := scorer.Score(path)
			if scoreErr != nil {
				break
			}

			r.ScoreAfter = newScore.Total
			remResult = r
			scoreResult = newScore
			if scoreResult.Total >= minScore {
				break
			}
		}
	}

	if scoreResult.Total < minScore {
		removeGeneratedArtifacts(path, genResult)
		return mcp.NewToolResultError(fmt.Sprintf("bootstrap scored %d/%d (minimum: %d) — artifacts removed", scoreResult.Total, scoreResult.MaxScore, minScore)), nil
	}

	result := map[string]any{
		"files_created": genResult.FilesCreated,
		"files_updated": genResult.FilesUpdated,
		"warnings":      genResult.Warnings,
		"validation":    valResult,
		"score":         scoreResult,
	}
	if remResult != nil {
		result["remediation"] = remResult
	}

	return jsonResult(result)
}

func handleRepoCheck(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path, err := requiredString(request, "path")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	report, err := maintainer.Check(path)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("check failed: %v", err)), nil
	}

	return jsonResult(report)
}

func handleRepoRemediate(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	path, err := requiredString(request, "path")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	// Score first
	scoreResult, err := scorer.Score(path)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("scoring failed: %v", err)), nil
	}

	// Scan for model
	m, err := scanner.Scan(path)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("scan failed: %v", err)), nil
	}

	cfg := inference.Config{} // uses env vars for auth
	result, err := remediation.Remediate(ctx, path, scoreResult, m, cfg)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("remediation failed: %v", err)), nil
	}

	// Re-score
	newScore, err := scorer.Score(path)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("re-scoring failed: %v", err)), nil
	}
	result.ScoreAfter = newScore.Total

	return jsonResult(result)
}

// requiredString extracts a required string argument from the request.
func requiredString(request mcp.CallToolRequest, key string) (string, error) {
	args := request.GetArguments()
	v, ok := args[key]
	if !ok {
		return "", fmt.Errorf("missing required parameter: %s", key)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("parameter %s must be a string", key)
	}
	return s, nil
}

// jsonResult marshals a value to JSON and returns it as a tool result.
func jsonResult(v any) (*mcp.CallToolResult, error) {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("JSON marshal error: %v", err)), nil
	}
	return mcp.NewToolResultText(string(data)), nil
}
