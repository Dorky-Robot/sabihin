package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

// ANSI colors
const (
	reset   = "\033[0m"
	bold    = "\033[1m"
	dim     = "\033[2m"
	italic  = "\033[3m"
	pink    = "\033[38;5;205m"
	green   = "\033[38;5;10m"
	yellow  = "\033[38;5;11m"
	gray    = "\033[38;5;243m"
	dimGray = "\033[38;5;240m"
	red     = "\033[38;5;9m"
	cyan    = "\033[38;5;14m"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type spinner struct {
	mu      sync.Mutex
	label   string
	running bool
	done    chan struct{}
}

func newSpinner(label string) *spinner {
	return &spinner{label: label, done: make(chan struct{})}
}

func (s *spinner) start() {
	s.running = true
	go func() {
		i := 0
		for {
			select {
			case <-s.done:
				return
			default:
				s.mu.Lock()
				label := s.label
				s.mu.Unlock()
				frame := spinnerFrames[i%len(spinnerFrames)]
				fmt.Fprintf(os.Stderr, "\r  %s%s%s %s%s%s", pink, frame, reset, dimGray, label, reset)
				i++
				time.Sleep(80 * time.Millisecond)
			}
		}
	}()
}

func (s *spinner) update(label string) {
	s.mu.Lock()
	s.label = label
	s.mu.Unlock()
}

func (s *spinner) stop() {
	s.running = false
	close(s.done)
	fmt.Fprintf(os.Stderr, "\r\033[K") // clear line
}

func showPhase(name string, content string) {
	fmt.Fprintf(os.Stderr, "\r\033[K") // clear spinner line
	fmt.Fprintf(os.Stderr, "  %s%s%s  %s%s%s\n", pink, name, reset, gray+italic, content, reset)
}

func run(input string) {
	sp := newSpinner("understanding...")
	sp.start()

	// Phase 1: Understand
	understood, err := phaseUnderstand(input, nil)
	if err != nil {
		sp.stop()
		fmt.Fprintf(os.Stderr, "  %serror: %s%s\n", red, err, reset)
		os.Exit(1)
	}
	understood = cleanLine(understood)
	showPhase("understand", understood)

	// Phase 2: Plan
	sp.update("planning...")
	plan, err := phasePlan(input, understood)
	if err != nil {
		sp.stop()
		fmt.Fprintf(os.Stderr, "  %serror: %s%s\n", red, err, reset)
		os.Exit(1)
	}
	plan = cleanLine(plan)
	showPhase("plan", plan)

	// Phase 3: Generate candidates in parallel
	sp.update("generating candidates...")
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
		sp.stop()
		fmt.Fprintf(os.Stderr, "  %serror: no candidates generated%s\n", red, reset)
		os.Exit(1)
	}

	sp.stop()

	// Show candidates and let user pick
	selected := selectCommand(candidates)
	if selected == "" {
		fmt.Fprintf(os.Stderr, "  %scancelled%s\n", dimGray, reset)
		return
	}

	// Run it
	fmt.Fprintf(os.Stderr, "\r\033[K")

	output, execErr := executeCommand(selected)

	output = strings.TrimRight(output, "\n")
	if output != "" {
		fmt.Println(output)
	}
	if execErr != nil && output == "" {
		fmt.Fprintf(os.Stderr, "  %serror: %s%s\n", red, execErr, reset)
		os.Exit(1)
	}
}

// selectCommand shows candidates and lets user tab through them.
// Returns the selected command or "" if cancelled.
func selectCommand(candidates []string) string {
	current := 0

	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		return ""
	}
	defer term.Restore(fd, oldState)

	renderSelection := func() {
		// Clear previous render: move up and clear for each candidate + prompt lines
		// First render won't need clearing
		cmd := candidates[current]

		// Show the command
		fmt.Fprintf(os.Stderr, "\r\033[K")
		fmt.Fprintf(os.Stderr, "\n  %s%s→%s %s%s%s%s\n", green, bold, reset, yellow, bold, cmd, reset)

		if isDangerous(cmd) {
			fmt.Fprintf(os.Stderr, "  %s⚠ dangerous%s  ", red+bold, reset)
		}

		// Show navigation hint
		if len(candidates) > 1 {
			fmt.Fprintf(os.Stderr, "\n  %s[%d/%d]%s  ", dimGray, current+1, len(candidates), reset)
			fmt.Fprintf(os.Stderr, "%stab%s next · %senter%s run · %sesc%s cancel", dimGray, reset, dimGray, reset, dimGray, reset)
		} else {
			fmt.Fprintf(os.Stderr, "\n  %senter%s run · %sesc%s cancel", dimGray, reset, dimGray, reset)
		}
	}

	clearSelection := func() {
		// Move up 3 lines and clear them (command line + blank + prompt)
		lines := 3
		for i := 0; i < lines; i++ {
			fmt.Fprintf(os.Stderr, "\033[A\033[K")
		}
	}

	renderSelection()

	buf := make([]byte, 3)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			return ""
		}

		// Enter — run current selection
		if n == 1 && (buf[0] == '\r' || buf[0] == '\n') {
			fmt.Fprintf(os.Stderr, "\n")
			return candidates[current]
		}

		// Esc
		if n == 1 && buf[0] == 27 {
			// Check if it's just esc (not an escape sequence)
			// Read with a tiny timeout to see if more bytes follow
			// For simplicity, check if we got 3 bytes (arrow key sequence)
			if n == 1 {
				fmt.Fprintf(os.Stderr, "\n")
				return ""
			}
		}

		// Ctrl-C
		if n == 1 && buf[0] == 3 {
			fmt.Fprintf(os.Stderr, "\n")
			return ""
		}

		// Tab or right arrow — next candidate
		isTab := n == 1 && buf[0] == '\t'
		isRight := n == 3 && buf[0] == 27 && buf[1] == '[' && buf[2] == 'C'
		isDown := n == 3 && buf[0] == 27 && buf[1] == '[' && buf[2] == 'B'

		// Shift-tab or left arrow — previous candidate
		isLeft := n == 3 && buf[0] == 27 && buf[1] == '[' && buf[2] == 'D'
		isUp := n == 3 && buf[0] == 27 && buf[1] == '[' && buf[2] == 'A'

		if (isTab || isRight || isDown) && len(candidates) > 1 {
			clearSelection()
			current = (current + 1) % len(candidates)
			renderSelection()
		}

		if (isLeft || isUp) && len(candidates) > 1 {
			clearSelection()
			current = (current - 1 + len(candidates)) % len(candidates)
			renderSelection()
		}

		// Arrow escape sequences are 3 bytes, so if we got an esc
		// as part of a 3-byte sequence, it was handled above.
		// Standalone esc is only 1 byte.
		if n == 3 && buf[0] == 27 && buf[1] == '[' {
			// Already handled arrow keys above, skip unknown sequences
			continue
		}
	}
}
