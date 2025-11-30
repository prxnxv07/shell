package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var _ = fmt.Fprint
var _ = os.Stdout

// findExecutable searches for cmd in PATH and returns the full path if found & executable.
func findExecutable(cmd string) (string, bool) {
	pathEnv := os.Getenv("PATH")
	if pathEnv == "" {
		return "", false
	}

	dirs := strings.Split(pathEnv, string(os.PathListSeparator))

	for _, dir := range dirs {
		if dir == "" {
			// Empty entry means current directory
			dir = "."
		}

		fullPath := filepath.Join(dir, cmd)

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
			return fullPath, true
		}
	}

	return "", false
}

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
		cmdName := parts[0]

		// builtin exit
		if cmdName == "exit" {
			os.Exit(0)
		}

		// builtin echo
		if cmdName == "echo" {
			fmt.Println(strings.Join(parts[1:], " "))
			continue
		}

		// builtin type
		if cmdName == "type" {
			if len(parts) < 2 {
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

			// 2. Search in PATH for external executable
			if fullPath, ok := findExecutable(arg); ok {
				fmt.Printf("%s is %s\n", arg, fullPath)
			} else {
				fmt.Printf("%s: not found\n", arg)
			}
			continue
		}

		// Non-builtin: run external program
		fullPath, ok := findExecutable(cmdName)
		if !ok {
			fmt.Printf("%s: command not found\n", cmdName)
			continue
		}

		// Execute external program with arguments
		cmd := exec.Command(fullPath, parts[1:]...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr

		_ = cmd.Run() // Ignore error for now as Codecrafters doesn't require special handling
	}
}
