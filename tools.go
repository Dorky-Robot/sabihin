package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// toolEntry is a single tool in the persistent index.
type toolEntry struct {
	Name     string `json:"name"`
	Desc     string `json:"desc"`     // extracted from --help
	HelpFlag string `json:"help_flag"` // flag used to get help
	Priority bool   `json:"priority"` // Dorky Robot ecosystem = high priority
}

// toolIndex is the persistent on-disk cache.
type toolIndex struct {
	Hash  string      `json:"hash"`  // hash of sorted installed tool names
	Tools []toolEntry `json:"tools"`
}

// knownTools maps command names to their help flags and whether they're priority.
var knownTools = map[string]struct {
	helpFlag string
	priority bool // Dorky Robot tools get special treatment in prompts
}{
	// Dorky Robot ecosystem — priority tools
	"yelo":     {"--help", true},
	"tunnels":  {"--help", true},
	"katulong": {"--help", true},
	"abot":     {"--help", true},

	// Common dev tools
	"docker":     {"--help", false},
	"git":        {"--help", false},
	"kubectl":    {"--help", false},
	"helm":       {"--help", false},
	"terraform":  {"--help", false},
	"aws":        {"help", false},
	"gcloud":     {"--help", false},
	"az":         {"--help", false},
	"gh":         {"--help", false},
	"fly":        {"--help", false},
	"heroku":     {"--help", false},
	"vercel":     {"--help", false},
	"railway":    {"--help", false},
	"supabase":   {"--help", false},
	"redis-cli":  {"--help", false},
	"psql":       {"--help", false},
	"mysql":      {"--help", false},
	"mongosh":    {"--help", false},
	"ffmpeg":     {"-h", false},
	"imagemagick": {"--help", false},
	"convert":    {"--help", false},
	"jq":         {"--help", false},
	"yq":         {"--help", false},
	"httpie":     {"--help", false},
	"http":       {"--help", false},
	"curl":       {"--help", false},
	"wget":       {"--help", false},
	"rsync":      {"--help", false},
	"tmux":       {"-V", false},
	"screen":     {"--help", false},
	"ollama":     {"--help", false},
	"claude":     {"--help", false},
	"npm":        {"--help", false},
	"yarn":       {"--help", false},
	"pnpm":       {"--help", false},
	"bun":        {"--help", false},
	"cargo":      {"--help", false},
	"go":         {"help", false},
	"pip":        {"--help", false},
	"brew":       {"--help", false},
}

func cacheDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "sabihin")
}

func indexPath() string {
	return filepath.Join(cacheDir(), "tools.json")
}

// installedToolNames returns sorted list of known tools that exist in PATH.
func installedToolNames() []string {
	var names []string
	for name := range knownTools {
		if path, err := exec.LookPath(name); err == nil && path != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// hashNames produces a short hash of the tool name list for change detection.
func hashNames(names []string) string {
	h := sha256.Sum256([]byte(strings.Join(names, ",")))
	return fmt.Sprintf("%x", h[:8])
}

// extractHelpSummary runs <tool> <flag> and pulls out a compact description.
func extractHelpSummary(name, helpFlag string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, name, helpFlag)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}

	return summarizeHelp(name, string(out))
}

// summarizeHelp extracts the most useful lines from --help output.
// Returns a compact summary: description + available commands/subcommands.
func summarizeHelp(toolName string, helpText string) string {
	lines := strings.Split(helpText, "\n")
	var desc string
	var commands []string
	inCommandSection := false

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			inCommandSection = false
			continue
		}

		lower := strings.ToLower(trimmed)

		// Detect command section headers
		if lower == "commands:" || lower == "available commands:" ||
			strings.HasPrefix(lower, "commands") || strings.HasPrefix(lower, "tunnel lifecycle") ||
			strings.HasPrefix(lower, "route commands") || strings.HasPrefix(lower, "quick start") {
			inCommandSection = true
			continue
		}

		// Stop at options/flags section
		if lower == "options:" || lower == "flags:" || lower == "global options:" ||
			strings.HasPrefix(lower, "usage:") {
			inCommandSection = false
			continue
		}

		// Skip noise
		if strings.HasPrefix(lower, "version") ||
			strings.HasPrefix(trimmed, "---") || strings.HasPrefix(trimmed, "===") ||
			strings.HasPrefix(lower, "copyright") || strings.HasPrefix(lower, "license") ||
			strings.HasPrefix(lower, "for more") || strings.HasPrefix(lower, "see ") ||
			strings.HasPrefix(lower, "learn more") || strings.HasPrefix(trimmed, "http") {
			continue
		}

		// Grab first meaningful line as description
		if desc == "" && len(trimmed) > 5 && !strings.HasPrefix(trimmed, "-") {
			desc = trimmed
			continue
		}

		// Extract subcommands from indented lines in command sections
		if inCommandSection || strings.HasPrefix(rawLine, "  ") || strings.HasPrefix(rawLine, "\t") {
			parts := strings.Fields(trimmed)
			if len(parts) >= 1 {
				cmd := parts[0]
				// Filter out flags, paths, brackets, and noise
				cmd = strings.TrimRight(cmd, ",:;")
				if len(cmd) > 1 && len(cmd) < 20 &&
					!strings.HasPrefix(cmd, "-") &&
					!strings.HasPrefix(cmd, "[") &&
					!strings.HasPrefix(cmd, "(") &&
					!strings.HasPrefix(cmd, "<") &&
					!strings.HasPrefix(cmd, "\"") &&
					!strings.Contains(cmd, "/") &&
					!strings.Contains(cmd, "=") &&
					!strings.Contains(cmd, ".") &&
					cmd == strings.ToLower(cmd) &&
					cmd != toolName && cmd != "help" && cmd != "the" && cmd != "an" &&
					cmd != "using" && cmd != "each" && cmd != "from" && cmd != "string" &&
					cmd != "details" && cmd != "source" && cmd != "man" {
					// Deduplicate
					found := false
					for _, c := range commands {
						if c == cmd {
							found = true
							break
						}
					}
					if !found {
						commands = append(commands, cmd)
					}
				}
			}
		}

		if len(commands) > 20 {
			break
		}
	}

	if desc == "" {
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line != "" && len(line) > 3 {
				desc = line
				break
			}
		}
	}

	result := desc
	if len(commands) > 0 {
		result += " | Commands: " + strings.Join(commands, ", ")
	}
	return result
}

// loadOrBuildIndex loads the cached tool index, rebuilding if the installed set changed.
func loadOrBuildIndex() *toolIndex {
	names := installedToolNames()
	currentHash := hashNames(names)

	// Try loading cached index
	if data, err := os.ReadFile(indexPath()); err == nil {
		var idx toolIndex
		if json.Unmarshal(data, &idx) == nil && idx.Hash == currentHash {
			return &idx
		}
	}

	// Rebuild: scan help output for each installed tool in parallel
	idx := &toolIndex{Hash: currentHash}
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, name := range names {
		info := knownTools[name]
		wg.Add(1)
		go func(name string, helpFlag string, priority bool) {
			defer wg.Done()
			desc := extractHelpSummary(name, helpFlag)
			entry := toolEntry{
				Name:     name,
				Desc:     desc,
				HelpFlag: helpFlag,
				Priority: priority,
			}
			mu.Lock()
			idx.Tools = append(idx.Tools, entry)
			mu.Unlock()
		}(name, info.helpFlag, info.priority)
	}

	wg.Wait()

	// Sort: priority tools first, then alphabetical
	sort.Slice(idx.Tools, func(i, j int) bool {
		if idx.Tools[i].Priority != idx.Tools[j].Priority {
			return idx.Tools[i].Priority
		}
		return idx.Tools[i].Name < idx.Tools[j].Name
	})

	// Persist to disk
	os.MkdirAll(cacheDir(), 0o755)
	if data, err := json.MarshalIndent(idx, "", "  "); err == nil {
		os.WriteFile(indexPath(), data, 0o644)
	}

	return idx
}

// Cached index for the current run
var (
	cachedIndex     *toolIndex
	cachedIndexOnce sync.Once
)

func getToolIndex() *toolIndex {
	cachedIndexOnce.Do(func() {
		cachedIndex = loadOrBuildIndex()
	})
	return cachedIndex
}

// toolContext builds the prompt snippet from the tool index.
// Priority tools (Dorky Robot ecosystem) get a separate prominent section.
func toolContext() string {
	idx := getToolIndex()
	if idx == nil || len(idx.Tools) == 0 {
		return ""
	}

	var sb strings.Builder

	// Separate priority and standard tools
	var priority, standard []toolEntry
	for _, t := range idx.Tools {
		if t.Priority {
			priority = append(priority, t)
		} else {
			standard = append(standard, t)
		}
	}

	if len(priority) > 0 {
		sb.WriteString("PREFERRED TOOLS (always use these instead of generic alternatives):\n")
		for _, t := range priority {
			sb.WriteString("  ")
			sb.WriteString(t.Name)
			if t.Desc != "" {
				sb.WriteString(" — ")
				sb.WriteString(t.Desc)
			}
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}

	if len(standard) > 0 {
		sb.WriteString("Other installed tools:\n")
		for _, t := range standard {
			sb.WriteString("  ")
			sb.WriteString(t.Name)
			if t.Desc != "" {
				sb.WriteString(" — ")
				sb.WriteString(t.Desc)
			}
			sb.WriteString("\n")
		}
	}

	return sb.String()
}

// preloadTools runs tool index loading in background so it's ready when needed.
func preloadTools() {
	go func() {
		_ = getToolIndex()
	}()
}

// toolDiscoveryTimeout is how long we wait for tool discovery.
const toolDiscoveryTimeout = 2 * time.Second
