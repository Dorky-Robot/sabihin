package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Println("usage: ai <what you want to do>")
		fmt.Println("  e.g. ai show me all the large files")
		os.Exit(0)
	}

	preloadTools() // discover installed tools in background
	input := strings.Join(args, " ")
	run(input)
}
