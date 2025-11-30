package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var _ = fmt.Fprint
var _ = os.Stdout

func main() {
	reader := bufio.NewReader(os.Stdin)

	for {
		fmt.Fprint(os.Stdout, "$ ")

		command, err := reader.ReadString('\n')
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error reading input:", err)
			os.Exit(1)
		}

		line := strings.TrimSpace(command)
		if line == "" {
			continue
		}

		parts := strings.Fields(line)

		// builtin exit
		if parts[0] == "exit" {
			os.Exit(0)
		}

		// builtin echo
		if parts[0] == "echo" {
			fmt.Println(strings.Join(parts[1:], " "))
			continue
		}

		// builtin type
		if parts[0] == "type" {
			if len(parts) < 2 {
				// Not specified, but we can mimic "not found" style
				fmt.Println("type: not found")
				continue
			}

			arg := parts[1]

			// list of builtins
			builtins := map[string]bool{
				"echo": true,
				"exit": true,
				"type": true,
			}

			// 1. Check if builtin
			if builtins[arg] {
				fmt.Printf("%s is a shell builtin\n", arg)
				continue
			}

			// 2. Search in PATH
			pathEnv := os.Getenv("PATH")
			if pathEnv == "" {
				fmt.Printf("%s: not found\n", arg)
				continue
			}

			dirs := strings.Split(pathEnv, string(os.PathListSeparator))
			found := false

			for _, dir := range dirs {
				if dir == "" {
					// Empty entry in PATH usually means current directory
					dir = "."
				}

				fullPath := filepath.Join(dir, arg)

				info, err := os.Stat(fullPath)
				if err != nil {
					// file does not exist or cannot be stat'ed; skip
					continue
				}

				// skip if directory or non-regular
				if !info.Mode().IsRegular() {
					continue
				}

				// Check execute permissions: any of the exec bits set
				if info.Mode()&0111 != 0 {
					fmt.Printf("%s is %s\n", arg, fullPath)
					found = true
					break
				}
				// If file exists but is not executable, skip (as per spec)
			}

			if !found {
				fmt.Printf("%s: not found\n", arg)
			}
			continue
		}

		// unknown command
		fmt.Println(line + ": command not found")
	}
}
