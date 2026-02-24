package scorer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/maintainer"
	"github.com/pmiddleton/repo-harness/internal/model"
	"github.com/pmiddleton/repo-harness/internal/scanner"
	"github.com/pmiddleton/repo-harness/internal/validator"
)

// Score evaluates the harness artifacts in the given repo root and returns
// a composite 0-100 score across 7 dimensions.
func Score(root string) (*model.ScoreResult, error) {
	m, err := scanner.Scan(root)
	if err != nil {
		return nil, err
	}

	valResult, err := validator.Validate(m)
	if err != nil {
		return nil, err
	}

	driftReport, err := maintainer.Check(root)
	if err != nil {
		// No stored model = no drift info; treat as zero drift
		driftReport = &model.DriftReport{}
	}

	answers := loadInterviewAnswers(root)

	dimensions := []model.DimensionScore{
		scoreCommandCoverage(m),
		scoreScriptCoverage(m),
		scoreReferenceQuality(m),
		scoreFreshness(driftReport),
		scoreConstraintEnforcement(valResult),
		scoreMonorepoCoverage(m),
		scoreAmbiguityResolution(m, answers),
	}

	total := 0
	maxTotal := 0
	for _, d := range dimensions {
		total += d.Score
		maxTotal += d.MaxScore
	}

	return &model.ScoreResult{
		Total:      total,
		MaxScore:   maxTotal,
		Dimensions: dimensions,
	}, nil
}

func loadInterviewAnswers(root string) *model.InterviewAnswers {
	path := filepath.Join(root, ".repo-harness", "interview_answers.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var answers model.InterviewAnswers
	if err := json.Unmarshal(data, &answers); err != nil {
		return nil
	}
	return &answers
}

// scoreCommandCoverage checks build/test/lint/format coverage across scopes.
// Max: 25 points.
func scoreCommandCoverage(m *model.RepoModel) model.DimensionScore {
	const maxScore = 25
	expectedActions := []string{"build", "test", "lint", "format"}

	type scope struct {
		name     string
		commands map[string]string
	}

	// Collect root-level commands
	rootCmds := make(map[string]string)
	for _, bs := range m.BuildSystems {
		for action, cmd := range bs.Commands {
			if _, exists := rootCmds[action]; !exists {
				rootCmds[action] = cmd
			}
		}
	}

	scopes := []scope{{name: "root", commands: rootCmds}}

	// Add package scopes for monorepos
	// For package scopes, check if there's a local package.json with scripts
	for _, pkg := range m.Monorepo.Packages {
		pkgCmds := make(map[string]string)
		pkgJSON := filepath.Join(m.Root, pkg.Path, "package.json")
		if data, err := os.ReadFile(pkgJSON); err == nil {
			var p struct {
				Scripts map[string]string `json:"scripts"`
			}
			if json.Unmarshal(data, &p) == nil && p.Scripts != nil {
				for k, v := range p.Scripts {
					pkgCmds[k] = v
				}
			}
		}
		// Also inherit root commands if package has none
		if len(pkgCmds) == 0 {
			pkgCmds = rootCmds
		}
		scopes = append(scopes, scope{name: pkg.Name, commands: pkgCmds})
	}

	totalExpected := len(scopes) * len(expectedActions)
	totalPresent := 0
	var details []string

	for _, s := range scopes {
		for _, action := range expectedActions {
			if _, ok := s.commands[action]; ok {
				totalPresent++
			} else {
				details = append(details, "missing in "+s.name+": "+action)
			}
		}
	}

	score := 0
	if totalExpected > 0 {
		score = maxScore * totalPresent / totalExpected
	}

	return model.DimensionScore{
		Name:     "Command coverage",
		Score:    score,
		MaxScore: maxScore,
		Details:  details,
	}
}

// scoreScriptCoverage checks agent-{test,lint,build} scripts.
// Max: 15 points. Missing=0, stub=half credit, functional=full credit.
func scoreScriptCoverage(m *model.RepoModel) model.DimensionScore {
	const maxScore = 15
	scripts := []string{"agent-test", "agent-lint", "agent-build"}
	perScript := float64(maxScore) / float64(len(scripts))

	totalScore := 0.0
	var details []string

	for _, name := range scripts {
		scriptPath := filepath.Join(m.Root, "scripts", name)
		data, err := os.ReadFile(scriptPath)
		if err != nil {
			details = append(details, name+": missing")
			continue
		}

		content := string(data)
		if isStubScript(content) {
			totalScore += perScript * 0.5
			details = append(details, name+": stub")
		} else {
			totalScore += perScript
		}
	}

	return model.DimensionScore{
		Name:     "Script coverage",
		Score:    int(totalScore),
		MaxScore: maxScore,
		Details:  details,
	}
}

// isStubScript detects the generator's stub pattern:
// content contains "No " and "command configured" and "exit 1".
func isStubScript(content string) bool {
	return strings.Contains(content, "No ") &&
		strings.Contains(content, "command configured") &&
		strings.Contains(content, "exit 1")
}

// scoreReferenceQuality checks config files referenced in AGENTS.md.
// Max: 15 points.
func scoreReferenceQuality(m *model.RepoModel) model.DimensionScore {
	const maxScore = 15

	// Collect config files that should be referenced
	var configFiles []string
	for _, ci := range m.CISystems {
		if ci.ConfigFile != "" {
			configFiles = append(configFiles, ci.ConfigFile)
		}
	}
	for _, c := range m.Conventions {
		if c.ConfigFile != "" {
			configFiles = append(configFiles, c.ConfigFile)
		}
	}
	for _, bs := range m.BuildSystems {
		if bs.ConfigFile != "" {
			configFiles = append(configFiles, bs.ConfigFile)
		}
	}
	for _, tf := range m.TestFrameworks {
		if tf.ConfigFile != "" {
			configFiles = append(configFiles, tf.ConfigFile)
		}
	}

	if len(configFiles) == 0 {
		return model.DimensionScore{
			Name:     "Reference quality",
			Score:    maxScore,
			MaxScore: maxScore,
			Details:  []string{"no config files to reference"},
		}
	}

	// Read AGENTS.md and check for references
	agentsPath := filepath.Join(m.Root, "AGENTS.md")
	data, err := os.ReadFile(agentsPath)
	if err != nil {
		return model.DimensionScore{
			Name:     "Reference quality",
			Score:    0,
			MaxScore: maxScore,
			Details:  []string{"AGENTS.md not found"},
		}
	}

	content := string(data)
	referenced := 0
	var details []string

	// Match [text](path) or `path` patterns
	linkRe := regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)
	backtickRe := regexp.MustCompile("`([^`]+)`")

	links := linkRe.FindAllStringSubmatch(content, -1)
	backticks := backtickRe.FindAllStringSubmatch(content, -1)

	refSet := make(map[string]bool)
	for _, m := range links {
		refSet[m[1]] = true
	}
	for _, m := range backticks {
		refSet[m[1]] = true
	}

	for _, cf := range configFiles {
		if refSet[cf] {
			referenced++
		} else {
			details = append(details, "not referenced: "+cf)
		}
	}

	score := maxScore * referenced / len(configFiles)

	return model.DimensionScore{
		Name:     "Reference quality",
		Score:    score,
		MaxScore: maxScore,
		Details:  details,
	}
}

// scoreFreshness checks drift. No drift = full score, -4 per drift item, floor 0.
// Max: 20 points.
func scoreFreshness(report *model.DriftReport) model.DimensionScore {
	const maxScore = 20
	const penaltyPerItem = 4

	if report == nil || !report.HasDrift {
		return model.DimensionScore{
			Name:     "Freshness",
			Score:    maxScore,
			MaxScore: maxScore,
			Details:  []string{"no drift detected"},
		}
	}

	driftItems := len(report.AddedPackages) +
		len(report.RemovedPackages) +
		len(report.ChangedCommands) +
		len(report.ChangedCI) +
		len(report.ChangedToolchain)

	score := maxScore - (driftItems * penaltyPerItem)
	if score < 0 {
		score = 0
	}

	var details []string
	for _, p := range report.AddedPackages {
		details = append(details, "added package: "+p)
	}
	for _, p := range report.RemovedPackages {
		details = append(details, "removed package: "+p)
	}
	for _, c := range report.ChangedCommands {
		details = append(details, "changed command: "+c.Item)
	}
	for _, c := range report.ChangedCI {
		details = append(details, "changed CI: "+c.Item)
	}
	for _, c := range report.ChangedToolchain {
		details = append(details, "changed toolchain: "+c.Item)
	}

	return model.DimensionScore{
		Name:     "Freshness",
		Score:    score,
		MaxScore: maxScore,
		Details:  details,
	}
}

// scoreConstraintEnforcement checks % of convention checks passing in validator.
// Max: 10 points.
func scoreConstraintEnforcement(valResult *model.ValidationResult) model.DimensionScore {
	const maxScore = 10

	if valResult == nil || len(valResult.ConstraintChecks) == 0 {
		return model.DimensionScore{
			Name:     "Constraint enforcement",
			Score:    maxScore,
			MaxScore: maxScore,
			Details:  []string{"no constraints to check"},
		}
	}

	passed := 0
	var details []string
	for _, c := range valResult.ConstraintChecks {
		if c.Passed {
			passed++
		} else {
			details = append(details, "unenforced: "+c.Name)
		}
	}

	score := maxScore * passed / len(valResult.ConstraintChecks)

	return model.DimensionScore{
		Name:     "Constraint enforcement",
		Score:    score,
		MaxScore: maxScore,
		Details:  details,
	}
}

// scoreMonorepoCoverage checks % of packages with scoped AGENTS.md.
// Non-monorepo = full score.
// Max: 10 points.
func scoreMonorepoCoverage(m *model.RepoModel) model.DimensionScore {
	const maxScore = 10

	if len(m.Monorepo.Packages) == 0 {
		return model.DimensionScore{
			Name:     "Monorepo coverage",
			Score:    maxScore,
			MaxScore: maxScore,
			Details:  []string{"not a monorepo"},
		}
	}

	covered := 0
	var details []string
	for _, pkg := range m.Monorepo.Packages {
		agentsPath := filepath.Join(m.Root, pkg.Path, "AGENTS.md")
		if _, err := os.Stat(agentsPath); err == nil {
			covered++
		} else {
			details = append(details, "missing AGENTS.md: "+pkg.Name)
		}
	}

	score := maxScore * covered / len(m.Monorepo.Packages)

	return model.DimensionScore{
		Name:     "Monorepo coverage",
		Score:    score,
		MaxScore: maxScore,
		Details:  details,
	}
}

// scoreAmbiguityResolution checks % of ambiguities with matching interview answers.
// No ambiguities = full score.
// Max: 5 points.
func scoreAmbiguityResolution(m *model.RepoModel, answers *model.InterviewAnswers) model.DimensionScore {
	const maxScore = 5

	if len(m.Ambiguities) == 0 {
		return model.DimensionScore{
			Name:     "Ambiguity resolution",
			Score:    maxScore,
			MaxScore: maxScore,
			Details:  []string{"no ambiguities detected"},
		}
	}

	if answers == nil || len(answers.Answers) == 0 {
		var details []string
		for _, amb := range m.Ambiguities {
			details = append(details, "unresolved: "+amb.Description)
		}
		return model.DimensionScore{
			Name:     "Ambiguity resolution",
			Score:    0,
			MaxScore: maxScore,
			Details:  details,
		}
	}

	resolved := 0
	var details []string
	for _, amb := range m.Ambiguities {
		key := ambiguityKey(amb)
		if answer, ok := answers.Answers[key]; ok && answer != "" {
			resolved++
		} else {
			details = append(details, "unresolved: "+amb.Description)
		}
	}

	score := maxScore * resolved / len(m.Ambiguities)

	return model.DimensionScore{
		Name:     "Ambiguity resolution",
		Score:    score,
		MaxScore: maxScore,
		Details:  details,
	}
}

// ambiguityKey mirrors the key format from interview.go:130.
func ambiguityKey(amb model.Ambiguity) string {
	desc := amb.Description
	if len(desc) > 30 {
		desc = desc[:30]
	}
	return amb.Category + ":" + desc
}
