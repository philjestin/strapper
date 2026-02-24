package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/generator"
	"github.com/pmiddleton/repo-harness/internal/inference"
	"github.com/pmiddleton/repo-harness/internal/interview"
	"github.com/pmiddleton/repo-harness/internal/maintainer"
	"github.com/pmiddleton/repo-harness/internal/model"
	"github.com/pmiddleton/repo-harness/internal/remediation"
	"github.com/pmiddleton/repo-harness/internal/scanner"
	"github.com/pmiddleton/repo-harness/internal/scorer"
	"github.com/pmiddleton/repo-harness/internal/validator"
	"github.com/spf13/cobra"
)

var version = "dev"

func main() {
	rootCmd := &cobra.Command{
		Use:     "repo-harness",
		Short:   "Bootstrap and maintain agent harness artifacts for repositories",
		Version: version,
	}

	rootCmd.AddCommand(scanCmd())
	rootCmd.AddCommand(inferCmd())
	rootCmd.AddCommand(bootstrapCmd())
	rootCmd.AddCommand(refreshCmd())
	rootCmd.AddCommand(checkCmd())
	rootCmd.AddCommand(learnCmd())
	rootCmd.AddCommand(scoreCmd())
	rootCmd.AddCommand(mcpCmd())

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func scanCmd() *cobra.Command {
	var outputJSON bool

	cmd := &cobra.Command{
		Use:   "scan [path]",
		Short: "Scan a repository and output its structural model",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}

			m, err := scanner.Scan(path)
			if err != nil {
				return fmt.Errorf("scan failed: %w", err)
			}

			if outputJSON {
				data, err := json.MarshalIndent(m, "", "  ")
				if err != nil {
					return err
				}
				fmt.Println(string(data))
				return nil
			}

			printScanSummary(m)
			return nil
		},
	}

	cmd.Flags().BoolVar(&outputJSON, "json", false, "Output raw JSON model")
	return cmd
}

func inferCmd() *cobra.Command {
	var (
		apiKey     string
		llmModel   string
		outputJSON bool
		useVertex  bool
		gcpProject string
		gcpRegion  string
	)

	cmd := &cobra.Command{
		Use:   "infer [path]",
		Short: "Run LLM-assisted architecture inference on a scanned repo",
		Long:  "Scans the repo, selects representative files, and uses Claude to produce an architecture summary, command matrix, risk list, and inferred constraints.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}

			// Scan first
			fmt.Println("==> Scanning repository...")
			m, err := scanner.Scan(path)
			if err != nil {
				return fmt.Errorf("scan failed: %w", err)
			}

			// Select files
			fmt.Println("==> Selecting representative files...")
			files := inference.SelectFiles(m.Root, m)
			fmt.Printf("  Selected %d files for context\n", len(files))
			for _, f := range files {
				fmt.Printf("    - %s (%d bytes)\n", f.RelPath, len(f.Content))
			}

			// Run inference
			fmt.Println("\n==> Running LLM inference...")
			cfg := inference.Config{
				APIKey:     apiKey,
				Model:      llmModel,
				Vertex:     useVertex,
				GCPProject: gcpProject,
				GCPRegion:  gcpRegion,
			}
			result, err := inference.Infer(cmd.Context(), m, files, cfg)
			if err != nil {
				return fmt.Errorf("inference failed: %w", err)
			}

			if outputJSON {
				data, err := json.MarshalIndent(result, "", "  ")
				if err != nil {
					return err
				}
				fmt.Println(string(data))
				return nil
			}

			printInferenceResult(result)
			return nil
		},
	}

	cmd.Flags().StringVar(&apiKey, "api-key", "", "Anthropic API key (defaults to ANTHROPIC_API_KEY env)")
	cmd.Flags().StringVar(&llmModel, "model", "", "Model to use (defaults to claude-sonnet-4-5)")
	cmd.Flags().BoolVar(&useVertex, "vertex", false, "Use Vertex AI with Google Cloud auth (requires gcloud auth)")
	cmd.Flags().StringVar(&gcpProject, "gcp-project", "", "GCP project ID (required with --vertex, or set GOOGLE_CLOUD_PROJECT)")
	cmd.Flags().StringVar(&gcpRegion, "gcp-region", "", "GCP region (required with --vertex, e.g. us-east5)")
	cmd.Flags().BoolVar(&outputJSON, "json", false, "Output raw JSON")
	return cmd
}

func bootstrapCmd() *cobra.Command {
	var (
		nonInteractive bool
		skipValidation bool
		skipInference  bool
		minScore       int
		apiKey         string
		llmModel       string
		useVertex      bool
		gcpProject     string
		gcpRegion      string
	)

	cmd := &cobra.Command{
		Use:   "bootstrap [path]",
		Short: "Scan repo, optionally infer architecture, interview, generate artifacts, and validate",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}

			// Phase 1: Scan
			fmt.Println("==> Scanning repository...")
			m, err := scanner.Scan(path)
			if err != nil {
				return fmt.Errorf("scan failed: %w", err)
			}
			printScanSummary(m)

			// Phase 2: LLM Inference (optional)
			var infResult *inference.Result
			if !skipInference {
				fmt.Println("\n==> Selecting representative files...")
				files := inference.SelectFiles(m.Root, m)
				fmt.Printf("  Selected %d files for context\n", len(files))

				fmt.Println("\n==> Running LLM inference...")
				cfg := inference.Config{
					APIKey:     apiKey,
					Model:      llmModel,
					Vertex:     useVertex,
					GCPProject: gcpProject,
					GCPRegion:  gcpRegion,
				}
				infResult, err = inference.Infer(cmd.Context(), m, files, cfg)
				if err != nil {
					fmt.Printf("  Warning: inference failed: %v\n", err)
					fmt.Println("  Continuing without LLM-enhanced output...")
					infResult = nil
				} else {
					printInferenceResult(infResult)
				}
			}

			// Phase 3: Interview
			var answers *model.InterviewAnswers
			if nonInteractive {
				fmt.Println("\n==> Non-interactive mode, using defaults...")
				answers = interview.RunNonInteractive(m)
			} else {
				fmt.Println("\n==> Clarifying interview...")
				answers, err = interview.Run(m)
				if err != nil {
					return fmt.Errorf("interview failed: %w", err)
				}
			}

			// Phase 4: Generate
			fmt.Println("\n==> Generating harness artifacts...")
			result, err := generator.Generate(m, answers, infResult)
			if err != nil {
				return fmt.Errorf("generation failed: %w", err)
			}
			printGenerateResult(result)

			// Phase 5: Validate
			if !skipValidation {
				fmt.Println("\n==> Validating artifacts...")
				valResult, err := validator.Validate(m)
				if err != nil {
					return fmt.Errorf("validation failed: %w", err)
				}
				printValidationResult(valResult)
			}

			// Phase 6: Score
			fmt.Println("\n==> Scoring harness effectiveness...")
			scoreResult, err := scorer.Score(path)
			if err != nil {
				fmt.Printf("  Warning: scoring failed: %v\n", err)
			} else {
				printScoreResult(scoreResult, false)

				// Phase 7: Remediation (if score below threshold and LLM available)
				if scoreResult.Total < minScore && !skipInference {
					cfg := inference.Config{
						APIKey:     apiKey,
						Model:      llmModel,
						Vertex:     useVertex,
						GCPProject: gcpProject,
						GCPRegion:  gcpRegion,
					}

					const maxRemediationAttempts = 2
					for attempt := 1; attempt <= maxRemediationAttempts; attempt++ {
						fmt.Printf("\n==> Remediation attempt %d/%d...\n", attempt, maxRemediationAttempts)
						remResult, remErr := remediation.Remediate(cmd.Context(), path, scoreResult, m, cfg)
						if remErr != nil {
							fmt.Printf("  Warning: remediation failed: %v\n", remErr)
							break
						}

						// Re-score after remediation
						fmt.Println("\n==> Re-scoring after remediation...")
						newScore, scoreErr := scorer.Score(path)
						if scoreErr != nil {
							fmt.Printf("  Warning: re-scoring failed: %v\n", scoreErr)
							break
						}

						remResult.ScoreAfter = newScore.Total
						printRemediationResult(remResult)
						printScoreResult(newScore, false)

						scoreResult = newScore
						if scoreResult.Total >= minScore {
							fmt.Printf("Score improved to %d/%d (threshold: %d). Remediation successful.\n", scoreResult.Total, scoreResult.MaxScore, minScore)
							break
						}
					}
				}

				if scoreResult.Total < minScore {
					fmt.Printf("Score %d/%d is below minimum threshold of %d. Removing generated artifacts.\n", scoreResult.Total, scoreResult.MaxScore, minScore)
					removeGeneratedArtifacts(path, result)
					return fmt.Errorf("bootstrap scored %d/%d (minimum: %d)", scoreResult.Total, scoreResult.MaxScore, minScore)
				}
			}

			fmt.Println("Bootstrap complete.")
			return nil
		},
	}

	cmd.Flags().BoolVar(&nonInteractive, "non-interactive", false, "Skip interview, use defaults")
	cmd.Flags().BoolVar(&skipValidation, "skip-validation", false, "Skip artifact validation")
	cmd.Flags().BoolVar(&skipInference, "skip-inference", false, "Skip LLM inference (deterministic output only)")
	cmd.Flags().IntVar(&minScore, "min-score", 60, "Minimum acceptable score (0-100); artifacts are removed if below")
	cmd.Flags().StringVar(&apiKey, "api-key", "", "Anthropic API key (defaults to ANTHROPIC_API_KEY env)")
	cmd.Flags().StringVar(&llmModel, "model", "", "Model to use for inference (defaults to claude-sonnet-4-5)")
	cmd.Flags().BoolVar(&useVertex, "vertex", false, "Use Vertex AI with Google Cloud auth (requires gcloud auth)")
	cmd.Flags().StringVar(&gcpProject, "gcp-project", "", "GCP project ID (required with --vertex, or set GOOGLE_CLOUD_PROJECT)")
	cmd.Flags().StringVar(&gcpRegion, "gcp-region", "", "GCP region (required with --vertex, e.g. us-east5)")
	return cmd
}

func refreshCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "refresh [path]",
		Short: "Re-scan and detect drift from stored model",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}

			fmt.Println("==> Refreshing...")
			report, current, err := maintainer.Refresh(path)
			if err != nil {
				return fmt.Errorf("refresh failed: %w", err)
			}

			if !report.HasDrift {
				fmt.Println("No drift detected. Artifacts are up to date.")
				return nil
			}

			printDriftReport(report)

			// Re-generate (without inference for refresh — keeps it fast)
			fmt.Println("\n==> Regenerating artifacts...")
			answers := interview.RunNonInteractive(current)
			result, err := generator.Generate(current, answers, nil)
			if err != nil {
				return fmt.Errorf("regeneration failed: %w", err)
			}
			printGenerateResult(result)

			fmt.Println("\nRefresh complete.")
			return nil
		},
	}
}

func checkCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "check [path]",
		Short: "Check if artifacts are in sync with repo (CI-friendly, exits non-zero on drift)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}

			report, err := maintainer.Check(path)
			if err != nil {
				return fmt.Errorf("check failed: %w", err)
			}

			if !report.HasDrift {
				fmt.Println("OK: artifacts are in sync.")
				return nil
			}

			printDriftReport(report)
			return fmt.Errorf("drift detected — run 'repo-harness refresh' to update")
		},
	}
}

func learnCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "learn [path]",
		Short: "Record a failure for future remediation",
		Long:  "Reads failure details from stdin as JSON: {\"command\": \"...\", \"exit_code\": 1, \"stderr\": \"...\", \"context\": \"...\"}",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}

			var record model.FailureRecord
			decoder := json.NewDecoder(os.Stdin)
			if err := decoder.Decode(&record); err != nil {
				return fmt.Errorf("failed to parse failure record from stdin: %w", err)
			}

			if err := maintainer.LearnFromFailure(path, record); err != nil {
				return fmt.Errorf("failed to record failure: %w", err)
			}

			fmt.Printf("Failure recorded: %s (exit %d)\n", record.Command, record.ExitCode)
			return nil
		},
	}
}

func scoreCmd() *cobra.Command {
	var (
		outputJSON  bool
		showDetails bool
	)

	cmd := &cobra.Command{
		Use:   "score [path]",
		Short: "Score the effectiveness of generated harness artifacts (0-100)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := "."
			if len(args) > 0 {
				path = args[0]
			}

			result, err := scorer.Score(path)
			if err != nil {
				return fmt.Errorf("scoring failed: %w", err)
			}

			if outputJSON {
				data, err := json.MarshalIndent(result, "", "  ")
				if err != nil {
					return err
				}
				fmt.Println(string(data))
				return nil
			}

			printScoreResult(result, showDetails)
			return nil
		},
	}

	cmd.Flags().BoolVar(&outputJSON, "json", false, "Output structured JSON")
	cmd.Flags().BoolVar(&showDetails, "details", false, "Show per-item breakdown under each dimension")
	return cmd
}

// --- Output helpers ---

func printScanSummary(m *model.RepoModel) {
	fmt.Println()
	fmt.Println("Scan Results:")

	if m.Monorepo.Tool != "" {
		fmt.Printf("  Monorepo: %s (%d packages)\n", m.Monorepo.Tool, len(m.Monorepo.Packages))
	} else {
		fmt.Println("  Monorepo: no")
	}

	if len(m.Languages) > 0 {
		langs := make([]string, 0, len(m.Languages))
		for _, l := range m.Languages {
			s := l.Language
			if l.Version != "" {
				s += " " + l.Version
			}
			langs = append(langs, s)
		}
		fmt.Printf("  Languages: %s\n", strings.Join(langs, ", "))
	}

	if len(m.BuildSystems) > 0 {
		tools := make([]string, 0, len(m.BuildSystems))
		for _, bs := range m.BuildSystems {
			tools = append(tools, bs.Tool)
		}
		fmt.Printf("  Build systems: %s\n", strings.Join(tools, ", "))
	}

	if len(m.TestFrameworks) > 0 {
		fws := make([]string, 0, len(m.TestFrameworks))
		for _, tf := range m.TestFrameworks {
			fws = append(fws, tf.Framework)
		}
		fmt.Printf("  Test frameworks: %s\n", strings.Join(fws, ", "))
	}

	if len(m.CISystems) > 0 {
		cis := make([]string, 0, len(m.CISystems))
		for _, ci := range m.CISystems {
			cis = append(cis, ci.Provider)
		}
		fmt.Printf("  CI: %s\n", strings.Join(cis, ", "))
	}

	if len(m.Conventions) > 0 {
		convs := make([]string, 0, len(m.Conventions))
		for _, c := range m.Conventions {
			convs = append(convs, c.Tool)
		}
		fmt.Printf("  Conventions: %s\n", strings.Join(convs, ", "))
	}

	if len(m.Entrypoints) > 0 {
		fmt.Printf("  Entrypoints: %d\n", len(m.Entrypoints))
		for _, e := range m.Entrypoints {
			fmt.Printf("    - %s (%s) @ %s\n", e.Name, e.Type, e.Path)
		}
	}

	if len(m.Ambiguities) > 0 {
		fmt.Printf("  Ambiguities: %d\n", len(m.Ambiguities))
		for _, a := range m.Ambiguities {
			fmt.Printf("    - [%s] %s\n", a.Category, a.Description)
		}
	}
}

func printInferenceResult(r *inference.Result) {
	fmt.Println("\nInference Results:")

	if r.ArchitectureSummary != "" {
		fmt.Println("\n  Architecture Summary:")
		for _, line := range strings.Split(r.ArchitectureSummary, "\n") {
			fmt.Printf("    %s\n", line)
		}
	}

	if len(r.CommandMatrix) > 0 {
		fmt.Printf("\n  Command Matrix: %d scope(s)\n", len(r.CommandMatrix))
		for _, e := range r.CommandMatrix {
			fmt.Printf("    [%s]", e.Scope)
			if e.Build != "" {
				fmt.Printf(" build=%s", e.Build)
			}
			if e.Test != "" {
				fmt.Printf(" test=%s", e.Test)
			}
			if e.Lint != "" {
				fmt.Printf(" lint=%s", e.Lint)
			}
			fmt.Println()
		}
	}

	if len(r.Risks) > 0 {
		fmt.Printf("\n  Risks: %d\n", len(r.Risks))
		for _, risk := range r.Risks {
			fmt.Printf("    [%s/%s] %s\n", risk.Severity, risk.Category, risk.Description)
		}
	}

	if len(r.Constraints) > 0 {
		fmt.Printf("\n  Constraints: %d\n", len(r.Constraints))
		for _, c := range r.Constraints {
			enforced := ""
			if c.Enforceable {
				enforced = " (enforceable)"
			}
			fmt.Printf("    - %s%s\n", c.Rule, enforced)
		}
	}
}

func printGenerateResult(r *generator.Result) {
	fmt.Printf("\nFiles created (%d):\n", len(r.FilesCreated))
	for _, f := range r.FilesCreated {
		fmt.Printf("  + %s\n", f)
	}
	if len(r.FilesUpdated) > 0 {
		fmt.Printf("Files updated (%d):\n", len(r.FilesUpdated))
		for _, f := range r.FilesUpdated {
			fmt.Printf("  ~ %s\n", f)
		}
	}
	if len(r.Warnings) > 0 {
		fmt.Printf("Warnings (%d):\n", len(r.Warnings))
		for _, w := range r.Warnings {
			fmt.Printf("  ! %s\n", w)
		}
	}
}

func printValidationResult(v *model.ValidationResult) {
	categories := []struct {
		name   string
		checks []model.Check
	}{
		{"Commands", v.CommandChecks},
		{"References", v.ReferenceChecks},
		{"Secrets", v.SecretChecks},
		{"Constraints", v.ConstraintChecks},
	}

	for _, cat := range categories {
		if len(cat.checks) == 0 {
			continue
		}
		passed := 0
		for _, c := range cat.checks {
			if c.Passed {
				passed++
			}
		}
		symbol := "✓"
		if passed < len(cat.checks) {
			symbol = "⚠"
		}
		fmt.Printf("  %s %s: %d/%d passed\n", symbol, cat.name, passed, len(cat.checks))

		for _, c := range cat.checks {
			if !c.Passed {
				fmt.Printf("    ✗ %s: %s\n", c.Name, c.Message)
			}
		}
	}
}

func printDriftReport(r *model.DriftReport) {
	fmt.Println("Drift detected:")

	if len(r.AddedPackages) > 0 {
		fmt.Printf("  Added packages: %s\n", strings.Join(r.AddedPackages, ", "))
	}
	if len(r.RemovedPackages) > 0 {
		fmt.Printf("  Removed packages: %s\n", strings.Join(r.RemovedPackages, ", "))
	}
	for _, c := range r.ChangedCommands {
		fmt.Printf("  Command changed: %s: %q -> %q\n", c.Item, c.Before, c.After)
	}
	for _, c := range r.ChangedCI {
		fmt.Printf("  CI changed: %s: %q -> %q\n", c.Item, c.Before, c.After)
	}
	for _, c := range r.ChangedToolchain {
		fmt.Printf("  Toolchain: %s %s\n", c.Item, c.After)
	}
}

func printScoreResult(r *model.ScoreResult, showDetails bool) {
	fmt.Printf("\nHarness Score: %d/%d\n\n", r.Total, r.MaxScore)

	for _, d := range r.Dimensions {
		// Build summary from first detail if available
		summary := ""
		if len(d.Details) > 0 {
			summary = d.Details[0]
		} else if d.Score == d.MaxScore {
			summary = "full score"
		}

		fmt.Printf("  %-25s %2d/%-2d", d.Name+":", d.Score, d.MaxScore)
		if summary != "" {
			fmt.Printf("  (%s)", summary)
		}
		fmt.Println()

		if showDetails && len(d.Details) > 1 {
			for _, detail := range d.Details[1:] {
				fmt.Printf("    - %s\n", detail)
			}
		}
	}
	fmt.Println()
}

func printRemediationResult(r *remediation.Result) {
	fmt.Printf("\nRemediation attempt %d: %d → %d\n", r.Attempt, r.ScoreBefore, r.ScoreAfter)
	if len(r.FixesApplied) == 0 {
		fmt.Println("  No fixes applied.")
		return
	}
	fmt.Printf("  Fixes applied (%d):\n", len(r.FixesApplied))
	for _, f := range r.FixesApplied {
		fmt.Printf("    [%s] %s\n", f.Dimension, f.Description)
		for _, file := range f.FilesChanged {
			fmt.Printf("      ~ %s\n", file)
		}
	}
}

func removeGeneratedArtifacts(root string, result *generator.Result) {
	removed := 0
	for _, f := range result.FilesCreated {
		path := filepath.Join(root, f)
		if err := os.Remove(path); err == nil {
			removed++
			fmt.Printf("  removed %s\n", f)
		}
	}
	for _, f := range result.FilesUpdated {
		path := filepath.Join(root, f)
		if err := os.Remove(path); err == nil {
			removed++
			fmt.Printf("  removed %s\n", f)
		}
	}
	// Clean up empty directories left behind
	for _, dir := range []string{"scripts", "agent", ".repo-harness"} {
		dirPath := filepath.Join(root, dir)
		// os.Remove only removes empty directories, so this is safe
		os.Remove(dirPath)
	}
	fmt.Printf("  %d artifact(s) removed\n", removed)
}

func init() {
	cobra.EnableCommandSorting = false
}
