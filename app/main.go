package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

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

// parseArgs parses a command line into arguments, supporting quotes and escapes.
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

// autocompleteBuiltins attempts to complete the current word against valid builtins.
func autocompleteBuiltins(lineSoFar string) string {
	// 1. Find the last word in the buffer
	lastIdx := strings.LastIndexAny(lineSoFar, " \t")
	var prefix, word string
	if lastIdx == -1 {
		prefix = ""
		word = lineSoFar
	} else {
		prefix = lineSoFar[:lastIdx+1]
		word = lineSoFar[lastIdx+1:]
	}

	// If there is no word started, don't autocomplete
	if word == "" {
		return lineSoFar
	}

	// 2. Define the list of builtins we want to autocomplete
	builtins := []string{"echo", "exit", "type"}
	
	// 3. Find matches
	var matches []string
	for _, b := range builtins {
		if strings.HasPrefix(b, word) {
			matches = append(matches, b)
		}
	}

	// 4. If exactly one match, complete it with a trailing space
	if len(matches) == 1 {
		completed := matches[0]
		return prefix + completed + " "
	}

	return lineSoFar
}

// readLine reads from stdin byte-by-byte to handle the TAB key.
func readLine(reader *bufio.Reader) (string, error) {
	var buf []rune

	for {
		r, _, err := reader.ReadRune()
		if err != nil {
			return "", err
		}

		if r == '\n' {
			return string(buf), nil
		}

		if r == '\t' {
			lineSoFar := string(buf)
			newLine := autocompleteBuiltins(lineSoFar)
			
			// If autocompletion changed the line
			if newLine != lineSoFar {
				// Calculate only the characters we need to append
				// e.g., buf="ech", newLine="echo " -> extra="o "
				if len(newLine) > len(lineSoFar) {
					extra := newLine[len(lineSoFar):]
					fmt.Fprint(os.Stdout, extra)
					buf = []rune(newLine)
				}
			}
			continue
		}

		// Store normal characters
		buf = append(buf, r)
	}
}

func main() {
	reader := bufio.NewReader(os.Stdin)

	for {
		fmt.Fprint(os.Stdout, "$ ")

		line, err := readLine(reader)
		if err != nil {
			// Handle EOF (Ctrl+D) gracefully
			if err.Error() == "EOF" {
				os.Exit(0)
			}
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

		// --------- Redirection Parsing ---------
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