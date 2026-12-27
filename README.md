# leankit-agileplace-mcp

An MCP server for LeanKit AgilePlace. Read, manage, update cards, connections, tasks, and assignments with Claude Code or other MCP clients that run local servers. Linux, macOS, and Windows are all supported.

## Setup

### 1. Get an API token

Go to AgilePlace -> top right, click on avatar -> Account Settings / My Profile -> API Tokens -> Create a token  
Treat the token like a password: once configured, everything the MCP server does is done as you

### 2. Download

Download the file for your OS from the [latest release](https://github.com/ncn-ends/leankit-agileplace-mcp/releases/latest) and put it somewhere permanent, such as `C:\tools\leankit\` or `~/bin/`.

| OS                              | File                                                                                                                                                 |
| ------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| Windows                         | [leankit-agileplace-mcp-windows.exe](https://github.com/ncn-ends/leankit-agileplace-mcp/releases/latest/download/leankit-agileplace-mcp-windows.exe) |
| macOS (Apple Silicon and Intel) | [leankit-agileplace-mcp-macos](https://github.com/ncn-ends/leankit-agileplace-mcp/releases/latest/download/leankit-agileplace-mcp-macos)             |
| Linux                           | [leankit-agileplace-mcp-linux](https://github.com/ncn-ends/leankit-agileplace-mcp/releases/latest/download/leankit-agileplace-mcp-linux)             |

- **Windows:** if SmartScreen shows "Windows protected your PC", choose **More info**, then **Run anyway**.
- **macOS:** make it executable and remove the download quarantine:
  ```sh
  chmod +x leankit-agileplace-mcp-macos
  xattr -d com.apple.quarantine leankit-agileplace-mcp-macos
  ```
- **Linux:** `chmod +x leankit-agileplace-mcp-linux` on the file

### 3. Connection with Claude and configuration

**macOS / Linux:**

You only need to run this once to register. You don't need to re-register after downloading a new update, unless the file location changes.  
Note: If you're uncomfortable with giving the MCP server access to changing things in LeanKit, you can add `-e LEANKIT_READ_ONLY=true`

```sh
claude mcp add leankit-agileplace-mcp --scope user -e LEANKIT_HOST=yoursubdomain.leankit.com -e LEANKIT_TOKEN=<your token> -- /absolute/path/to/leankit-agileplace-mcp.exe
```

`--scope user` makes the server available in every project. Without it, the server is only available in the current project, which might be the only way to register MCP servers in some Claude organizations. Check with your organization admin if registration fails.  
Replace `<your token>` with your actual token. Since this puts the token in your shell history, make sure to clear your shell history afterward.

| Variable            | Required | Description                                                                       |
| ------------------- | -------- | --------------------------------------------------------------------------------- |
| `LEANKIT_HOST`      | Yes      | Your AgilePlace host, e.g. `yoursubdomain.leankit.com`. Host only, no `https://`  |
| `LEANKIT_TOKEN`     | Yes      | Your API token                                                                    |
| `LEANKIT_READ_ONLY` | No       | Set to `true` to hide and block every tool that changes data. Defaults to `false` |

### 4. Check it works

Restart Claude Code, then run:

```sh
claude mcp list
```

`leankit-agileplace-mcp` should show **Connected**. To check it really works, you can ask Claude to "check my LeanKit connection".  
You may need to start a new chat session to use the MCP server.

## Tools

Write tools ask you to confirm before making changes, act as you in AgilePlace, and are hidden when `LEANKIT_READ_ONLY=true`.  
You don't need to use these tools directly, Claude will use these to answer anything you ask.

| Tool                   | Type  | Description                                                                  |
| ---------------------- | ----- | ---------------------------------------------------------------------------- |
| `check_connection`     | Read  | Check the connection and show which user the token belongs to                |
| `list_boards`          | Read  | List the boards you can access                                               |
| `get_board`            | Read  | Get a board, including its lanes                                             |
| `list_lanes`           | Read  | List a board's lanes that can hold cards                                     |
| `list_card_types`      | Read  | List a board's card types (Story, Defect, ...) with their ids                |
| `lane_counts`          | Read  | Card count and total size per lane                                           |
| `list_cards`           | Read  | List the cards on a board, with sorting, paging and a "changed since" filter |
| `list_blocked_cards`   | Read  | List the blocked cards on a board, with reasons                              |
| `search_cards`         | Read  | Search cards by title or external id                                         |
| `my_cards`             | Read  | Cards you're assigned to or subscribed to                                    |
| `user_cards`           | Read  | Cards assigned to a specific user                                            |
| `find_user`            | Read  | Find users by name, username or email                                        |
| `get_card`             | Read  | Get full details of a card                                                   |
| `get_card_comments`    | Read  | Get a card's comments                                                        |
| `get_card_history`     | Read  | Get a card's activity history                                                |
| `get_card_tasks`       | Read  | Get the tasks on a card's taskboard                                          |
| `get_card_connections` | Read  | Get a card's parent and child cards                                          |
| `add_comment`          | Write | Add a comment to a card                                                      |
| `edit_comment`         | Write | Edit the text of a comment                                                   |
| `update_card`          | Write | Update a card's title, description, type, size or dates                      |
| `move_card`            | Write | Move a card to another lane                                                  |
| `assign_card`          | Write | Assign or unassign users on a card                                           |
| `set_card_blocked`     | Write | Block a card with a reason, or unblock it                                    |
| `create_card`          | Write | Create a card in a lane or on a board, optionally with a card type           |
| `add_task`             | Write | Add a task to a card's taskboard                                             |
| `connect_cards`        | Write | Connect cards as parents or children                                         |

## Updating

Repeat the same steps in setup, but you don't need to re-register in Claude.

## Building from source

Requires Go 1.27.3 or later. With Nix, `nix develop` provides Go and the other tools used below.

```sh
go build .
```

Releases use calendar versions (`YY.M.N`, e.g. `26.11.1`):

```sh
./scripts/release.sh                  # propose the next version, build, tag and push
./scripts/release.sh build 26.11.1    # only build the release binaries into dist/
```

Building the universal macOS binary locally needs `lipo` or `llvm-lipo` (included in `nix develop`).

## Roadmap

- [x] Basic MCP server that Claude can talk to with hello world
- [x] Connect to LeanKit AgilePlace with configured env vars `LEANKIT_HOST` and `LEANKIT_TOKEN`, verifying it works with a `check_connection` tool
- [x] Find cards related tools
- [x] Implement read only mode configured with `LEANKIT_READ_ONLY=true`
- [x] First command tools: add comments
- [x] Update card related tools
- [x] First release with gh actions pipeline
- [x] Lane movement and assignment tools
- [x] Card creation tools
- [x] Task creation and management tools and card connection tools
- [ ] Hosted remote HTTP server to connect MCP server without needing to download

## License

MIT. See [LICENSE](LICENSE).

## Credit

Created by [ncn-ends](https://github.com/ncn-ends)
