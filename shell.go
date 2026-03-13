package main

import (
	"os"
	"os/exec"
	"strings"
)

// dangerousPatterns that warrant a warning before execution.
var dangerousPatterns = []string{
	"rm -rf",
	"rm -r /",
	"mkfs",
	"dd if=",
	"chmod 777",
	"git push --force",
	"DROP TABLE",
	"DROP DATABASE",
	"> /dev/sd",
	":(){ :|:& };:",
}

func isDangerous(cmd string) bool {
	lower := strings.ToLower(cmd)
	for _, p := range dangerousPatterns {
		if strings.Contains(lower, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

func looksLikeCommand(s string) bool {
	s = strings.TrimSpace(s)
	// Multi-line responses are likely explanations, not commands
	if strings.Contains(s, "\n") {
		return false
	}
	// Very long responses are likely explanations
	if len(s) > 200 {
		return false
	}
	// Starts with common command prefixes
	prefixes := []string{
		"ls", "cd", "cat", "echo", "grep", "find", "mkdir", "rm", "cp", "mv",
		"git", "docker", "npm", "yarn", "go", "cargo", "pip", "python", "node",
		"make", "curl", "wget", "ssh", "scp", "tar", "zip", "unzip",
		"brew", "apt", "yum", "dnf", "pacman",
		"sudo", "chmod", "chown", "kill", "ps", "top", "df", "du",
		"sed", "awk", "sort", "head", "tail", "wc", "xargs",
		"kubectl", "helm", "terraform", "aws", "gcloud", "az",
	}
	firstWord := strings.Fields(s)[0]
	for _, p := range prefixes {
		if firstWord == p {
			return true
		}
	}
	// Contains shell operators
	if strings.ContainsAny(s, "|;&><") {
		return true
	}
	// Starts with ./ or /
	if strings.HasPrefix(s, "./") || strings.HasPrefix(s, "/") {
		return true
	}
	return false
}

func executeCommand(cmd string) (string, error) {
	// Handle cd specially
	if strings.HasPrefix(strings.TrimSpace(cmd), "cd ") {
		dir := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(cmd), "cd "))
		dir = os.ExpandEnv(dir)
		if strings.HasPrefix(dir, "~") {
			home, _ := os.UserHomeDir()
			dir = home + dir[1:]
		}
		if err := os.Chdir(dir); err != nil {
			return "", err
		}
		newDir, _ := os.Getwd()
		return "Changed directory to " + newDir, nil
	}

	c := exec.Command("sh", "-c", cmd)
	c.Env = os.Environ()
	out, err := c.CombinedOutput()
	return string(out), err
}
