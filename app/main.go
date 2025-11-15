package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

var _ = fmt.Fprint
var _ = os.Stdout

func main() {
	for {
		fmt.Fprint(os.Stdout, "$ ")

		command, err := bufio.NewReader(os.Stdin).ReadString('\n')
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
		if line == "exit 0" {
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
				// For now, behavior not specified; treat as not found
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

			if builtins[arg] {
				fmt.Printf("%s is a shell builtin\n", arg)
			} else {
				fmt.Printf("%s: not found\n", arg)
			}
			continue
		}

		// unknown command
		fmt.Println(line + ": command not found")
	}
}
