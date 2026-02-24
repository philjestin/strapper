package interview

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pmiddleton/repo-harness/internal/model"
)

// Run conducts the clarifying interview based on the repo model.
// It returns the collected answers.
func Run(m *model.RepoModel) (*model.InterviewAnswers, error) {
	reader := bufio.NewReader(os.Stdin)
	answers := &model.InterviewAnswers{
		Answers:   make(map[string]string),
		Timestamp: time.Now().UTC(),
	}

	// Try to load previous answers
	prevAnswers := loadPreviousAnswers(m.Root)
	if prevAnswers != nil {
		fmt.Println("Previous interview answers found. Press Enter to keep existing answers, or type a new answer to update.")
		fmt.Println()
	}

	questions := buildQuestions(m)
	if len(questions) == 0 {
		fmt.Println("No clarifying questions needed — repo structure is unambiguous.")
		return answers, nil
	}

	fmt.Printf("I have %d questions to help generate accurate documentation.\n\n", len(questions))

	for _, q := range questions {
		// Check if we have a previous answer
		if prevAnswers != nil {
			if prev, ok := prevAnswers.Answers[q.Key]; ok {
				fmt.Printf("Q: %s\n", q.Text)
				fmt.Printf("   Previous answer: %s\n", prev)
				fmt.Print("   Keep? [Y/n/new answer]: ")
				line, _ := reader.ReadString('\n')
				line = strings.TrimSpace(line)
				if line == "" || strings.EqualFold(line, "y") || strings.EqualFold(line, "yes") {
					answers.Answers[q.Key] = prev
					fmt.Println()
					continue
				}
				if strings.EqualFold(line, "n") || strings.EqualFold(line, "no") {
					// Fall through to ask again
				} else {
					// They typed a new answer
					answers.Answers[q.Key] = line
					fmt.Println()
					continue
				}
			}
		}

		fmt.Printf("Q: %s\n", q.Text)
		if len(q.Options) > 0 {
			for i, opt := range q.Options {
				fmt.Printf("   %d) %s\n", i+1, opt)
			}
			fmt.Print("   Choice (number or free text): ")
		} else {
			fmt.Print("   Answer: ")
		}

		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(line)

		if line == "" {
			if q.Default != "" {
				answers.Answers[q.Key] = q.Default
			}
			continue
		}

		// If they typed a number, map to option
		if len(q.Options) > 0 {
			if idx := parseChoice(line, len(q.Options)); idx >= 0 {
				answers.Answers[q.Key] = q.Options[idx]
			} else {
				answers.Answers[q.Key] = line
			}
		} else {
			answers.Answers[q.Key] = line
		}
		fmt.Println()
	}

	return answers, nil
}

// RunNonInteractive generates answers automatically based on the repo model.
// Used when stdin is not a terminal.
func RunNonInteractive(m *model.RepoModel) *model.InterviewAnswers {
	answers := &model.InterviewAnswers{
		Answers:   make(map[string]string),
		Timestamp: time.Now().UTC(),
	}

	// Load previous answers if available
	prev := loadPreviousAnswers(m.Root)
	if prev != nil {
		answers.Answers = prev.Answers
	}

	return answers
}

type question struct {
	Key     string
	Text    string
	Options []string
	Default string
}

func buildQuestions(m *model.RepoModel) []question {
	var questions []question

	// Questions from ambiguities
	for _, amb := range m.Ambiguities {
		questions = append(questions, question{
			Key:     amb.Category + ":" + amb.Description[:min(30, len(amb.Description))],
			Text:    amb.Description,
			Options: amb.Options,
		})
	}

	// Standard high-leverage questions (only if applicable)

	// Test command at root
	testCmds := []string{}
	for _, bs := range m.BuildSystems {
		if cmd, ok := bs.Commands["test"]; ok {
			testCmds = append(testCmds, cmd)
		}
	}
	for _, tf := range m.TestFrameworks {
		if tf.Command != "" {
			testCmds = append(testCmds, tf.Command)
		}
	}
	if len(testCmds) > 1 {
		unique := uniqueStrings(testCmds)
		if len(unique) > 1 {
			questions = append(questions, question{
				Key:     "canonical_test_command",
				Text:    fmt.Sprintf("What is the canonical 'run all tests' command at repo root? (found: %s)", strings.Join(unique, ", ")),
				Options: unique,
			})
		}
	}

	// Public vs internal packages
	if len(m.Monorepo.Packages) > 3 {
		questions = append(questions, question{
			Key:  "public_packages",
			Text: "Which packages are public APIs vs internal-only? (comma-separated names, or 'all public' / 'all internal')",
		})
	}

	// Architectural constraints
	questions = append(questions, question{
		Key:     "constraints",
		Text:    "Any hard architectural constraints or boundaries you want enforced? (e.g., 'no circular deps between services', or press Enter to skip)",
		Default: "",
	})

	// Conventions not in tooling
	questions = append(questions, question{
		Key:     "conventions",
		Text:    "Any preferred conventions not already encoded in linter/formatter config? (or press Enter to skip)",
		Default: "",
	})

	return questions
}

func loadPreviousAnswers(root string) *model.InterviewAnswers {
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

func parseChoice(input string, max int) int {
	if len(input) == 1 {
		n := int(input[0] - '0')
		if n >= 1 && n <= max {
			return n - 1
		}
	}
	return -1
}

func uniqueStrings(ss []string) []string {
	seen := map[string]bool{}
	var result []string
	for _, s := range ss {
		if !seen[s] {
			seen[s] = true
			result = append(result, s)
		}
	}
	return result
}
