package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/chzyer/readline"
)

// ShellCompleter implements the readline.AutoCompleter interface
type ShellCompleter struct {
	rl       *readline.Instance
	lastLine string
}

func (c *ShellCompleter) Do(line []rune, pos int) (newLine [][]rune, length int) {
	lineStr := string(line)
	var startIdx int
	for i := pos - 1; i >= 0; i-- {
		if line[i] == ' ' {
			startIdx = i + 1
			break
		}
	}
	prefix := lineStr[startIdx:pos]
	if prefix == "" {
		return nil, 0
	}

	candidates := []string{}
	seen := make(map[string]bool)
	addCandidate := func(name string) {
		if !seen[name] {
			candidates = append(candidates, name)
			seen[name] = true
		}
	}

	builtins := []string{"echo", "exit", "type", "pwd", "cd", "history"}
	for _, b := range builtins {
		if strings.HasPrefix(b, prefix) {
			addCandidate(b)
		}
	}

	pathEnv := os.Getenv("PATH")
	if pathEnv != "" {
		dirs := filepath.SplitList(pathEnv)
		for _, dir := range dirs {
			if dir == "" {
				dir = "."
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				name := entry.Name()
				if strings.HasPrefix(name, prefix) {
					info, err := entry.Info()
					if err != nil {
						continue
					}
					if info.Mode()&0111 != 0 {
						addCandidate(name)
					}
				}
			}
		}
	}

	sort.Strings(candidates)

	if len(candidates) == 0 {
		fmt.Print("\x07")
		c.lastLine = ""
		return nil, 0
	}

	if len(candidates) == 1 {
		c.lastLine = ""
		match := candidates[0]
		suffix := match[len(prefix):] + " "
		return [][]rune{[]rune(suffix)}, 0
	}

	lcp := candidates[0]
	for _, s := range candidates[1:] {
		for !strings.HasPrefix(s, lcp) {
			lcp = lcp[:len(lcp)-1]
		}
	}

	if len(lcp) > len(prefix) {
		c.lastLine = ""
		suffix := lcp[len(prefix):]
		return [][]rune{[]rune(suffix)}, 0
	}

	if c.lastLine == lineStr {
		fmt.Printf("\n%s\n", strings.Join(candidates, "  "))
		c.rl.Refresh()
		c.lastLine = ""
	} else {
		fmt.Print("\x07")
		c.lastLine = lineStr
	}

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

		if ch == '|' {
			if b.Len() > 0 {
				args = append(args, b.String())
				b.Reset()
			}
			args = append(args, "|")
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

func parseRedirections(parts []string) (args []string, inFile, outFile, errFile string, appendOut, appendErr bool) {
	for i := 0; i < len(parts); i++ {
		token := parts[i]
		switch token {
		case ">", "1>":
			if i+1 < len(parts) {
				outFile = parts[i+1]
				appendOut = false
				i++
			}
		case ">>", "1>>":
			if i+1 < len(parts) {
				outFile = parts[i+1]
				appendOut = true
				i++
			}
		case "2>":
			if i+1 < len(parts) {
				errFile = parts[i+1]
				appendErr = false
				i++
			}
		case "2>>":
			if i+1 < len(parts) {
				errFile = parts[i+1]
				appendErr = true
				i++
			}
		default:
			args = append(args, token)
		}
	}
	return
}

func main() {
	completer := &ShellCompleter{}
	rl, err := readline.NewEx(&readline.Config{
		Prompt:       "$ ",
		AutoComplete: completer,
		VimMode:      false,
	})
	if err != nil {
		panic(err)
	}
	defer rl.Close()
	completer.rl = rl

	var commandHistory []string
	var historyWrittenIdx int = 0

	// Handle HISTFILE loading at startup
	histFileEnv := os.Getenv("HISTFILE")
	if histFileEnv != "" {
		f, err := os.Open(histFileEnv)
		if err == nil {
			scanner := bufio.NewScanner(f)
			for scanner.Scan() {
				line := scanner.Text()
				if line != "" {
					commandHistory = append(commandHistory, line)
				}
			}
			f.Close()
			historyWrittenIdx = len(commandHistory)
		}
	}

	for {
		line, err := rl.Readline()
		if err != nil {
			break
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		commandHistory = append(commandHistory, line)

		allParts := parseArgs(line)
		if len(allParts) == 0 {
			continue
		}

		var commands [][]string
		var currentCmd []string
		for _, p := range allParts {
			if p == "|" {
				commands = append(commands, currentCmd)
				currentCmd = nil
			} else {
				currentCmd = append(currentCmd, p)
			}
		}
		commands = append(commands, currentCmd)

		var runningCmds []*exec.Cmd
		var wg sync.WaitGroup
		var prevPipeReader *os.File

		for i, cmdParts := range commands {
			if len(cmdParts) == 0 {
				continue
			}

			args, inFile, outFile, errFile, appendOut, appendErr := parseRedirections(cmdParts)
			if len(args) == 0 && (inFile == "" && outFile == "") {
				continue
			}

			cmdName := args[0]

			var stdin io.Reader = os.Stdin
			if prevPipeReader != nil {
				stdin = prevPipeReader
			}
			if inFile != "" {
				f, err := os.Open(inFile)
				if err != nil {
					fmt.Fprintf(os.Stderr, "cannot open %s\n", inFile)
					prevPipeReader = nil
					continue
				}
				stdin = f
			}

			var stdout io.Writer = os.Stdout
			var stderr io.Writer = os.Stderr
			var nextPipeReader, nextPipeWriter *os.File

			if i < len(commands)-1 {
				nextPipeReader, nextPipeWriter, _ = os.Pipe()
				stdout = nextPipeWriter
			}

			if outFile != "" {
				flag := os.O_CREATE | os.O_WRONLY
				if appendOut {
					flag |= os.O_APPEND
				} else {
					flag |= os.O_TRUNC
				}
				f, err := os.OpenFile(outFile, flag, 0644)
				if err != nil {
					fmt.Fprintf(os.Stderr, "cannot open %s\n", outFile)
				} else {
					stdout = f
				}
			}

			if errFile != "" {
				flag := os.O_CREATE | os.O_WRONLY
				if appendErr {
					flag |= os.O_APPEND
				} else {
					flag |= os.O_TRUNC
				}
				f, err := os.OpenFile(errFile, flag, 0644)
				if err != nil {
					fmt.Fprintf(os.Stderr, "cannot open %s\n", errFile)
				} else {
					stderr = f
				}
			}

			isBuiltin := false
			builtinsList := map[string]bool{"echo": true, "exit": true, "type": true, "pwd": true, "cd": true, "history": true}
			if builtinsList[cmdName] {
				isBuiltin = true
			}

			if isBuiltin {
				wg.Add(1)
				go func(name string, argv []string, out, errOut io.Writer) {
					defer wg.Done()
					if nextPipeWriter != nil {
						defer nextPipeWriter.Close()
					}

					switch name {
					case "exit":
						// Write unwritten history to HISTFILE if it exists
						histFileEnv := os.Getenv("HISTFILE")
						if histFileEnv != "" {
							f, err := os.OpenFile(histFileEnv, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
							if err == nil {
								for i := historyWrittenIdx; i < len(commandHistory); i++ {
									fmt.Fprintln(f, commandHistory[i])
								}
								f.Close()
							}
						}
						os.Exit(0)
					case "history":
						if len(argv) >= 3 && argv[1] == "-r" {
							filePath := argv[2]
							f, err := os.Open(filePath)
							if err != nil {
								fmt.Fprintf(errOut, "history: %s: cannot open history file\n", filePath)
							} else {
								scanner := bufio.NewScanner(f)
								for scanner.Scan() {
									txt := scanner.Text()
									if txt != "" {
										commandHistory = append(commandHistory, txt)
									}
								}
								f.Close()
							}
						} else if len(argv) >= 3 && argv[1] == "-w" {
							filePath := argv[2]
							f, err := os.Create(filePath)
							if err != nil {
								fmt.Fprintf(errOut, "history: %s: cannot create history file\n", filePath)
							} else {
								for _, cmd := range commandHistory {
									fmt.Fprintln(f, cmd)
								}
								f.Close()
								historyWrittenIdx = len(commandHistory)
							}
						} else if len(argv) >= 3 && argv[1] == "-a" {
							filePath := argv[2]
							f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
							if err != nil {
								fmt.Fprintf(errOut, "history: %s: cannot open history file\n", filePath)
							} else {
								for i := historyWrittenIdx; i < len(commandHistory); i++ {
									fmt.Fprintln(f, commandHistory[i])
								}
								f.Close()
								historyWrittenIdx = len(commandHistory)
							}
						} else {
							start := 0
							if len(argv) > 1 {
								n, err := strconv.Atoi(argv[1])
								if err == nil {
									start = len(commandHistory) - n
									if start < 0 {
										start = 0
									}
								}
							}
							for i := start; i < len(commandHistory); i++ {
								fmt.Fprintf(out, "%5d  %s\n", i+1, commandHistory[i])
							}
						}
					case "pwd":
						cwd, err := os.Getwd()
						if err != nil {
							fmt.Fprintln(errOut, "pwd: error")
						} else {
							fmt.Fprintln(out, cwd)
						}
					case "cd":
						if len(argv) < 2 {
							return
						}
						target := argv[1]
						if target == "~" {
							home := os.Getenv("HOME")
							if home == "" {
								fmt.Fprintln(errOut, "cd: HOME not set")
								return
							}
							target = home
						}
						if err := os.Chdir(target); err != nil {
							fmt.Fprintf(errOut, "cd: %s: No such file or directory\n", target)
						}
					case "echo":
						fmt.Fprintln(out, strings.Join(argv[1:], " "))
					case "type":
						if len(argv) < 2 {
							fmt.Fprintln(out, "type: not found")
							return
						}
						arg := argv[1]
						if builtinsList[arg] {
							fmt.Fprintf(out, "%s is a shell builtin\n", arg)
						} else if path, ok := findExecutable(arg); ok {
							fmt.Fprintf(out, "%s is %s\n", arg, path)
						} else {
							fmt.Fprintf(out, "%s: not found\n", arg)
						}
					}
				}(cmdName, args, stdout, stderr)

			} else {
				if _, ok := findExecutable(cmdName); !ok {
					fmt.Fprintf(stderr, "%s: command not found\n", cmdName)
					if nextPipeWriter != nil {
						nextPipeWriter.Close()
					}
				} else {
					cmd := exec.Command(cmdName, args[1:]...)
					cmd.Stdin = stdin
					cmd.Stdout = stdout
					cmd.Stderr = stderr

					err := cmd.Start()
					if err != nil {
						fmt.Fprintf(stderr, "%s: failed to start: %v\n", cmdName, err)
						if nextPipeWriter != nil {
							nextPipeWriter.Close()
						}
					} else {
						runningCmds = append(runningCmds, cmd)
						if nextPipeWriter != nil {
							nextPipeWriter.Close()
						}
					}
				}
			}

			if prevPipeReader != nil {
				prevPipeReader.Close()
			}
			prevPipeReader = nextPipeReader
		}

		for _, cmd := range runningCmds {
			cmd.Wait()
		}
		wg.Wait()
	}
}