package scanner

import (
	"fmt"

	"github.com/pmiddleton/repo-harness/internal/model"
)

// detectAmbiguities examines the RepoModel for conflicts and unclear situations
// that should be surfaced to the user during the interview phase.
func detectAmbiguities(m *model.RepoModel) {
	detectTestAmbiguities(m)
	detectBuildAmbiguities(m)
	detectFormatterAmbiguities(m)
	detectLinterAmbiguities(m)
}

func detectTestAmbiguities(m *model.RepoModel) {
	// Multiple test frameworks of the same type
	jsTestFrameworks := []string{}
	for _, tf := range m.TestFrameworks {
		switch tf.Framework {
		case "jest", "vitest", "mocha":
			jsTestFrameworks = append(jsTestFrameworks, tf.Framework)
		}
	}
	if len(jsTestFrameworks) > 1 {
		m.Ambiguities = append(m.Ambiguities, model.Ambiguity{
			Category:    "test_framework",
			Description: fmt.Sprintf("Multiple JS test frameworks detected: %v. Which is canonical?", jsTestFrameworks),
			Options:     jsTestFrameworks,
		})
	}

	// E2E + unit test ambiguity
	hasE2E := false
	hasUnit := false
	for _, tf := range m.TestFrameworks {
		switch tf.Framework {
		case "playwright", "cypress":
			hasE2E = true
		case "jest", "vitest", "mocha", "go_test", "pytest", "rspec", "cargo_test":
			hasUnit = true
		}
	}
	if hasE2E && hasUnit {
		m.Ambiguities = append(m.Ambiguities, model.Ambiguity{
			Category:    "test_framework",
			Description: "Both unit and E2E test frameworks detected. Are they run separately or together?",
			Options:     []string{"separate", "together"},
		})
	}
}

func detectBuildAmbiguities(m *model.RepoModel) {
	// Multiple build systems
	if len(m.BuildSystems) > 1 {
		tools := make([]string, 0, len(m.BuildSystems))
		for _, bs := range m.BuildSystems {
			tools = append(tools, bs.Tool)
		}

		// Make + language-specific build is normal, not ambiguous
		hasMake := false
		hasOther := 0
		for _, t := range tools {
			if t == "make" {
				hasMake = true
			} else {
				hasOther++
			}
		}

		// Only flag if there are multiple non-Make build systems
		if !hasMake || hasOther > 1 {
			m.Ambiguities = append(m.Ambiguities, model.Ambiguity{
				Category:    "build_command",
				Description: fmt.Sprintf("Multiple build systems detected: %v. Which is primary?", tools),
				Options:     tools,
			})
		}
	}

	// Low confidence commands
	for _, bs := range m.BuildSystems {
		if bs.Confidence < 0.6 {
			m.Ambiguities = append(m.Ambiguities, model.Ambiguity{
				Category:    "build_command",
				Description: fmt.Sprintf("Low confidence in detected commands for %s (%.0f%%). Please verify.", bs.Tool, bs.Confidence*100),
			})
		}
	}
}

func detectFormatterAmbiguities(m *model.RepoModel) {
	formatters := []string{}
	for _, c := range m.Conventions {
		if c.Type == "formatter" && c.Tool != "editorconfig" && c.Tool != "gofmt" && c.Tool != "rustfmt" {
			formatters = append(formatters, c.Tool)
		}
	}

	if len(formatters) > 1 {
		m.Ambiguities = append(m.Ambiguities, model.Ambiguity{
			Category:    "convention",
			Description: fmt.Sprintf("Multiple formatters detected: %v. Which is canonical?", formatters),
			Options:     formatters,
		})
	}
}

func detectLinterAmbiguities(m *model.RepoModel) {
	// Multiple JS linters
	jsLinters := []string{}
	for _, c := range m.Conventions {
		if c.Type == "linter" {
			switch c.Tool {
			case "eslint", "biome":
				jsLinters = append(jsLinters, c.Tool)
			}
		}
	}
	if len(jsLinters) > 1 {
		m.Ambiguities = append(m.Ambiguities, model.Ambiguity{
			Category:    "convention",
			Description: fmt.Sprintf("Multiple JS linters detected: %v. Which is canonical?", jsLinters),
			Options:     jsLinters,
		})
	}

	// Multiple Python linters
	pyLinters := []string{}
	for _, c := range m.Conventions {
		if c.Type == "linter" {
			switch c.Tool {
			case "flake8", "ruff", "pylint":
				pyLinters = append(pyLinters, c.Tool)
			}
		}
	}
	if len(pyLinters) > 1 {
		m.Ambiguities = append(m.Ambiguities, model.Ambiguity{
			Category:    "convention",
			Description: fmt.Sprintf("Multiple Python linters detected: %v. Which is canonical?", pyLinters),
			Options:     pyLinters,
		})
	}
}
