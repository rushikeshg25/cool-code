# Desktop workflows

These twelve improvements grew out of a review of five coding assistants and editors. The links below describe the reference behavior in each product’s documentation. The steps describe Cool-Code’s implementation. See the [desktop guide](desktop.md) for limits and shortcuts.

## Keep a conversation moving

| Task | In Cool-Code | Design reference |
| --- | --- | --- |
| Manage follow-ups | Click the queued count to pause delivery. Move a message with its attachments, remove it or edit it in an empty composer. Choose **Resume** to continue. | [Claude Code queues](https://code.claude.com/docs/en/interactive-mode#queue-messages-while-claude-works) |
| Pick a file while composing | Type `@parser` and press Tab. Filter the permitted files, preview one and add the lines you want. Escape backs out without editing the draft. | [OpenCode file references](https://opencode.ai/docs/cli/tui/) |
| Check an older conversation | In another thread’s **…** menu, select **Preview** to read up to six recent excerpts. The current draft and queue stay in place. | [Claude Code session picker](https://code.claude.com/docs/en/sessions#use-the-session-picker) |

## Find the relevant change

| Task | In Cool-Code | Design reference |
| --- | --- | --- |
| Jump between Git changes | In **Changes**, choose a file by path and line counts. Use the arrows to move between hunks. The working and staged views include changes by anyone. Navigation requires a complete text diff. | [Cursor review](https://cursor.com/changelog/2-1) and [VS Code edit navigation](https://code.visualstudio.com/docs/agents/run/review-code-edits) |
| Inspect a search result | Search the project with Ctrl+Shift+F. Results are grouped by file. Press ↑ or ↓ and Enter to open the matching line with surrounding code. Escape returns to the results. | [VS Code search](https://code.visualstudio.com/docs/editing/codebasics#_search-across-files) |
| Attach a range | Click one line and Shift-click the other end in either direction. Review the highlight and choose **Add lines to prompt**. File selections are checked again before sending. | [Zed selections](https://zed.dev/docs/ai/agent-panel) |

## Share evidence with the agent

| Task | In Cool-Code | Design reference |
| --- | --- | --- |
| Search scrollback | Choose **Find & select** in the terminal. Enter and Shift+Enter move between matches in a frozen view. Close it to return to the live shell. | [VS Code terminal](https://code.visualstudio.com/docs/terminal/basics) |
| Share terminal rows | Select the relevant rows and choose **Attach once**. Later shell output cannot alter the selection. | [Zed terminal context](https://zed.dev/docs/ai/agent-panel) |
| Share action results or console output | Open a project action result or **Console → Find & select output**. Select an excerpt without rerunning the command or reloading the browser. | [VS Code chat context](https://code.visualstudio.com/docs/chat/copilot-chat-context) |

Check the selected text for secrets before sending. Automatic redaction has limits. One output attachment can contain up to 500 rows and 8 KiB. It stays out of saved drafts. The model can still quote it in a persisted reply.

## Inspect what the agent can do

| Task | In Cool-Code | Design reference |
| --- | --- | --- |
| Check a tool rule | Open **Permissions**, filter by tool name and select an exact match. The list shows inherited denials and the effective rule for shared read aliases. | [Claude Code permissions](https://code.claude.com/docs/en/permissions#manage-permissions) |
| Inspect the next input | In **Activity → Pinned files and budget**, review estimated system, tool and history costs, the reply reserve and any projected trimming. Unpin a file to recalculate locally. | [Claude Code context command](https://code.claude.com/docs/en/commands) |
| Check an agent job | On Linux and macOS, **Activity** shows the current thread’s background jobs. Inspect the latest output or stop one job after confirmation. The terminal runs separately. | [Claude Code background tasks](https://code.claude.com/docs/en/desktop#watch-background-tasks) |

## Try it in one pass

Run a test in the terminal. Find the first failure and attach just the relevant rows. Search for the failing function, select its implementation and add those lines to the same draft. Ask the agent to explain the failure. While it works, queue the regression test you want and revise the follow-up if the diagnosis changes. When the edits are ready, use **Changes** to review each hunk and leave comments.
