package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type request struct {
	ID json.RawMessage `json:"id"`

	// e.g. initialize, tools/list
	Method string `json:"method"`

	// can have different shapes. depends on method
	Params json.RawMessage `json:"params"`
}

// you can modify Go variables with ldflags flag
// if it's not provided, then working on it locally, so we call this version dev
// must be a var, not a const, or it cant be set in cli flags
var version = "dev"

// type alias for a dictionary with string keys and values of any type
// similar to js object literals
type obj = map[string]any

// comes from env vars, passed when mcp server is registered with `claude mcp add`
var (
	leankitHost     string // e.g. subdomain.leankit.com
	leankitToken    string // user personal API token
	leankitReadOnly bool   // hides and blocks all mutation tools
)

type tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	InputSchema obj    `json:"inputSchema"`
	// each tool will decode its own args
	Run func(args json.RawMessage) (string, error) `json:"-"`
	// ReadOnly marks tools that only read LeanKit data.
	// Zero value false = treated as a write tool, so it's hidden when
	// LEANKIT_READ_ONLY=true. Forgetting to set it fails safe.
	ReadOnly bool `json:"-"`
	// omitempty means leave the key out of json when the value is empty/nil
	Annotations obj `json:"annotations,omitempty"`
}

const cardListFields = "id,title,lane,assignedUsers,blockedStatus,plannedFinish"

const sortNote = " Results are sorted by most recent activity by default. If the user asks for a different order, use the sort and sortDirection arguments. You can also change the sort yourself when the user can't find something or a different order would find it faster. Results come in pages: pageMeta.totalRecords is the total number of matches. To get the next page, call again with offset increased by the number of cards returned. Don't page through every card unless the user explicitly asks or it's needed to find what they want, and don't mention the sorting or paging unless it's relevant."

var sortProp = obj{
	"type":        "string",
	"enum":        []string{"activity", "rank", "title", "header", "type", "board", "status", "plannedStart", "plannedFinish"},
	"description": "Optional sort order. Defaults to activity (most recently active first).",
}

var sortDirectionProp = obj{
	"type":        "string",
	"enum":        []string{"ASC", "DESC"},
	"description": "Optional sort direction. Defaults to DESC when sorting by activity.",
}

var offsetProp = obj{
	"type":        "integer",
	"minimum":     0,
	"description": "Optional number of cards to skip, for fetching the next page. Defaults to 0.",
}

func cardQuery(sort, sortDirection string, offset int) url.Values {
	if sort == "" {
		sort = "activity"
	}

	if sortDirection == "" && sort == "activity" {
		sortDirection = "DESC"
	}

	q := url.Values{}
	q.Set("only", cardListFields)
	q.Set("sort", sort)
	if sortDirection != "" {
		q.Set("sortDirection", sortDirection)
	}

	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	return q
}

var tools = []tool{
	{
		Name:        "check_connection",
		ReadOnly:    true,
		Description: "Check the connection with the LeanKit API, ensuring it works and shows the user the API token belongs to. Use when the user asks to test the connection or when other LeanKit tools fail. Summarize the results for the user, removing technical details they probably wouldn't care about. Focus on providing info that proves the configuration is correct and we are connected.",
		InputSchema: obj{"type": "object", "properties": obj{}},
		Run: func(args json.RawMessage) (string, error) {
			return lkQuery("/user/me")
		},
	},
	{
		Name:        "list_boards",
		ReadOnly:    true,
		Description: "List the LeanKit AgilePlace boards the user can access with their IDs. Use this first to find a board id for other tools.",
		InputSchema: obj{"type": "object", "properties": obj{}},
		Run: func(args json.RawMessage) (string, error) {
			return lkQuery("/board?limit=200")
		},
	},
	{
		Name:        "get_board",
		ReadOnly:    true,
		Description: "Get a LeanKit AgilePlace board by id, including its lanes and their ids. Use list_boards first if you don't know the board ID.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"boardId": obj{
					"type":        "string",
					"description": "The board id, from list_boards",
				},
			},
			"required": []string{"boardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				BoardID string `json:"boardId"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.BoardID == "" {
				return "", fmt.Errorf("get_board needs a boardId string")
			}
			return lkQuery("/board/" + url.PathEscape(a.BoardID))
		},
	},
	{
		Name:        "list_cards",
		ReadOnly:    true,
		Description: "List the cards on a LeanKit AgilePlace board, with their ids, titles, and lanes. Use list_boards first if you don't know the board_id. Use since to answer questions like \"what changed this week\"." + sortNote,
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"boardId": obj{
					"type":        "string",
					"description": "The board id, from list_boards",
				},
				"since": obj{
					"type":        "string",
					"description": "Optional. Only return cards updated after this date/time, ISO 8601 (e.g. 2026-11-23 or 2026-11-23T09:00:00Z)",
				},
				"sort":          sortProp,
				"sortDirection": sortDirectionProp,
				"offset":        offsetProp,
			},
			"required": []string{"boardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				BoardID       string `json:"boardId"`
				Since         string `json:"since"`         // optional
				Sort          string `json:"sort"`          // optional
				SortDirection string `json:"sortDirection"` // optional
				Offset        int    `json:"offset"`        // optional
			}
			if err := json.Unmarshal(args, &a); err != nil || a.BoardID == "" {
				return "", fmt.Errorf("list_cards needs a boardId string")
			}
			q := cardQuery(a.Sort, a.SortDirection, a.Offset)
			q.Set("board", a.BoardID)
			if a.Since != "" {
				q.Set("since", a.Since)
			}
			q.Set("limit", "200")
			return lkQuery("/card?" + q.Encode())
		},
	},
	{
		Name:        "get_card",
		ReadOnly:    true,
		Description: "Get full details of one LeanKit AgilePlace card by id: title, description, lane, asignees, and more. Get the id from list_cards, or from the URL if the user provides it. (the numbers at the end of the URL)",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId": obj{
					"type":        "string",
					"description": "The card id",
				},
			},
			"required": []string{"cardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID string `json:"cardId"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" {
				return "", fmt.Errorf("get_card needs a cardId string")
			}
			return lkQuery("/card/" + url.PathEscape(a.CardID))
		},
	},
	{
		Name:        "my_cards",
		ReadOnly:    true,
		Description: "List LeanKit AgilePlace cards the user is assigned to or subscribed to, across all boards. Use when the user asks what they're working on or what's on their plate. If pageMeta shows more cards than were returned, call again with offset increased by the number returned to get the next page.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"offset": offsetProp,
			},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				Offset int `json:"offset"` // optional
			}

			if len(args) > 0 {
				if err := json.Unmarshal(args, &a); err != nil {
					return "", fmt.Errorf("invalid arguments: %w", err)
				}
			}
			if a.Offset <= 0 {
				return lkQuery("/user/me/card")
			}
			return lkQuery("/user/me/card?offset=" + strconv.Itoa(a.Offset))
		},
	},
	{
		Name:        "search_cards",
		ReadOnly:    true,
		Description: "Search LeanKit AgilePlace cards by text in their title or external Id. Optionally limit the search to one board if the user provides it. If a user provides a name for a card, you can use this initially to try to find the card to limit API queries, but if you're unable to find it you can also use list_cards to try to identify what card the user intended to find." + sortNote,
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"query": obj{
					"type":        "string",
					"description": "Text to search for to find the card the user is looking for. The results will return cards that contain this text in the title or external id only, not in the description of the card.",
				},
				"boardId": obj{
					"type":        "string",
					"description": "optional board id to search within, from list_boards",
				},
				"sort":          sortProp,
				"sortDirection": sortDirectionProp,
				"offset":        offsetProp,
			},
			"required": []string{"query"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				Query         string `json:"query"`
				BoardID       string `json:"boardId"`       // optional
				Sort          string `json:"sort"`          // optional
				SortDirection string `json:"sortDirection"` // optional
				Offset        int    `json:"offset"`        // optional
			}
			if err := json.Unmarshal(args, &a); err != nil || a.Query == "" {
				return "", fmt.Errorf("query is required")
			}
			q := cardQuery(a.Sort, a.SortDirection, a.Offset)
			q.Set("search", a.Query)
			q.Set("limit", "50")
			if a.BoardID != "" {
				q.Set("board", a.BoardID)
			}
			return lkQuery("/card?" + q.Encode())
		},
	},
	{
		Name:        "get_card_comments",
		ReadOnly:    true,
		Description: "Get the comments on a LeanKit AgilePlace card.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId": obj{"type": "string", "description": "The card id"},
			},
			"required": []string{"cardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID string `json:"cardId"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" {
				return "", fmt.Errorf("cardId is required")
			}
			return lkQuery("/card/" + url.PathEscape(a.CardID) + "/comment")
		},
	},
	{
		Name:        "get_card_history",
		ReadOnly:    true,
		Description: "Get the activity history of a LeanKit AgilePlace card: moves between lanes, edits, assignments, who did them, and when. Provide a summary of the history to the user.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId": obj{"type": "string", "description": "The card id"},
			},
			"required": []string{"cardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID string `json:"cardId"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" {
				return "", fmt.Errorf("cardId is required")
			}
			return lkQuery("/card/" + url.PathEscape(a.CardID) + "/activity")
		},
	},
	{
		Name:        "list_blocked_cards",
		ReadOnly:    true,
		Description: "List the blocked cards in the active lanes of a LeanKit AgilePlace board, with the reason each is blocked and its lane. Scans up to 200 cards per call, most recently active first. If scanned + offset is less than totalRecords, more cards remain: call again with offset increased by scanned to check them.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"boardId": obj{"type": "string", "description": "The board id, from list_boards"},
				"offset":  offsetProp,
			},
			"required": []string{"boardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				BoardID string `json:"boardId"`
				Offset  int    `json:"offset"` // optional, 0 if not sent
			}
			if err := json.Unmarshal(args, &a); err != nil || a.BoardID == "" {
				return "", fmt.Errorf("boardId is required")
			}

			q := cardQuery("", "", a.Offset) // default sort: most recently active first
			q.Set("board", a.BoardID)
			q.Set("limit", "200")
			// blocked cards are almost always in active lanes so skipping backlog
			q.Set("lane_class_types", "active")
			body, err := lkQuery("/card?" + q.Encode())
			if err != nil {
				return "", err
			}

			// unmarshal ignores json that don't match a field defined so only defining what we need
			var resp struct {
				Cards []struct {
					ID            string `json:"id"`
					Title         string `json:"title"`
					BlockedStatus struct {
						IsBlocked bool   `json:"isBlocked"`
						Reason    string `json:"reason"`
					} `json:"blockedStatus"`
					Lane struct {
						Title string `json:"title"`
					} `json:"lane"`
				} `json:"cards"`
				PageMeta struct {
					TotalRecords int `json:"totalRecords"`
					Offset       int `json:"offset"`
				} `json:"pageMeta"`
			}
			if err := json.Unmarshal([]byte(body), &resp); err != nil {
				return "", fmt.Errorf("could not read LeanKit's card list: %w", err)
			}

			blocked := []obj{}

			// discarding index, don't need it
			for _, c := range resp.Cards {
				if c.BlockedStatus.IsBlocked {
					blocked = append(blocked, obj{
						"id":     c.ID,
						"title":  c.Title,
						"lane":   c.Lane.Title,
						"reason": c.BlockedStatus.Reason,
					})
				}
			}

			out, err := json.Marshal(obj{
				"blocked":      blocked,
				"scanned":      len(resp.Cards),
				"offset":       resp.PageMeta.Offset,
				"totalRecords": resp.PageMeta.TotalRecords,
			})
			if err != nil {
				return "", err
			}
			return string(out), nil
		},
	},
	{
		Name:        "user_cards",
		ReadOnly:    true,
		Description: "List LeanKit AgilePlace cards assigned to a specific user, by user id. Find a user's id in the assignedUsers field of cards in other tools such as get_card, list_cards, search_cards. You can find board's users with get_board which you can use as reference when a user types a name to search for. For the current user's own cards, use my_cards instead." + sortNote,
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"userId": obj{
					"type":        "string",
					"description": "The user's id, from assignedUsers on a card or a board's users",
				},
				"boardId": obj{
					"type":        "string",
					"description": "Optional board id to limit results to one board, from list_boards",
				},
				"sort":          sortProp,
				"sortDirection": sortDirectionProp,
				"offset":        offsetProp,
			},
			"required": []string{"userId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				UserID        string `json:"userId"`
				BoardID       string `json:"boardId"`       // optional
				Sort          string `json:"sort"`          // optional
				SortDirection string `json:"sortDirection"` // optional
				Offset        int    `json:"offset"`        // optional
			}

			if err := json.Unmarshal(args, &a); err != nil || a.UserID == "" {
				return "", fmt.Errorf("userId is required")
			}

			q := cardQuery(a.Sort, a.SortDirection, a.Offset)
			q.Set("assignedUserIds", a.UserID)
			q.Set("limit", "200")
			if a.BoardID != "" {
				q.Set("board", a.BoardID)
			}
			return lkQuery("/card?" + q.Encode())
		},
	},
	{
		Name:        "add_comment",
		Description: "Add a comment to a LeanKit AgilePlace card. The comment is posted as the user and is visible to their team. Before calling, show the user the exact card (you can find it with the title and id) and comment text, and wait for them to confirm. Once complete, give the user a link to the card, where the comment can be seen.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId": obj{
					"type":        "string",
					"description": "The card id",
				},
				"text": obj{
					"type":        "string",
					"description": "The comment text to post",
				},
			},
			"required": []string{"cardId", "text"}, // both are required
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID string `json:"cardId"`
				Text   string `json:"text"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" || a.Text == "" {
				return "", fmt.Errorf("cardId and text are required")
			}

			return lkCommand("POST", "/card/"+url.PathEscape(a.CardID)+"/comment", obj{"text": a.Text})
		},
	},
	{
		Name:        "update_card",
		Description: "Update fields on a LeanKit AgilePlace card: title, description, card type, size, planned start, planned finish date. Only the fields you pass are changed. To change the card type (for example Story to Defect), get the type id from list_card_types for the card's board. Changes are made as the user and are visible to their team. Before calling, show the user the card with a before and after of each field that's changed. Make it explicit if a field that's un-changed, and wait for them to confirm.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId":        obj{"type": "string", "description": "The card id that will be changed"},
				"title":         obj{"type": "string", "description": "New card title. Replaces the whole title."},
				"description":   obj{"type": "string", "description": "New card description. Replaces the whole description; pass an empty string to clear it."},
				"typeId":        obj{"type": "string", "description": "New card type id, from list_card_types for the card's board"},
				"size":          obj{"type": "integer", "minimum": 0, "description": "New size (story points or similar estimate)"},
				"plannedStart":  obj{"type": "string", "description": "New planned start date, YYYY-MM-DD"},
				"plannedFinish": obj{"type": "string", "description": "New planned finish date, YYYY-MM-DD"},
			},
			"required": []string{"cardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID        string  `json:"cardId"`
				Title         *string `json:"title"`
				Description   *string `json:"description"`
				TypeID        *string `json:"typeId"`
				Size          *int    `json:"size"`
				PlannedStart  *string `json:"plannedStart"`
				PlannedFinish *string `json:"plannedFinish"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" {
				return "", fmt.Errorf("cardId is required")
			}

			ops := []obj{}

			set := func(path string, value any) {
				ops = append(ops, obj{"op": "replace", "path": path, "value": value})
			}

			if a.Title != nil {
				if *a.Title == "" {
					return "", fmt.Errorf("title can't be empty")
				}
				set("/title", *a.Title)
			}
			if a.Description != nil {
				set("/description", *a.Description) // "" is allowed: clears it
			}
			if a.TypeID != nil {
				if *a.TypeID == "" {
					return "", fmt.Errorf("typeId can't be empty")
				}
				set("/typeId", *a.TypeID)
			}
			if a.Size != nil {
				set("/size", *a.Size)
			}
			if a.PlannedStart != nil {
				set("/plannedStart", *a.PlannedStart)
			}
			if a.PlannedFinish != nil {
				set("/plannedFinish", *a.PlannedFinish)
			}

			if len(ops) == 0 {
				return "", fmt.Errorf("nothing to update: pass at least one field to change")
			}

			return lkCommand("PATCH", "/card/"+url.PathEscape(a.CardID), ops)
		},
	},
	{
		Name:        "list_lanes",
		ReadOnly:    true,
		Description: "List the lanes on a LeanKit AgilePlace board that will hold cards with their ids. Each lane has a title and an expandedTitle showing its full path (parent:child), which tells apart lanes with the same name. It is likely that multiple lanes have the same name, but the full path distinguishes them.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"boardId": obj{"type": "string", "description": "The board id to show lanes of"},
			},
			"required": []string{"boardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				BoardID string `json:"boardId"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.BoardID == "" {
				return "", fmt.Errorf("boardId is required")
			}

			return lkQuery("/board/" + url.PathEscape(a.BoardID) + "/leafLanes")
		},
	},
	{
		Name:        "list_card_types",
		ReadOnly:    true,
		Description: "List the card types (such as Story, Defect, Task) available on a LeanKit AgilePlace board, with their ids. Card types belong to a board, so the same name has a different id on each board. Use the id as typeId in create_card or update_card.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"boardId": obj{"type": "string", "description": "The board id to show card types of"},
			},
			"required": []string{"boardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				BoardID string `json:"boardId"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.BoardID == "" {
				return "", fmt.Errorf("boardId is required")
			}

			body, err := lkQuery("/board/" + url.PathEscape(a.BoardID))
			if err != nil {
				return "", err
			}

			// decode only the part of the board we need
			var board struct {
				CardTypes []struct {
					ID         string `json:"id"`
					Name       string `json:"name"`
					IsCardType bool   `json:"isCardType"`
				} `json:"cardTypes"`
			}
			if err := json.Unmarshal([]byte(body), &board); err != nil {
				return "", err
			}

			types := []obj{}
			for _, t := range board.CardTypes {
				if t.IsCardType {
					types = append(types, obj{"id": t.ID, "name": t.Name})
				}
			}

			out, err := json.Marshal(obj{"cardTypes": types})
			if err != nil {
				return "", err
			}
			return string(out), nil
		},
	},
	{
		Name:        "move_card",
		Description: "Move a LeanKit AgilePlace card to another lane. Get lane ids from list_lanes. Be sure to understand the right lane using expandedTitle, or ask the user if it could be ambiguous even with the context provided. Show the user the card and the destination lane's expandedTitle and wait for them to confirm.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId": obj{"type": "string", "description": "The card id that should be moved"},
				"laneId": obj{"type": "string", "description": "The destination lane id that the card should move to"},
			},
			"required": []string{"cardId", "laneId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID string `json:"cardId"`
				LaneID string `json:"laneId"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" || a.LaneID == "" {
				return "", fmt.Errorf("cardId and laneId are required")
			}
			return lkCommand("POST", "/card/move", obj{
				"cardIds":     []string{a.CardID},
				"destination": obj{"laneId": a.LaneID},
			})
		},
	},
	{
		Name:        "find_user",
		ReadOnly:    true,
		Description: "Find LeanKit AgilePlace users by name, username or email address, and get their user ids. Use this when the user refers to a person by name.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"query": obj{"type": "string", "description": "Part of the person's name, username or email address"},
			},
			"required": []string{"query"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				Query string `json:"query"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.Query == "" {
				return "", fmt.Errorf("query is required")
			}
			q := url.Values{}
			q.Set("search", a.Query)
			q.Set("limit", "20")
			return lkQuery("/user?" + q.Encode())
		},
	},
	{
		Name:        "assign_card",
		Description: "Assign users to a LeanKit AgilePlace card, or unassign them. Before calling, show the user the card and the names of of the people being assigned or unassigned, and wait for them to confirm.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId": obj{"type": "string", "description": "The card id where assignees will change"},
				"assign": obj{
					"type":        "array",
					"items":       obj{"type": "string"},
					"description": "User ids to assign to the card",
				},
				"unassign": obj{
					"type":        "array",
					"items":       obj{"type": "string"},
					"description": "User ids to unassign to the card",
				},
			},
			"required": []string{"cardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID   string   `json:"cardId"`
				Assign   []string `json:"assign"`
				Unassign []string `json:"unassign"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" {
				return "", fmt.Errorf("cardId is required")
			}
			if len(a.Assign) == 0 && len(a.Unassign) == 0 {
				return "", fmt.Errorf("pass at least one user id in assign or unassign")
			}

			body := obj{"cardIds": []string{a.CardID}}
			if len(a.Assign) > 0 {
				body["userIdsToAssign"] = a.Assign
			}
			if len(a.Unassign) > 0 {
				body["userIdsToUnassign"] = a.Unassign
			}
			return lkCommand("POST", "/card/assign", body)
		},
	},
	{
		Name:        "create_card",
		Description: "Create a new LeanKit AgilePlace card. Before calling, check with search_cards that a similar card doesn't already exist. Before calling, show the user the title, the destination lane's expandedTitle (from list_lanes) and any other fields, and wait for them to confirm. To assign people, use assign_card with the new card's id afterwards. Prompt the user for more info, providing them with an example of what they might intend, if you think they should provide more info. Prompt the user ensuring they don't want a description if they don't provide one, and provide them an example while asking. Prompt the user for the card type if they don't provide one, suggesting one that fits the content (for example a bug or regression is usually a Defect); get the type ids from list_card_types. Prompt the user for card size before creating the card if they don't provide one, and remind them of any other optional fields that weren't provided.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"laneId":        obj{"type": "string", "description": "Lane to create the card in, from list_lanes. Preferred over boardId. If the user hasn't provided a lane, prompt them to provide one."},
				"title":         obj{"type": "string", "description": "The card title"},
				"description":   obj{"type": "string", "description": "Optional card description, usually detailing what's required for the card to be complete. Prompt the user ensuring they don't want a description if they don't provide one, and provide them an example while asking."},
				"typeId":        obj{"type": "string", "description": "Optional card type id (Story, Defect, etc.), from list_card_types for the destination board. Without it the board's default type is used."},
				"size":          obj{"type": "integer", "minimum": 0, "description": "Optional size (story points or similar estimate)"},
				"plannedStart":  obj{"type": "string", "description": "Optional planned start date, YYYY-MM-DD"},
				"plannedFinish": obj{"type": "string", "description": "Optional planned finish date, YYYY-MM-DD"},
			},
			"required": []string{"title"},
		},
		Run: func(args json.RawMessage) (string, error) {
			// go zero values are fine, it'll be as if they weren't provided
			var a struct {
				LaneID        string `json:"laneId"`
				BoardID       string `json:"boardId"`
				Title         string `json:"title"`
				Description   string `json:"description"`
				TypeID        string `json:"typeId"`
				Size          int    `json:"size"`
				PlannedStart  string `json:"plannedStart"`
				PlannedFinish string `json:"plannedFinish"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.Title == "" {
				return "", fmt.Errorf("title is required")
			}

			var destination obj
			switch {
			case a.LaneID != "":
				destination = obj{"laneId": a.LaneID}
			case a.BoardID != "":
				destination = obj{"boardId": a.BoardID}
			default:
				return "", fmt.Errorf("laneId or boardId is required")
			}

			body := obj{"destination": destination, "title": a.Title}
			if a.Description != "" {
				body["description"] = a.Description
			}
			if a.TypeID != "" {
				body["typeId"] = a.TypeID
			}
			if a.Size > 0 {
				body["size"] = a.Size
			}
			if a.PlannedStart != "" {
				body["plannedStart"] = a.PlannedStart
			}
			if a.PlannedFinish != "" {
				body["plannedFinish"] = a.PlannedFinish
			}
			return lkCommand("POST", "/card", body)
		},
	},
	{
		Name:        "get_card_tasks",
		ReadOnly:    true,
		Description: "Get the task cards (might also be referred to as checklist items) on a LeanKit AgilePlace card. This will be in Tasks in the UI. Provides each task's title, lane and whether it's done.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId": obj{"type": "string", "description": "The card id to get tasks of"},
				"offset": offsetProp,
			},
			"required": []string{"cardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID string `json:"cardId"`
				Offset int    `json:"offset"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" {
				return "", fmt.Errorf("cardId is required")
			}
			q := url.Values{}
			q.Set("limit", "100")
			if a.Offset > 0 {
				q.Set("offset", strconv.Itoa(a.Offset))
			}
			return lkQuery("/card/" + url.PathEscape(a.CardID) + "/tasks?" + q.Encode())
		},
	},
	{
		Name:        "add_task",
		Description: "Add a task card to a LeanKit AgilePlace card. Can also be called a checklist item. It gets placed at the end of the taskboard's To Do lane. Before calling, show the user the parent card (title and id) and the task title, and wait for them to confirm. If a description isn't provided, confirm with the user that they don't want tone, and provide a suggestion while you do so.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId":      obj{"type": "string", "description": "The parent card that the task will be added to"},
				"title":       obj{"type": "string", "description": "The title of the task being added"},
				"description": obj{"type": "string", "description": "Optional task description"},
			},
			"required": []string{"cardId", "title"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID      string `json:"cardId"`
				Title       string `json:"title"`
				Description string `json:"description"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" || a.Title == "" {
				return "", fmt.Errorf("cardId and title are required")
			}
			body := obj{
				"destination": obj{"cardId": a.CardID},
				"title":       a.Title,
			}
			if a.Description != "" {
				body["description"] = a.Description
			}
			return lkCommand("POST", "/card", body)
		},
	},
	{
		Name:        "get_card_connections",
		ReadOnly:    true,
		Description: "Get a LeanKit AgilePlace card's connected cards: its parents (what it's part of) and its children (what it's broken down into). The parent can also be called an epic, and the children can also be called stories.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId": obj{"type": "string", "description": "The card id to find connections for"},
			},
			"required": []string{"cardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID string `json:"cardId"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" {
				return "", fmt.Errorf("cardId is required")
			}
			base := "/card/" + url.PathEscape(a.CardID) + "/connection/"

			parents, err := lkQuery(base + "parents?limit=100")
			if err != nil {
				return "", fmt.Errorf("getting parents: %w", err)
			}
			children, err := lkQuery(base + "children?limit=100")
			if err != nil {
				return "", fmt.Errorf("getting children: %w", err)
			}

			out, err := json.Marshal(obj{
				"parents":  json.RawMessage(parents),
				"children": json.RawMessage(children),
			})
			if err != nil {
				return "", err
			}
			return string(out), nil
		},
	},
	{
		Name:        "connect_cards",
		Description: "Connect a LeanKit AgilePlace card to parent or child cards. Parents can also be called epics, and child cards can also be called stories. Before calling, show the user the card and the cards it will be connected to (titles and ids, and which are parents vs children), and wait for them to confirm.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId": obj{"type": "string", "description": "The card to connect to other cards. The children and parents will be connected to this card."},
				"children": obj{
					"type":        "array",
					"items":       obj{"type": "string"},
					"description": "Card ids to connect as children of cardId. These cards can also be called stories.",
				},
				"parents": obj{
					"type":        "array",
					"items":       obj{"type": "string"},
					"description": "Card ids to connect as parents of cardId. These cards can also be called epics.",
				},
			},
			"required": []string{"cardId"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID   string   `json:"cardId"`
				Children []string `json:"children"`
				Parents  []string `json:"parents"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" {
				return "", fmt.Errorf("cardId is required")
			}
			if len(a.Children) == 0 && len(a.Parents) == 0 {
				return "", fmt.Errorf("pass at least one card id in children or parents")
			}
			connections := obj{}
			if len(a.Children) > 0 {
				connections["children"] = a.Children
			}
			if len(a.Parents) > 0 {
				connections["parents"] = a.Parents
			}
			return lkCommand("POST", "/card/connections", obj{
				"cardIds":     []string{a.CardID},
				"connections": connections,
			})
		},
	},
	{
		Name:        "edit_comment",
		Description: "Replace the text of a comment on a LeanKit AgilePlace card. Only edit comments the user wrote (createdBy matches the user from check_connection). Before calling, show the user the current and new text and wait for them to confirm. Once complete, give the user a link to the card, where the comment can be seen.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId":    obj{"type": "string", "description": "The card the comment is on"},
				"commentId": obj{"type": "string", "description": "The comment id"},
				"text":      obj{"type": "string", "description": "The new comment text, replacing the old text entirely"},
			},
			"required": []string{"cardId", "commentId", "text"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID    string `json:"cardId"`
				CommentID string `json:"commentId"`
				Text      string `json:"text"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" || a.CommentID == "" || a.Text == "" {
				return "", fmt.Errorf("cardId, commentId and text are required")
			}
			path := "/card/" + url.PathEscape(a.CardID) + "/comment/" + url.PathEscape(a.CommentID)
			return lkCommand("PUT", path, obj{"text": a.Text})
		},
	},
	{
		Name:        "set_card_blocked",
		Description: "Block a LeanKit AgilePlace card with a reason, or unblock it. Before calling, show the user the card (title and id) and the change (blocked with reason, or unblocked), and wait for them to confirm.",
		InputSchema: obj{
			"type": "object",
			"properties": obj{
				"cardId":  obj{"type": "string", "description": "The card id to change blocked status"},
				"blocked": obj{"type": "boolean", "description": "true to block the card, false to unblock it"},
				"reason":  obj{"type": "string", "description": "Why the card is blocked. Required when blocking."},
			},
			"required": []string{"cardId", "blocked"},
		},
		Run: func(args json.RawMessage) (string, error) {
			var a struct {
				CardID  string `json:"cardId"`
				Blocked *bool  `json:"blocked"`
				Reason  string `json:"reason"`
			}
			if err := json.Unmarshal(args, &a); err != nil || a.CardID == "" || a.Blocked == nil {
				return "", fmt.Errorf("cardId and blocked are required")
			}

			ops := []obj{{"op": "replace", "path": "/isBlocked", "value": *a.Blocked}}
			if *a.Blocked {
				if a.Reason == "" {
					return "", fmt.Errorf("reason is required when blocking a card")
				}
				ops = append(ops, obj{"op": "replace", "path": "/blockReason", "value": a.Reason})
			} else if a.Reason != "" {
				ops = append(ops, obj{"op": "replace", "path": "/blockReason", "value": a.Reason})
			}
			return lkCommand("PATCH", "/card/"+url.PathEscape(a.CardID), ops)
		},
	},
}

// reusing a reference to the same client, similar to .NET
var httpClient = &http.Client{Timeout: 30 * time.Second}

// lkSend is shared between lkQuery and lkCommand
func lkSend(req *http.Request) (string, error) {
	req.Header.Set("Authorization", "Bearer "+leankitToken)
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}

	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("LeanKit returned %s: %s", resp.Status, data)
	}

	if len(data) == 0 {
		return "ok", nil
	}

	return string(data), nil
}

// read only commands
func lkQuery(path string) (string, error) {
	req, err := http.NewRequest("GET", "https://"+leankitHost+"/io"+path, nil)
	if err != nil {
		return "", err
	}
	return lkSend(req)
}

// commands that mutate: put, patch, post
func lkCommand(method, path string, body any) (string, error) {
	if leankitReadOnly {
		return "", fmt.Errorf("The LeanKit AgilePlace MCP server is configured to be read-only mode. (LEANKIT_READ_ONLY=true)")
	}

	b, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest(method, "https://"+leankitHost+"/io"+path, bytes.NewReader(b))
	if err != nil {
		return "", err
	}

	req.Header.Set("Content-Type", "application/json")

	return lkSend(req)
}

func send(msg obj) {
	msg["jsonrpc"] = "2.0"

	// Go automatically adds a new line after when using Encode
	json.NewEncoder(os.Stdout).Encode(msg)
}

// cleanHost accepts LEANKIT_HOST however it was pasted and returns just the
// host: "https://acme.leankit.com/io/ " → "acme.leankit.com".
func cleanHost(h string) string {
	h = strings.TrimSpace(h)
	h = strings.TrimPrefix(h, "https://")
	h = strings.TrimPrefix(h, "http://")
	h = strings.TrimRight(h, "/")
	h = strings.TrimSuffix(h, "/io")
	return h
}

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Println(version)
		return
	}

	fmt.Fprintln(os.Stderr, "leankit-agileplace-mcp", version, "starting")

	// Getenv always returns an empty string if its unset, because package vars start as the Go zero value (empty string), so have to assign them now
	leankitHost = cleanHost(os.Getenv("LEANKIT_HOST"))
	leankitToken = os.Getenv("LEANKIT_TOKEN")

	if v := os.Getenv("LEANKIT_READ_ONLY"); v != "" {
		ro, err := strconv.ParseBool(v)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Invalid configuration. LEANKIT_READ_ONLY must be true or false, got:", v)
			os.Exit(1)
		}
		leankitReadOnly = ro
	}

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

			serverInstructions := `This server reads and updates LeanKit AgilePlace boards as the user who owns the API token. Before any tool that changes data, emphasize to the user exactly what will change and wait for them to confirm, while providing additional context as needed. Provide suggestions if it seems something might be useful to change or do in addition. Wait for the user to confirm before making any changes. When the user uses a name as a person, use find_user to get their id. When they name a lane, use list_lanes and match on expandedTitle. If there is ever any ambiguity, ask the user to confirm and then remember what they replied with. A user may refer to cards as stories, and parent cards as epics. Cards have a card type (Story, Defect, etc.) that can be set on create_card or changed with update_card; use list_card_types to find the ids. Remember their usage of these terms. Before create_card, use search_cards to check a similar card doesn't already exist. Keep answers easy to understand and read quickly: summarize results instead of repeating raw JSON. Whenever you mention a card, including in results from tools that list, search or get cards and after creating, updating or commenting on a card, show it as a markdown link to the card: https://` + leankitHost + `/card/<cardId>, with the card title (or its id when there's no title) as the link text. Comments don't have their own link, so for comments link to the card they're on.`

			send(obj{
				"id": req.ID,
				"result": obj{
					"protocolVersion": p.ProtocolVersion,
					// listing the categories of of features supported. claude then requests tools/list
					"capabilities": obj{"tools": obj{}},
					"serverInfo":   obj{"name": "leankit-agileplace-mcp", "version": version},
					"instructions": serverInstructions,
				},
			})

		case "ping":
			send(obj{"id": req.ID, "result": obj{}})

		// description for the tools offered and the schema for each
		case "tools/list":
			visible := []tool{}
			for _, t := range tools {
				if leankitReadOnly && !t.ReadOnly {
					continue
				}
				t.Annotations = obj{
					"readOnlyHint":  t.ReadOnly,
					"openWorldHint": true,
				}
				visible = append(visible, t)
			}

			send(obj{
				"id": req.ID,
				"result": obj{
					"tools": visible,
				},
			})

		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}

			json.Unmarshal(req.Params, &p)

			var text string
			isError := false

			// trying to find tool by the name claude requested
			var found *tool
			for i := range tools {
				if tools[i].Name == p.Name && !(leankitReadOnly && !tools[i].ReadOnly) {
					found = &tools[i]
					break
				}
			}

			if found == nil {
				text = "unknown tool " + p.Name
				isError = true
			} else if body, err := found.Run(p.Arguments); err != nil {
				text = p.Name + " failed: " + err.Error()
				isError = true
			} else {
				text = body
			}

			send(obj{
				"id": req.ID,
				"result": obj{
					"content": []obj{{"type": "text", "text": text}},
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
	}

	if err := scanner.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "stdin error:", err)
		os.Exit(1)
	}
}
