// Package context collects Git and project context for agent prompts.
package context

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type SystemContext struct {
	Branch        string `json:"branch"`
	TreeStructure string `json:"treeStructure"`
	PackageDeps   string `json:"packageDeps"`
}

func GetSystemContext(includeGit bool) SystemContext {
	ctx := SystemContext{
		Branch:        "none (Not a Git Repository)",
		TreeStructure: "Not Available",
		PackageDeps:   "Not Available",
	}

	if includeGit {
		ctx.Branch = getGitBranch()
	}

	ctx.TreeStructure = getTreeStructure()
	ctx.PackageDeps = getPackageDeps()

	return ctx
}

func getGitBranch() string {
	cmd := exec.Command("git", "branch", "--show-current")
	cmd.Stdin = nil
	output, err := cmd.Output()
	if err != nil {
		return "none (Not a Git Repository)"
	}

	branch := strings.TrimSpace(string(output))
	if branch == "" {
		return "main/master (No commits yet)"
	}
	return branch
}

func getTreeStructure() string {
	excludePatterns := []string{"node_modules", ".git", ".claude", ".dev-flow"}
	excludeFlag := "-I " + strings.Join(excludePatterns, "|")

	cmd := exec.Command("tree", excludeFlag, "-L", "2")
	cmd.Stdin = nil
	output, err := cmd.Output()

	if err == nil {
		tree := strings.TrimSpace(string(output))
		if tree != "" {
			return tree
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return "Directory structure scanning failed."
	}

	entries, err := os.ReadDir(cwd)
	if err != nil {
		return "Directory structure scanning failed."
	}

	var filtered []string
	maxEntries := 15
	count := 0

	for _, entry := range entries {
		name := entry.Name()

		skip := false
		for _, pattern := range excludePatterns {
			if name == pattern {
				skip = true
				break
			}
		}

		if !skip && count < maxEntries {
			filtered = append(filtered, fmt.Sprintf("├── %s", name))
			count++
		}
	}

	if len(filtered) == 0 {
		return "Directory structure scanning failed."
	}

	result := strings.Join(filtered, "\n")
	if count >= maxEntries {
		result += "\n... (truncated)"
	}

	return result
}

func getPackageDeps() string {
	cwd, err := os.Getwd()
	if err != nil {
		return "No package.json found in this directory."
	}

	pkgPath := filepath.Join(cwd, "package.json")

	if _, err := os.Stat(pkgPath); os.IsNotExist(err) {
		return "No package.json found in this directory."
	}

	data, err := os.ReadFile(pkgPath)
	if err != nil {
		return "Failed to read package.json."
	}

	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}

	if err := json.Unmarshal(data, &pkg); err != nil {
		return "Failed to parse package.json."
	}

	result := map[string]interface{}{
		"dependencies":    pkg.Dependencies,
		"devDependencies": pkg.DevDependencies,
	}

	jsonBytes, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return "Failed to format package.json."
	}

	return string(jsonBytes)
}
