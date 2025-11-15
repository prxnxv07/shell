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

		// read input
		command, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error reading input:", err)
			os.Exit(1)
		}

		// trim newline
		line := strings.TrimSpace(command)

		// exit
		if line == "exit 0" {
			os.Exit(0)
		}

		// split into words
		parts := strings.Fields(line)
		if len(parts) == 0 {
			continue // empty line
		}

		// echo builtin
		if parts[0] == "echo" {
			// print everything after "echo"
			fmt.Println(strings.Join(parts[1:], " "))
			continue
		}

		// unknown command
		fmt.Println(line + ": command not found")
	}
}
