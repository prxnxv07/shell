package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/chzyer/readline"
)

// ShellCompleter implements the readline.AutoCompleter interface
type ShellCompleter struct{}

// Do is called by readline when the user presses Tab
func (c *ShellCompleter) Do(line []rune, pos int) (newLine [][]rune, length int) {
	var startIdx int
	// Find the start of the current word by scanning backwards for a space
	for i := pos - 1; i >= 0; i-- {
		if line[i] == ' ' {
			startIdx = i + 1
			break
		}
	}

	// Extract the prefix the user has typed so far
	prefix := string(line[startIdx:pos])

	// If empty, standard shells might list all commands, but for this simplified
	// shell we can return early or treat it as "match everything".
	// The tests typically provide a prefix.
	if prefix == "" {
		return nil, 0
	}

	candidates := []string{}
	seen := make(map[string]bool)

	// Helper to add candidates while avoiding duplicates
	addCandidate := func(name string) {
		if !seen[name] {
			candidates = append(candidates, name)
			seen[name] = true
		}
	}

	// 1. Check Builtins
	builtins := []string{"echo", "exit", "type"}
	for _, b := range builtins {
		if strings.HasPrefix(b, prefix) {
			addCandidate(b)
		}
	}

	// 2. Check External Commands in PATH
	pathEnv := os.Getenv("PATH")
	if pathEnv != "" {
		// Split PATH based on OS-specific separator
		dirs := filepath.SplitList(pathEnv)
		for _, dir := range dirs {
			// Skip empty or invalid directories
			if dir == "" {
				continue
			}

			// Read directory entries
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue // graceful handling of bad PATH entries
			}

			for _, entry := range entries {
				// We only care about files (or symlinks to files)
				if entry.IsDir() {
					continue
				}

				name := entry.Name()
				// Check if filename matches prefix
				if strings.HasPrefix(name, prefix) {
					// Check if executable
					info, err := entry.Info()
					if err != nil {
						continue
					}
					
					// Check executable bit (0111) matches any user/group/other
					if info.Mode()&0111 != 0 {
						addCandidate(name)
					}
				}
			}
		}
	}

	// 3. Handle Matches
	if len(candidates) == 0 {
		// No matches: ring bell
		fmt.Print("\x07")
		return nil, 0
	}

	if len(candidates) == 1 {
		// Single match: complete it
		match := candidates[0]
		suffix := match[len(prefix):] + " "
		return [][]rune{[]rune(suffix)}, 0
	}

	// Multiple matches: in this simplified shell, we do nothing (return nil).
	// Standard shells might beep or show the list of candidates.
	// We'll optionally ring the bell to indicate ambiguity if desired, 
	// but strictly returning nil preserves input which is the safe default.
	fmt.Print("\x07")
	return nil, 0
}

func findExecutable(cmd string) (string, bool) {
	pathEnv := os.Getenv("PATH")
	if pathEnv == "" {
		return "", false
	}

	dirs := filepath.SplitList(pathEnv)

	for _, dir := range dirs {
		if dir == "" {
			dir = "."
		}

		fullPath := filepath.Join(dir, cmd)

		info, err := os.Stat(fullPath)
		if err != nil {
			continue
		}

		if !info.Mode().IsRegular() {
			continue
		}

		if info.Mode()&0111 != 0 {
			return fullPath, true
		}
	}

	return "", false
}

func parseArgs(line string) []string {
	var args []string
	var b strings.Builder
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(line); i++ {
		ch := line[i]

		if escaped {
			b.WriteByte(ch)
			escaped = false
			continue
		}

		if !inSingle && !inDouble && ch == '\\' {
			escaped = true
			continue
		}

		if inSingle {
			if ch == '\'' {
				inSingle = false
			} else {
				b.WriteByte(ch)
			}
			continue
		}

		if inDouble {
			if ch == '"' {
				inDouble = false
				continue
			}
			if ch == '\\' {
				if i+1 < len(line) {
					next := line[i+1]
					if next == '"' || next == '\\' {
						b.WriteByte(next)
						i++
						continue
					}
				}
				b.WriteByte('\\')
				continue
			}
			b.WriteByte(ch)
			continue
		}

		if ch == '\'' {
			inSingle = true
			continue
		}
		if ch == '"' {
			inDouble = true
			continue
		}

		if ch == ' ' || ch == '\t' {
			if b.Len() > 0 {
				args = append(args, b.String())
				b.Reset()
			}
			continue
		}

		b.WriteByte(ch)
	}

	if b.Len() > 0 {
		args = append(args, b.String())
	}

	return args
}

func main() {
	rl, err := readline.NewEx(&readline.Config{
		Prompt:       "$ ",
		AutoComplete: &ShellCompleter{},
		VimMode:      false,
	})
	if err != nil {
		panic(err)
	}
	defer rl.Close()

	for {
		line, err := rl.Readline()
		if err != nil {
			break
		}

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		parts := parseArgs(line)
		if len(parts) == 0 {
			continue
		}

		// --------- Redirection Handling ---------
		redirectOutFile := ""
		redirectOutAppend := false
		redirectErrFile := ""
		redirectErrAppend := false
		var filtered []string

		for i := 0; i < len(parts); i++ {
			token := parts[i]
			switch token {
			case ">", "1>":
				if i+1 < len(parts) {
					redirectOutFile = parts[i+1]
					redirectOutAppend = false
					i++
				}
			case ">>", "1>>":
				if i+1 < len(parts) {
					redirectOutFile = parts[i+1]
					redirectOutAppend = true
					i++
				}
			case "2>":
				if i+1 < len(parts) {
					redirectErrFile = parts[i+1]
					redirectErrAppend = false
					i++
				}
			case "2>>":
				if i+1 < len(parts) {
					redirectErrFile = parts[i+1]
					redirectErrAppend = true
					i++
				}
			default:
				filtered = append(filtered, token)
			}
		}

		parts = filtered
		if len(parts) == 0 {
			continue
		}

		out := os.Stdout
		errOut := os.Stderr
		var outFile *os.File
		var errFile *os.File

		if redirectOutFile != "" {
			flag := os.O_CREATE | os.O_WRONLY
			if redirectOutAppend {
				flag |= os.O_APPEND
			} else {
				flag |= os.O_TRUNC
			}
			f, ferr := os.OpenFile(redirectOutFile, flag, 0644)
			if ferr != nil {
				fmt.Fprintf(os.Stderr, "cannot open %s\n", redirectOutFile)
			} else {
				outFile = f
				out = f
				defer outFile.Close()
			}
		}

		if redirectErrFile != "" {
			flag := os.O_CREATE | os.O_WRONLY
			if redirectErrAppend {
				flag |= os.O_APPEND
			} else {
				flag |= os.O_TRUNC
			}
			f, ferr := os.OpenFile(redirectErrFile, flag, 0644)
			if ferr != nil {
				fmt.Fprintf(os.Stderr, "cannot open %s\n", redirectErrFile)
			} else {
				errFile = f
				errOut = f
				defer errFile.Close()
			}
		}

		cmdName := parts[0]

		// ---------------- BUILTINS ----------------

		if cmdName == "exit" {
			os.Exit(0)
		}

		if cmdName == "pwd" {
			cwd, err := os.Getwd()
			if err != nil {
				fmt.Fprintln(errOut, "pwd: error")
			} else {
				fmt.Fprintln(out, cwd)
			}
			continue
		}

		if cmdName == "cd" {
			if len(parts) < 2 {
				continue
			}
			target := parts[1]
			original := parts[1]

			if target == "~" {
				home := os.Getenv("HOME")
				if home == "" {
					fmt.Fprintln(errOut, "cd: HOME not set")
					continue
				}
				target = home
			}

			info, err := os.Stat(target)
			if err != nil || !info.IsDir() {
				fmt.Fprintf(errOut, "cd: %s: No such file or directory\n", original)
				continue
			}

			if err := os.Chdir(target); err != nil {
				fmt.Fprintf(errOut, "cd: %s: No such file or directory\n", original)
			}
			continue
		}

		if cmdName == "echo" {
			fmt.Fprintln(out, strings.Join(parts[1:], " "))
			continue
		}

		if cmdName == "type" {
			if len(parts) < 2 {
				fmt.Fprintln(out, "type: not found")
				continue
			}

			arg := parts[1]
			builtins := map[string]bool{
				"echo": true,
				"exit": true,
				"type": true,
				"pwd":  true,
				"cd":   true,
			}

			if builtins[arg] {
				fmt.Fprintf(out, "%s is a shell builtin\n", arg)
				continue
			}

			if fullPath, ok := findExecutable(arg); ok {
				fmt.Fprintf(out, "%s is %s\n", arg, fullPath)
			} else {
				fmt.Fprintf(out, "%s: not found\n", arg)
			}
			continue
		}

		// ---------------- EXTERNAL COMMANDS ----------------

		if _, ok := findExecutable(cmdName); !ok {
			fmt.Fprintf(errOut, "%s: command not found\n", cmdName)
			continue
		}

		cmd := exec.Command(cmdName, parts[1:]...)
		cmd.Stdin = os.Stdin
		cmd.Stdout = out
		cmd.Stderr = errOut

		_ = cmd.Run()
	}
}