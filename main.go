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

// type alias for a dictionary with string keys and values of any type
// similar to js object literals
type obj = map[string]any

// comes from env vars, passed when mcp server is registered with `claude mcp add`
var (
	leankitHost string // e.g. subdomain.leankit.com
	leankitToken string // user personal API token
)

func send(msg obj) {
	msg["jsonrpc"] = "2.0"

	// Go automatically adds a new line after when using Encode
	json.NewEncoder(os.Stdout).Encode(msg)
}

func main() {
	fmt.Fprintln(os.Stderr, "leankit-agileplace-mcp starting")

	// env vars always exist as the Go zero value (empty string), so have to assign them now
	leankitHost = os.Getenv("LEANKIT_HOST")
	leankitToken = os.Getenv("LEANKIT_TOKEN")

	if leankitHost == "" || leankitToken == "" {
		fmt.Fprintln(os.Stderr, "Invalid configuration. LEANKIT_HOST and LEANKIT_TOKEN must be set. View project README for details on configuring.")
		os.Exit(1)
	}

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

		fmt.Fprintln(os.Stderr, "<-", req.Method)
		if req.ID == nil {
			continue
		}

		// Go cases don't fall through so no break is needed
		switch req.Method {
		// this is run when claude code starts a session
		// this establishes that the mcp server process is ready and what capabilities it has
		case "initialize":
			// anonymous structs are structs with no name, because they're only used here
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}

			// decoding raw params into p. if it fails, the field stays ""
			json.Unmarshal(req.Params, &p)

			send(obj{
				"id": req.ID,
				"result": obj{
					"protocolVersion": p.ProtocolVersion,
					// listing the categories of of features supported. claude then requests tools/list
					"capabilities": obj{"tools": obj{}},
					"serverInfo":   obj{"name": "leankit-agileplace", "version": "0.0.0"},
				},
			})
		
		case "ping":
			send(obj{"id": req.ID, "result": obj{}})

		// description for the tools offered and the schema for each
		case "tools/list":
			send(obj{
				"id": req.ID,
				"result": obj{
					// a slice holding 1 obj
					"tools": []obj{{
						"name":        "hello",
						"description": "Says hello world. Use when the user asks to test the LeanKit AgilePlace MCP server.",
						"inputSchema": obj{"type": "object", "properties": obj{}},
					}},
				},
			})

		case "tools/call":
			var p struct {
				Name string `json:"name"`
				Arguments json.RawMessage `json:"arguments"` // each tool decodes its own arguments
			}
			json.Unmarshal(req.Params, &p)
			var text string
			isError := false

			switch p.Name {
			case "hello":
				text = "hello world from LeanKit AgilePlace MCP Server"
			default:
				// Claude tried to run an unknown tool
				// Need to communicate to model so it understands why it failed
				text = "unknown tool " + p.Name
				isError = true
			}

			send(obj{
				"id": req.ID,
				"result": obj{
					"content": []obj{obj{"type": "text", "text": text}},
					"isError": isError,
				},
			})

		default:
			send(obj{
				"id": req.ID,
				"error": obj{
					"code":    -32601,
					"message": "unknown method " + req.Method,
				},
			})

		}

		if err := scanner.Err(); err != nil {
			fmt.Fprintln(os.Stderr, "stdin error:", err)
			os.Exit(1)
		}
	}
}
