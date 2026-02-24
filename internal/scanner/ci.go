package scanner

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/model"
	"gopkg.in/yaml.v3"
)

func detectCI(root string, m *model.RepoModel) error {
	// GitHub Actions
	ghDir := filepath.Join(root, ".github", "workflows")
	if entries, err := os.ReadDir(ghDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml") {
				continue
			}
			configFile := filepath.Join(".github", "workflows", name)
			jobs, checks := parseGitHubWorkflow(filepath.Join(ghDir, name))
			m.CISystems = append(m.CISystems, model.CIInfo{
				Provider:       "github_actions",
				ConfigFile:     configFile,
				Jobs:           jobs,
				RequiredChecks: checks,
			})
		}
	}

	// GitLab CI
	if _, err := os.Stat(filepath.Join(root, ".gitlab-ci.yml")); err == nil {
		jobs := parseGitLabCI(filepath.Join(root, ".gitlab-ci.yml"))
		m.CISystems = append(m.CISystems, model.CIInfo{
			Provider:   "gitlab_ci",
			ConfigFile: ".gitlab-ci.yml",
			Jobs:       jobs,
		})
	}

	// CircleCI
	circlePath := filepath.Join(root, ".circleci", "config.yml")
	if _, err := os.Stat(circlePath); err == nil {
		jobs := parseCircleCI(circlePath)
		m.CISystems = append(m.CISystems, model.CIInfo{
			Provider:   "circleci",
			ConfigFile: ".circleci/config.yml",
			Jobs:       jobs,
		})
	}

	// Jenkins
	if _, err := os.Stat(filepath.Join(root, "Jenkinsfile")); err == nil {
		m.CISystems = append(m.CISystems, model.CIInfo{
			Provider:   "jenkins",
			ConfigFile: "Jenkinsfile",
		})
	}

	// Buildkite
	if _, err := os.Stat(filepath.Join(root, ".buildkite", "pipeline.yml")); err == nil {
		m.CISystems = append(m.CISystems, model.CIInfo{
			Provider:   "buildkite",
			ConfigFile: ".buildkite/pipeline.yml",
		})
	}

	// Travis CI
	if _, err := os.Stat(filepath.Join(root, ".travis.yml")); err == nil {
		m.CISystems = append(m.CISystems, model.CIInfo{
			Provider:   "travis_ci",
			ConfigFile: ".travis.yml",
		})
	}

	return nil
}

func parseGitHubWorkflow(path string) (jobs []string, checks []string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}

	var workflow map[string]interface{}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		return nil, nil
	}

	if jobsMap, ok := workflow["jobs"].(map[string]interface{}); ok {
		for name := range jobsMap {
			jobs = append(jobs, name)
		}
	}

	return jobs, nil // required checks need GitHub API, not available from file
}

func parseGitLabCI(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var config map[string]interface{}
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil
	}

	var jobs []string
	reserved := map[string]bool{
		"stages": true, "variables": true, "image": true,
		"before_script": true, "after_script": true, "cache": true,
		"include": true, "default": true, "workflow": true,
	}
	for key := range config {
		if !reserved[key] && !strings.HasPrefix(key, ".") {
			jobs = append(jobs, key)
		}
	}
	return jobs
}

func parseCircleCI(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var config map[string]interface{}
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil
	}

	var jobs []string
	if jobsMap, ok := config["jobs"].(map[string]interface{}); ok {
		for name := range jobsMap {
			jobs = append(jobs, name)
		}
	}
	return jobs
}
