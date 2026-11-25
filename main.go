package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"time"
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

// reusing a reference to the same client, similar to .NET
var httpClient = &http.Client{Timeout: 30 * time.Second}

func lkGet(path string) (string, error) {
	url := "https://" + leankitHost + "/io" + path

	// only fails if url is malformed
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}

	req.Header.Set("Authorization", "Bearer "+leankitToken)
	req.Header.Set("Accept", "application/json")

	// err means no response at all, like dns failure, no network, timeout, etc. 
	// includes if the LEANKIT_HOSTNAME is invalid
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}

	// defer means this gets run when the function hits return, whenever it might do that. kind of like a finally block
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("LeanKit returned %s: %s", resp.Status, data)
	}

	return string(data), nil
}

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
					"tools": []obj{
						{
							"name":        "check_connection",
							"description": "Check the connection with the LeanKit API, ensuring it works and shows the user the API token belongs to. Use when the user asks to test the connection or when other LeanKit tools fail. Summarize the results for the user, removing technical details they probably wouldn't care about. Focus on providing info that proves the configuration is correct and we are connected.",
							"inputSchema": obj{"type": "object", "properties": obj{}},
						},
						{
							"name": "list_boards",
							"description": "List the LeanKit AgilePlace boards the user can access with their IDs. Use this first to find a board id for other tools.",
							"inputSchema": obj{"type": "object", "properties": obj{}},
						},
						{
							"name": "get_board",
							"description": "Get a LeanKit AgilePlace board by id, including its lanes and their ids. Use list_boards first if you don't know the board ID.",
							"inputSchema": obj{
								"type": "object",
								"properties": obj{
									"boardId": obj{
										"type": "string",
										"description": "The board id, from list_boards",
									},
								},
								"required": []string{"boardId"},
							},
						},
						{
							"name": "list_cards",
							"description": "List the cards on a LeanKit AgilePlace board, with their ids, titles, and lanes. Use list_boards first if you don't know the board_id.",
							"inputSchema": obj{
								"type": "object",
								"properties": obj{
									"boardId": obj{
										"type": "string",
										"description": "The board id, from list_boards",
									},
								},
								"required": []string{"boardId"},
							},
						},
						{
							"name": "get_card",
							"description": "Get full details of one LeanKit AgilePlace card by id: title, description, lane, asigness, description, and more. Get the id from list_cards, or from the URL if the user provides it. (the numbers at the end of the URL)",
							"inputSchema": obj{
								"type": "object",
								"properties": obj{
									"cardId": obj{
										"type": "string",
										"description": "The card id",
									},
								},
								"required": []string{"cardId"},
							},
						},
					},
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
			case "check_connection":
				body, err := lkGet("/user/me")
				if err != nil {
					text = "Leankit connection failed: " + err.Error()
					isError = true
				} else {
					text = body
				}
			case "list_boards": 
				body, err := lkGet("/board?limit=200")
				if err != nil {
					text = "Listing boards failed: " + err.Error()
					isError = true
				} else {
					text = body
				}
			case "get_board": 
				var args struct {
					BoardID string `json:"boardId"`
				}

				if err := json.Unmarshal(p.Arguments, &args); err != nil || args.BoardID == "" {
					text = "get_board needs a boardId string"
					isError = true
					break
				}

				body, err := lkGet("/board/" + url.PathEscape(args.BoardID))
				if err != nil {
					text = "Getting board failed: " + err.Error()
					isError = true
				} else {
					text = body
				}
			case "list_cards":
				var args struct {
					BoardID string `json:"boardId"`
				}

				if err := json.Unmarshal(p.Arguments, &args); err != nil || args.BoardID == "" {
					text = "list_cards needs a boardId string"
					isError = true
					break
				}

				q := url.Values{}
				q.Set("board", args.BoardID)
				q.Set("limit", "200")

				body, err := lkGet("/card?" + q.Encode())
				if err != nil {
					text = "Listing cards failed: " + err.Error()
					isError = true
				} else {
					text = body
				}
			case "get_card":
				var args struct {
					CardID string `json:"cardId"`
				}
				if err := json.Unmarshal(p.Arguments, &args); err != nil || args.CardID == "" {
					text = "get_card needs a cardId string"
					isError = true
					break
				}

				body, err := lkGet("/card/" + url.PathEscape(args.CardID))
				if err != nil {
					text = "Getting card failed: " + err.Error()
					isError = true
				} else {
					text = body
				}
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
