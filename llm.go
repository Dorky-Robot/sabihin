package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strings"
)

// Message roles
const (
	roleUser   = "user"
	roleAI     = "ai"
	roleOutput = "output"
)

type message struct {
	role    string
	content string
}

type ollamaRequest struct {
	Model   string         `json:"model"`
	Prompt  string         `json:"prompt"`
	Stream  bool           `json:"stream"`
	Options map[string]any `json:"options,omitempty"`
}

type ollamaResponse struct {
	Response string `json:"response"`
	Thinking string `json:"thinking"`
}

// thinkResult holds the full multi-phase pipeline output.
type thinkResult struct {
	Understand string // what the user wants
	Plan       string // approach to solve it
	Command    string // final command
	Answer     string // non-command response
}

func ollamaHost() string {
	if h := os.Getenv("OLLAMA_HOST"); h != "" {
		return h
	}
	return "http://localhost:11434"
}

func modelName() string {
	if m := os.Getenv("AI_MODEL"); m != "" {
		return m
	}
	return "qwen3-coder-next:cloud"
}

func detectProject() string {
	markers := map[string]string{
		"go.mod":           "Go",
		"package.json":     "Node.js",
		"Cargo.toml":       "Rust",
		"requirements.txt": "Python",
		"Makefile":         "Make",
		"Dockerfile":       "Docker",
		"Gemfile":          "Ruby",
		"mix.exs":          "Elixir",
		"build.gradle":     "Gradle/Java",
		"pom.xml":          "Maven/Java",
	}
	for file, lang := range markers {
		if _, err := os.Stat(file); err == nil {
			return lang
		}
	}
	return ""
}

func envContext() string {
	cwd, _ := os.Getwd()
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	project := detectProject()
	ctx := fmt.Sprintf("OS: %s/%s, Shell: %s, CWD: %s", runtime.GOOS, runtime.GOARCH, shell, cwd)
	if project != "" {
		ctx += fmt.Sprintf(", Project: %s", project)
	}
	return ctx
}

func fullContext() string {
	ctx := envContext()
	tc := toolContext()
	if tc != "" {
		ctx += "\n\n" + tc
	}
	return ctx
}

func historyContext(history []message) string {
	contextMessages := history
	if len(contextMessages) > 10 {
		contextMessages = contextMessages[len(contextMessages)-10:]
	}
	if len(contextMessages) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("Recent conversation:\n")
	for _, m := range contextMessages {
		switch m.role {
		case roleUser:
			fmt.Fprintf(&sb, "User: %s\n", m.content)
		case roleAI:
			fmt.Fprintf(&sb, "Assistant: %s\n", m.content)
		case roleOutput:
			fmt.Fprintf(&sb, "Output: %s\n", truncate(m.content, 300))
		}
	}
	return sb.String()
}

func callOllama(prompt string, maxTokens int) (string, error) {
	return callOllamaWithTemp(prompt, maxTokens, 0.2)
}

func callOllamaWithTemp(prompt string, maxTokens int, temperature float64) (string, error) {
	// Thinking models need more tokens since thinking eats into the budget
	tokenBudget := maxTokens * 4

	reqBody := ollamaRequest{
		Model:  modelName(),
		Prompt: prompt,
		Stream: false,
		Options: map[string]any{
			"num_predict": tokenBudget,
			"temperature": temperature,
		},
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	resp, err := http.Post(ollamaHost()+"/api/generate", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("cannot reach Ollama at %s — is it running?", ollamaHost())
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama returned status %d", resp.StatusCode)
	}

	var result ollamaResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}

	// Use response if available, fall back to thinking field for thinking models
	text := strings.TrimSpace(result.Response)
	if text == "" && result.Thinking != "" {
		// Extract the useful part from thinking — look for the actual answer
		text = extractFromThinking(result.Thinking)
	}

	return text, nil
}

// extractFromThinking pulls the actual answer from a thinking model's reasoning.
func extractFromThinking(thinking string) string {
	thinking = strings.TrimSpace(thinking)

	// Look for common patterns where the model states its final answer
	markers := []string{
		"Final answer:", "The answer is:", "Result:", "Command:",
		"The command is:", "Output:", "Response:",
	}
	lower := strings.ToLower(thinking)
	for _, m := range markers {
		if idx := strings.LastIndex(lower, strings.ToLower(m)); idx >= 0 {
			after := strings.TrimSpace(thinking[idx+len(m):])
			if nl := strings.Index(after, "\n"); nl > 0 {
				return strings.TrimSpace(after[:nl])
			}
			return after
		}
	}

	// Fall back to last non-empty line
	lines := strings.Split(thinking, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line != "" && !strings.HasPrefix(line, "*") && !strings.HasPrefix(line, "#") {
			return line
		}
	}

	return thinking
}

// Phase 1: Understand — restate what the user wants precisely.
func phaseUnderstand(input string, history []message) (string, error) {
	prompt := fmt.Sprintf(`You translate casual requests into precise tasks. Restate in one sentence. Do NOT change the meaning. Do NOT substitute a different task. Just clarify what they said.

IMPORTANT: If an installed tool is relevant to the request, mention it by name.

%s
%s
User: "show me the weather"
Task: Display the current weather forecast.

User: "what docker containers are running"
Task: List all running Docker containers.

User: "how much ram am i using"
Task: Show current memory usage.

User: "upload this file to s3"
Task: Upload a file to Amazon S3 using yelo (installed).

User: "what ports are exposed to the internet"
Task: Show ports exposed to the internet, including cloudflared tunnels via tunnels (installed).

User: "show me recent git commits"
Task: Display the recent git commit history.

User: "whats using the most space"
Task: Show disk usage per item sorted by size, largest last.

User: "start a tunnel"
Task: Start a cloudflared tunnel using tunnels (installed).

User: "compress this folder"
Task: Create a compressed archive of the current directory.

User: "%s"
Task:`, fullContext(), historyContext(history), input)

	return callOllama(prompt, 60)
}

// Phase 2: Plan — decide the approach.
func phasePlan(input string, understood string) (string, error) {
	prompt := fmt.Sprintf(`Name the shell command(s) and flags to use. One line. No markdown. No backticks.

RULE: Always prefer an installed tool over a generic alternative. Check the installed tools list below.

%s

Task: Display the current weather forecast.
Plan: Use curl wttr.in for a terminal weather report.

Task: List all running Docker containers.
Plan: Use docker ps to list running containers.

Task: Upload a file to Amazon S3.
Plan: Use yelo put (installed) instead of aws s3 cp.

Task: Show ports exposed to the internet.
Plan: Use tunnels list (installed) to show cloudflared tunnel routes, and lsof -i -P -n for listening ports.

Task: Start a cloudflared tunnel.
Plan: Use tunnels start (installed) instead of cloudflared tunnel run.

Task: Display the recent git commit history.
Plan: Use git log --oneline -10.

Task: Show disk usage per item sorted by size, largest last.
Plan: Use du -sh * piped to sort -h.

Task: %s
Plan:`, fullContext(), understood)

	return callOllama(prompt, 60)
}

// phaseGenerate creates a single command candidate.
// Each variation uses a different temperature and instruction to get diverse results.
func phaseGenerate(understood string, plan string, variation int) (string, error) {
	instructions := []string{
		"Output ONLY a shell command. No explanation. No markdown. No backticks. Just the raw command on one line.",
		"Give a DIFFERENT shell command that achieves the same goal using a different tool or approach. Output ONLY the command. No explanation.",
		"You MUST use one of the installed tools listed above if any is relevant. Output ONLY the command. No explanation. No markdown. No backticks.",
	}
	temperatures := []float64{0.2, 0.5, 0.8}

	instruction := instructions[variation%len(instructions)]
	temp := temperatures[variation%len(temperatures)]

	// For the tool-focused variation, add tool-specific examples
	toolExamples := ""
	if variation == 2 {
		toolExamples = `
Task: Upload a file to S3.
Approach: Use yelo put (installed tool).
yelo put myfile.txt

Task: Show exposed ports and tunnels.
Approach: Use tunnels list (installed tool).
tunnels list

Task: Start a cloudflared tunnel.
Approach: Use tunnels start (installed tool).
tunnels start

`
	}

	prompt := fmt.Sprintf(`%s

%s
%s
Task: Display the current weather forecast.
Approach: Use curl wttr.in.
curl wttr.in

Task: List all running Docker containers.
Approach: Use docker ps.
docker ps

Task: Show current memory usage.
Approach: Use vm_stat on macOS.
vm_stat

Task: Show disk usage per item sorted by size.
Approach: Use du -sh * | sort -h.
du -sh * | sort -h

Task: %s
Approach: %s
`, instruction, fullContext(), toolExamples, understood, plan)

	return callOllamaWithTemp(prompt, 100, temp)
}

// phaseEvaluate picks the best command from candidates.
func phaseEvaluate(understood string, candidates []string) (string, error) {
	var sb strings.Builder
	for i, c := range candidates {
		fmt.Fprintf(&sb, "%d. %s\n", i+1, c)
	}

	prompt := fmt.Sprintf(`Pick the best shell command for this task. Reply with ONLY the command, nothing else. No explanation. No number. Just the command.

Task: %s

Candidates:
%s
Best command:`, understood, sb.String())

	return callOllama(prompt, 100)
}

// phaseSummarize takes command output and gives a human-friendly summary.
func phaseSummarize(userRequest string, command string, output string) (string, error) {
	// Truncate long output
	if len(output) > 1500 {
		output = output[:1500] + "\n... (truncated)"
	}

	prompt := fmt.Sprintf(`The user asked: "%s"
The command "%s" produced this output:

%s

Give a brief, friendly summary of the results. Be conversational. If it's a list, mention how many items and highlight interesting ones. If it's numbers, put them in context. 2-3 sentences max.

Summary:`, userRequest, command, output)

	return callOllama(prompt, 120)
}

// phaseProgress is sent between phases to update the TUI.
type phaseProgress struct {
	phase   string // "understand", "plan", "candidates", "evaluate"
	content string
	err     error
	done    bool
}

const numCandidates = 3

// generate runs the full pipeline, sending progress via channel.
func generate(input string, history []message, progress chan<- phaseProgress) {
	// Phase 1: Understand
	understood, err := phaseUnderstand(input, history)
	if err != nil {
		progress <- phaseProgress{phase: "understand", err: err}
		return
	}
	understood = cleanLine(understood)
	progress <- phaseProgress{phase: "understand", content: understood}

	// Phase 2: Plan
	plan, err := phasePlan(input, understood)
	if err != nil {
		progress <- phaseProgress{phase: "plan", err: err}
		return
	}
	plan = cleanLine(plan)
	progress <- phaseProgress{phase: "plan", content: plan}

	// Phase 3: Generate N candidates in parallel
	type candidateResult struct {
		cmd string
		err error
	}
	results := make(chan candidateResult, numCandidates)
	for i := 0; i < numCandidates; i++ {
		go func(v int) {
			cmd, err := phaseGenerate(understood, plan, v)
			results <- candidateResult{cmd: extractCommand(cmd), err: err}
		}(i)
	}

	var candidates []string
	seen := make(map[string]bool)
	for i := 0; i < numCandidates; i++ {
		r := <-results
		if r.err == nil && r.cmd != "" {
			cleaned := extractCommand(r.cmd)
			if !seen[cleaned] {
				seen[cleaned] = true
				candidates = append(candidates, cleaned)
			}
		}
	}

	if len(candidates) == 0 {
		progress <- phaseProgress{phase: "candidates", err: fmt.Errorf("no candidates generated")}
		return
	}

	// Show candidates
	progress <- phaseProgress{phase: "candidates", content: fmt.Sprintf("%d candidates generated", len(candidates))}

	// If only 1 unique candidate, use it directly
	if len(candidates) == 1 {
		progress <- phaseProgress{phase: "evaluate", content: candidates[0], done: true}
		return
	}

	// Phase 4: Evaluate — pick the best
	best, err := phaseEvaluate(understood, candidates)
	if err != nil {
		// Fallback to first candidate
		progress <- phaseProgress{phase: "evaluate", content: candidates[0], done: true}
		return
	}
	best = extractCommand(best)
	if best == "" {
		best = candidates[0]
	}
	progress <- phaseProgress{phase: "evaluate", content: best, done: true}
}

// extractCommand aggressively pulls a clean command from model output.
func extractCommand(raw string) string {
	raw = strings.TrimSpace(raw)

	// Remove code fences
	fenceRe := regexp.MustCompile("(?s)```(?:bash|sh|shell|zsh)?\\s*\\n?(.*?)\\n?```")
	if m := fenceRe.FindStringSubmatch(raw); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}

	// Remove inline backticks
	raw = strings.Trim(raw, "`")

	// Take just the first line that looks like a command
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "$ ")
		line = strings.TrimPrefix(line, "> ")
		if line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "//") {
			return line
		}
	}
	return raw
}

// cleanLine strips markdown, bullets, code fences, and prefixes from a response.
func cleanLine(s string) string {
	s = strings.TrimSpace(s)
	// Remove code fences entirely
	fenceRe := regexp.MustCompile("(?s)```(?:\\w+)?\\n?(.*?)```")
	if m := fenceRe.FindStringSubmatch(s); len(m) == 2 {
		s = strings.TrimSpace(m[1])
	}
	// Remove standalone fence markers
	s = strings.TrimPrefix(s, "```sh")
	s = strings.TrimPrefix(s, "```bash")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	// Remove inline backticks
	s = strings.ReplaceAll(s, "`", "")
	// Remove markdown formatting
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	// Remove leading bullets/numbers
	s = regexp.MustCompile(`^[\d]+\.\s*`).ReplaceAllString(s, "")
	s = strings.TrimPrefix(s, "- ")
	s = strings.TrimPrefix(s, "• ")
	// Remove "Task:" or "Plan:" prefix if model echoed it
	s = strings.TrimPrefix(s, "Task: ")
	s = strings.TrimPrefix(s, "Plan: ")
	// Take first meaningful line if multi-line
	if idx := strings.Index(s, "\n"); idx > 0 {
		s = s[:idx]
	}
	return strings.TrimSpace(s)
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
