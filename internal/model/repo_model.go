package model

import "time"

// RepoModel is the normalized snapshot of a repository's structure.
// It is the single source of truth that all downstream components consume.
type RepoModel struct {
	Root        string            `json:"root"`
	ScannedAt   time.Time         `json:"scanned_at"`
	Monorepo    MonorepoInfo      `json:"monorepo"`
	Languages   []LanguageInfo    `json:"languages"`
	BuildSystems []BuildSystemInfo `json:"build_systems"`
	TestFrameworks []TestFrameworkInfo `json:"test_frameworks"`
	CISystems   []CIInfo          `json:"ci_systems"`
	Conventions []ConventionInfo  `json:"conventions"`
	Entrypoints []EntrypointInfo  `json:"entrypoints"`
	Ambiguities []Ambiguity       `json:"ambiguities"`
}

type MonorepoInfo struct {
	Tool       string        `json:"tool,omitempty"`       // "pnpm" | "yarn" | "nx" | "turbo" | "bazel" | "pants" | "buck2" | "cargo" | "go"
	ConfigFile string        `json:"config_file,omitempty"`
	Packages   []PackageInfo `json:"packages,omitempty"`
}

type PackageInfo struct {
	Name     string `json:"name"`
	Path     string `json:"path"`               // relative to repo root
	Type     string `json:"type,omitempty"`      // "app" | "lib" | "service" | "cli" | "infra" | "test" | ""
	Language string `json:"language,omitempty"`
	Private  bool   `json:"private,omitempty"`
}

type LanguageInfo struct {
	Language    string   `json:"language"`               // "typescript" | "javascript" | "go" | "ruby" | "python" | "rust" | "zig" | "java" | "kotlin"
	Version     string   `json:"version,omitempty"`
	ConfigFiles []string `json:"config_files,omitempty"` // relative paths
}

type BuildSystemInfo struct {
	Tool       string            `json:"tool"`                  // "npm" | "yarn" | "pnpm" | "go" | "make" | "cargo" | "gradle" | "maven" | "bazel" | "zig"
	ConfigFile string            `json:"config_file,omitempty"`
	Commands   map[string]string `json:"commands,omitempty"`    // "build" -> "npm run build", "dev" -> "npm run dev"
	Confidence float64           `json:"confidence"`            // 0.0-1.0
}

type TestFrameworkInfo struct {
	Framework  string `json:"framework"`           // "jest" | "vitest" | "mocha" | "go_test" | "rspec" | "pytest" | "cargo_test"
	ConfigFile string `json:"config_file,omitempty"`
	Command    string `json:"command,omitempty"`    // resolved command to run tests
	Confidence float64 `json:"confidence"`
}

type CIInfo struct {
	Provider       string   `json:"provider"`             // "github_actions" | "gitlab_ci" | "circleci" | "jenkins" | "buildkite"
	ConfigFile     string   `json:"config_file"`
	Jobs           []string `json:"jobs,omitempty"`
	RequiredChecks []string `json:"required_checks,omitempty"`
}

type ConventionInfo struct {
	Type       string `json:"type"`                  // "formatter" | "linter" | "dep_constraint" | "architecture"
	Tool       string `json:"tool"`                  // "prettier" | "eslint" | "biome" | "gofmt" | "rubocop" | "golangci-lint" | "dep-cruiser"
	ConfigFile string `json:"config_file,omitempty"`
}

type EntrypointInfo struct {
	Name string `json:"name"`
	Type string `json:"type"` // "app" | "service" | "cli" | "job" | "infra" | "lambda"
	Path string `json:"path"` // relative to repo root
}

type Ambiguity struct {
	Category    string `json:"category"`    // "test_framework" | "build_command" | "convention" | "entrypoint"
	Description string `json:"description"` // human-readable description
	Options     []string `json:"options,omitempty"`
}

// CommandMatrix maps package types to their canonical commands.
type CommandMatrix struct {
	Entries []CommandEntry `json:"entries"`
}

type CommandEntry struct {
	Scope   string `json:"scope"`   // package name or "root"
	Build   string `json:"build,omitempty"`
	Test    string `json:"test,omitempty"`
	Lint    string `json:"lint,omitempty"`
	Format  string `json:"format,omitempty"`
	Dev     string `json:"dev,omitempty"`
}

// FeatureStatus tracks agent/feature progress across sessions.
type FeatureStatus struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`       // "pending" | "in_progress" | "done" | "blocked"
	Passes      bool      `json:"passes"`
	LastTouched time.Time `json:"last_touched"`
	Notes       string    `json:"notes,omitempty"`
}

// InterviewAnswers stores human responses for reuse across runs.
type InterviewAnswers struct {
	Answers   map[string]string `json:"answers"`
	Timestamp time.Time         `json:"timestamp"`
}

// FailureRecord captures a single agent failure for learning.
type FailureRecord struct {
	Timestamp   time.Time `json:"timestamp"`
	Command     string    `json:"command"`
	ExitCode    int       `json:"exit_code"`
	Stderr      string    `json:"stderr"`
	Context     string    `json:"context,omitempty"`
	Remediation string    `json:"remediation,omitempty"`
	Applied     bool      `json:"applied"`
}

// ValidationResult captures the outcome of validating generated artifacts.
type ValidationResult struct {
	CommandChecks   []Check `json:"command_checks"`
	ReferenceChecks []Check `json:"reference_checks"`
	SecretChecks    []Check `json:"secret_checks"`
	ConstraintChecks []Check `json:"constraint_checks"`
}

type Check struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Message string `json:"message,omitempty"`
}

func (v *ValidationResult) AllPassed() bool {
	for _, checks := range [][]Check{v.CommandChecks, v.ReferenceChecks, v.SecretChecks, v.ConstraintChecks} {
		for _, c := range checks {
			if !c.Passed {
				return false
			}
		}
	}
	return true
}

// DriftReport describes what changed between two scans.
type DriftReport struct {
	AddedPackages   []string      `json:"added_packages,omitempty"`
	RemovedPackages []string      `json:"removed_packages,omitempty"`
	ChangedCommands []DriftChange `json:"changed_commands,omitempty"`
	ChangedCI       []DriftChange `json:"changed_ci,omitempty"`
	ChangedToolchain []DriftChange `json:"changed_toolchain,omitempty"`
	HasDrift        bool          `json:"has_drift"`
}

type DriftChange struct {
	Category string `json:"category"`
	Item     string `json:"item"`
	Before   string `json:"before"`
	After    string `json:"after"`
}

// ScoreResult captures the composite harness effectiveness score.
type ScoreResult struct {
	Total      int              `json:"total"`     // 0-100
	MaxScore   int              `json:"max_score"` // 100
	Dimensions []DimensionScore `json:"dimensions"`
}

// DimensionScore captures the score for a single scoring dimension.
type DimensionScore struct {
	Name     string   `json:"name"`
	Score    int      `json:"score"`
	MaxScore int      `json:"max_score"`
	Details  []string `json:"details,omitempty"`
}
