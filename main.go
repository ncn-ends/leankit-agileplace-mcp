package main

import (
	 	"bufio"
		"encoding/json"
		"fmt"
		"os"
)

type request struct {
	ID json.RawMessage `json:"id"`

	// e.g. initialize, tools/list
	Method string `json:"method"`

	// can have different shapes. depends on method
	Params json.RawMessage `json:"params"`
}

func main() {
	fmt.Fprintln(os.Stderr, "leankit-agileplace-mcp starting")

	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := scanner.Bytes()

		// skipping blank lines
		if len(line) == 0 {
			continue
		}

		var req request

		// convert the json bytes into a go value as &req
		// errors if it fails to convert e.g. not valid json format
		if err := json.Unmarshal(line, &req); err != nil {
			fmt.Fprintln(os.Stderr, "bad json:", err)
			continue
		}

		fmt.Fprintln(os.Stderr, "method:", req.Method, "id:", string(req.ID))
	}

	if err := scanner.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "stdin error:", err)
		os.Exit(1)
	}
}