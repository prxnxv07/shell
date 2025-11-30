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

// parseArgs parses a command line into arguments, supporting:
// - single quotes
// - double quotes
// - backslash escaping outside quotes
// - backslash escaping \" and \\ inside double quotes
func parseArgs(line string) []string {
	var args []string
	var b strings.Builder
	inSingle := false
	inDouble := false
	escaped := false

	for i := 0; i < len(line); i++ {
		ch := line[i]

		// Handle escaped character (outside quotes only)
		if escaped {
			b.WriteByte(ch)
			escaped = false
			continue
		}

		// Backslash escape ONLY when not inside quotes
		if !inSingle && !inDouble && ch == '\\' {
			escaped = true
			continue
		}

		// Inside single quotes: everything is literal except closing '
		if inSingle {
			if ch == '\'' {
				inSingle = false
			} else {
				b.WriteByte(ch)
			}
			continue
		}

		// Inside double quotes
		if inDouble {
			if ch == '"' {
				// End of double-quoted section
				inDouble = false
				continue
			}

			if ch == '\\' {
				// Backslash in double quotes only escapes ", \ (for this stage)
				if i+1 < len(line) {
					next := line[i+1]
					if next == '"' || next == '\\' {
						b.WriteByte(next)
						i++ // Skip the escaped character
						continue
					}
				}
				// For anything else, keep the backslash literally
				b.WriteByte('\\')
				continue
			}

			// Normal character inside double quotes
			b.WriteByte(ch)
			continue
		}

		// Not in any quotes

		// Enter single or double quotes
		if ch == '\'' {
			inSingle = true
			continue
		}
		if ch == '"' {
			inDouble = true
			continue
		}

		// Whitespace delimiter (only outside quotes)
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

// autocompleteBuiltins takes the current line buffer and, if the last word
// is a prefix of exactly one builtin ("echo" or "exit"), completes it and
// adds a trailing space. Otherwise returns line unchanged.
func autocompleteBuiltins(lineSoFar string) string {
	// Find last separator (space or tab)
	lastIdx := strings.LastIndexAny(lineSoFar, " \t")

	var prefix, word string
	if lastIdx == -1 {
		// No spaces: whole line is the word
		prefix = ""
		word = lineSoFar
	} else {
		prefix = lineSoFar[:lastIdx+1]   // keep the space
		word = lineSoFar[lastIdx+1:]
	}

	if word == "" {
		return lineSoFar
	}

	builtins := []string{"echo", "exit"}
	matches := []string{}
	for _, b := range builtins {
		if strings.HasPrefix(b, word) {
			matches = append(matches, b)
		}
	}

	if len(matches) != 1 {
		return lineSoFar
	}

	completed := matches[0]
	// Replace the word with the completed builtin + space
	return prefix + completed + " "
}

// readLine reads a line from stdin, handling TAB for builtin autocompletion.
// We do NOT echo characters ourselves. The PTY or tester handles what the user typed.
// On TAB, we only print the completion suffix.
func readLine(reader *bufio.Reader) (string, error) {
	var buf []rune

	for {
		r, _, err := reader.ReadRune()
		if err != nil {
			return "", err
		}

		if r == '\n' {
			// End of line
			return string(buf), nil
		}

		if r == '\t' {
			// Attempt autocomplete on the current buffer
			lineSoFar := string(buf)
			newLine := autocompleteBuiltins(lineSoFar)
			if newLine != lineSoFar {
				extra := newLine[len(lineSoFar):]
				fmt.Fprint(os.Stdout, extra)
				buf = []rune(newLine)
			}
			continue
		}

		// Normal character: store it, don't echo.
		buf = append(buf, r)
	}
}

func main() {
	reader := bufio.NewReader(os.Stdin)

	for {
		fmt.Fprint(os.Stdout, "$ ")

		line, err := readLine(reader)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error reading input:", err)
			os.Exit(1)
		}

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		parts := parseArgs(line)
		if len(parts) == 0 {
			continue
		}

		// --------- Handle redirection: >, 1>, 2>, >>, 1>>, 2>> ---------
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
			// Only redirections with no command: do nothing
			continue
		}

		// Where stdout and stderr should go
		out := os.Stdout
		errOut := os.Stderr
		var outFile *os.File
		var errFile *os.File

		if redirectOutFile != "" {
			var f *os.File
			var ferr error
			if redirectOutAppend {
				f, ferr = os.OpenFile(redirectOutFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
			} else {
				f, ferr = os.Create(redirectOutFile) // truncates
			}
			if ferr != nil {
				fmt.Fprintf(os.Stderr, "cannot open %s\n", redirectOutFile)
			} else {
				outFile = f
				out = f
				defer outFile.Close()
			}
		}

		if redirectErrFile != "" {
			var f *os.File
			var ferr error
			if redirectErrAppend {
				f, ferr = os.OpenFile(redirectErrFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
			} else {
				f, ferr = os.Create(redirectErrFile)
			}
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

		// exit
		if cmdName == "exit" {
			os.Exit(0)
		}

		// pwd
		if cmdName == "pwd" {
			cwd, err := os.Getwd()
			if err != nil {
				fmt.Fprintln(errOut, "pwd: error")
			} else {
				fmt.Fprintln(out, cwd)
			}
			continue
		}

		// cd (absolute, relative, and ~)
		if cmdName == "cd" {
			if len(parts) < 2 {
				// For now, cd with no args: do nothing
				continue
			}

			target := parts[1]
			original := parts[1]

			// Handle "~"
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

		// echo
		if cmdName == "echo" {
			fmt.Fprintln(out, strings.Join(parts[1:], " "))
			continue
		}

		// type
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
