# Cool-Code Desktop

The optional [Gio](https://gioui.org/) client runs the Go agent in the same process as its window. Use it to explore a project, follow a turn, approve a command and review the resulting changes alongside the conversation. See [the laptop benchmarks](benchmarks.md) for the framework decision.

![A Cool-Code conversation beside the working tree diff after a Go test passed](desktop.png)

This capture uses a temporary project and a scripted local provider. The edit, Git diff and Go test ran on the host.

Read [twelve desktop workflows](desktop-workflows.md) for practical examples and the design references behind them.

## Install the desktop

Choose a `cool-code-desktop_` download from [Releases](https://github.com/rushikeshg25/cool-code/releases/latest). Download the matching `.sha256` file. Check the package before opening it.

- **Ubuntu 24.04** — In the download folder, run `sha256sum -c cool-code-desktop_ubuntu_amd64.deb.sha256` and then `sudo apt install ./cool-code-desktop_ubuntu_amd64.deb`. Use `arm64` in both commands on Arm systems. Launch **Cool-Code** from the app menu or run `cool-code-desktop /path/to/project`.
- **macOS** — Choose `arm64` for Apple silicon or `amd64` for Intel. Run `shasum -a 256 -c cool-code-desktop_macos_arm64.zip.sha256` with the matching filename. Extract the ZIP and move **Cool-Code.app** to Applications. The app is ad-hoc signed and has no Apple notarization. macOS may block it.
- **Windows x64** — Compare `(Get-FileHash .\cool-code-desktop_windows_amd64.zip -Algorithm SHA256).Hash` in PowerShell with the checksum file. Extract the ZIP and open **cool-code-desktop.exe**. Windows may warn about the unsigned publisher.

Choose a trusted project folder when prompted. You can use the agent without installing the CLI. Git powers repository views. The [integrated browser](#integrated-browser) needs Chrome and a separate driver.

## Build on Linux

Use the Go version from [go.mod](../go.mod) with cgo enabled. On Ubuntu, install the native development libraries once.

```sh
sudo apt-get update
sudo apt-get install -y build-essential pkg-config libwayland-dev libx11-dev \
  libx11-xcb-dev libxkbcommon-x11-dev libxcursor-dev libxfixes-dev \
  libvulkan-dev libegl-dev libgles-dev
```

From the checkout root, build and run the client for a directory you trust.

```sh
make desktop-test desktop
./cool-code-desktop .
./cool-code-desktop -resume 1234abcd /path/to/project
```

From a terminal, omit the path to use the current directory. When you launch from an app menu, select a recent project or enter a trusted folder’s full path before the agent starts. Replace the example ID with a full session ID or its unique eight-character prefix. The [desktop module](../desktop/go.mod) depends on the local checkout. Ordinary CLI builds and tests work without Gio or a display server. Building the desktop produces a separate executable and leaves the installed CLI alone.

## First conversation

1. Click the model beside **Send** or press **Ctrl+M**. If you need a connection, choose a provider and use existing credentials or save a key. The model menu opens in chat. Search by name or enter an exact ID, then press Enter or click a result. Your draft stays in place.
2. Ask a question, request a plan, or describe a change and its tests. For a proposal, say “Plan the change and stop before editing.” You can approve the work in the next message. This instruction leaves tool permissions in effect.
3. Select the shield below the composer to open **Permissions**. Its label shows the current command and edit defaults. For individual edit previews, open **Settings → Permissions**, enter `edit_file` and choose **Ask first**. A test approval can be limited to one invocation or the exact command, project root and timeout in this chat. The same command can execute different code after a file changes.
4. Choose **Changes** to inspect the working tree, staged diff or Git status. **Review** sends the selected diff to the configured model for a read-only review. **Files** previews allowed files. **Activity** shows tool results, tasks and token usage.

The desktop reads the CLI’s `~/.coolcode/settings.json`, `~/.coolcode/credentials.json`, permitted project preferences and inherited environment. It does not load a project’s `.env`. For a custom endpoint, supply credentials through the trusted environment settings described in [Providers](../README.md#providers). The window remembers the provider, model and reasoning effort you choose for each thread, even after switching between three or more chats. A fresh thread uses your configured defaults. Restoring a choice still uses the normal credential and endpoint checks. The provider may limit which effort levels a model supports.

For shell commands, check the project path and the quoted command before choosing **Allow once**. A different working directory appears separately. Scroll inside a long approval to see all the details. The action buttons stay in place. **Deny** leaves a visible decline in the activity list without running the command.

If a saved conversation ends with an unanswered prompt, the desktop marks it when you reopen the chat. Use the pencil beside a text prompt to edit it in a new thread. Reopening the original chat never sends the message again.

### Model and reasoning

- Press **Ctrl+M** or use `/model` between turns. The current model starts at the top. An exact model ID takes priority when you search. Press **Enter** to choose the highlighted result. Refresh fetches the selected provider’s list again. If discovery fails, enter the full ID and choose **Use ID**.
- Choose **Reasoning** in that menu or press **Ctrl+Shift+E**. Use ↑ and ↓, then Enter. **Default** lets the provider decide. You can also enter `/effort high` or `/effort default`. Providers that manage reasoning themselves have no effort selector.
- **Settings → Chat → Default reasoning** applies to new chats on this device. **Configured** follows project and CLI settings. **Provider Default** omits the effort even when the project specifies one. Changing this setting leaves the current chat alone.
- **Fast mode** is off unless you enable it. It requests a faster service tier and [may cost more](https://developers.openai.com/api/docs/guides/fast-mode). The switch appears for recognized OpenAI models and for compatible endpoints that advertise `fast` or `priority` for the selected model. Changing the model or provider clears it. Check the label beside Send when returning to an older thread, since this switch lasts only while the connection stays loaded.

## Settings and navigation

Click the folder name to switch projects. It appears above the composer on the start screen and moves to the header in short windows. On wider windows, **Files**, **Terminal** and **Changes** sit beside the folder. During a conversation, open the right pane for **Files**, **Diff** and **Activity**. The sidebar groups the current folder’s threads under one project switcher.

Open **Settings** with **Ctrl+,** or the gear in the sidebar. **General** links to every settings page, even when the window is too narrow for the sidebar. Under **Display**, switch themes, change zoom or hide token usage for this window. On larger screens, start typing to filter settings, use ↑ and ↓ to highlight a page and press Enter to open it. Click the Settings breadcrumb to return to General, press Escape to go back or click × to close.

- **Providers** keeps connection errors in the form. Leave the API key blank to reuse existing credentials. **Save key** replaces the stored key for that provider. When connecting a different provider, **Save key and continue** saves the credential before opening the model menu. The chat switches providers only when you choose a model. For a custom endpoint, manage credentials through the environment. Switching providers or leaving the form discards an unsaved key.
- **Ctrl+Shift+A** opens Permissions. Older restricted chats migrate to individual denials for tools that could change state. You can reset each rule separately.
- **Permissions** shows the current defaults. Choose **View rules and test approvals** to inspect overrides. Search by name or select a tool in the list, then choose **Ask first**, **Deny** or **Reset**. **Default** follows the thread’s normal checks. An inherited denial comes from an older saved chat. The read_file and open_file_at names share the stricter rule, so check both when resetting one. Changing a rule clears test approvals and automatic checks. **Clear test approvals** appears when the thread has remembered test grants and removes only those grants.
- Open **Commands** from the sidebar or the grid icon in the composer. Search by name or description. Use the arrow keys and Enter to choose. With an unsent message, commands that need the composer open a separate **Run command** form. You can supply arguments or go back without losing the draft.
- Click the project name or press **Ctrl+O**. The picker shows the current folder first, then saved projects and their checkouts, followed by recent folders. Search by name, use ↑ and ↓ with Enter, or press **Ctrl+1** through **Ctrl+9**. Choosing a folder switches projects in the current window. You can also enter an absolute path or a relative path such as `./examples`. Only open folders you trust.
- Return to a project to resume its last saved chat or new thread. The picker remembers folders you visited in this window, even before you save a chat. Each folder keeps its own drafts and paused follow-ups.
- Switching projects closes the previous agent’s browser and clears its temporary permissions. If the agent has background commands running, Cool-Code asks before stopping them. Decline to stay in the current folder.
- Paste a copied folder path with **Ctrl+V**, **Ctrl+Shift+V** or the clipboard button. Check the path and press **Enter** to open it. The picker accepts local file links and decodes escaped spaces. On Wayland, it uses `wl-paste` from `wl-clipboard` when available so you can retry after copying an image. Otherwise it uses the native clipboard.
- The arrows above thread search move through the saved threads you visited in this window. Use **Archived** near the bottom of the sidebar to find older conversations.

## Projects and actions

Open **Settings → Projects** or type `/projects`. Add the full path to an existing folder, or use **Import projects and threads** to pin a folder from local Cool-Code history. Threads open in place. Removing a project clears its customizations and hides it from the picker. Your files and saved threads stay on disk.

- Choose a project to set its display name and a one to three character icon. Link other local checkouts to share the name, icon and actions. Each checkout keeps separate threads. Search by name or path with **Ctrl+O**.
- Add a **Default action** for all projects or a **Project action** for one project and its checkouts. A project action with the same name replaces its default. An optional shortcut uses Ctrl+Alt+1 through Ctrl+Alt+9 (Cmd+Alt on macOS).
- Run an action from **Project tools** or its shortcut. Check the command and current folder before choosing **Allow once**. Actions require Bash on PATH, respect a thread's shell denial and time out after five minutes. The result opens in a searchable preview showing whether it succeeded. Actions run locally without a model.
- Personalizations and commands are saved on this device in `~/.coolcode/desktop-projects.json`. Keep secrets out of commands.

## Keybindings

Press **F1** or choose **Settings → Keybindings**. Filter by command, key or focus condition. Choose **All projects** or **This project**, click a command and press a shortcut. Use Ctrl on Linux and Windows or Cmd on macOS, with a letter and optional Shift or Alt. **Add shortcut** records a second shortcut. **Reset** appears for overrides and restores the inherited binding. The JSON button shows saved overrides in `~/.coolcode/desktop-keybindings.json`. Reserved editing keys and collisions are rejected.

Click a condition to cycle through **Outside terminal**, **Always**, **Right pane open** and **Composer focused**. Choose Zed, VS Code or Cursor as the local editor. Its launcher must be on PATH.

- Ctrl+[ and Ctrl+] move through visited threads. Ctrl+Shift+F searches project files for literal text using the thread’s grep permissions. Matches are grouped by file. Click a match or use ↑, ↓ and Enter to preview up to 200 lines around the match. Escape returns to the results. Choose **Search** to refresh them after a file changes.
- Ctrl+Alt+B toggles the pane. Ctrl+T chooses another tool and Ctrl+W hides an open pane. Ctrl+Alt+J opens side chat. Ctrl+Alt+O opens the project in the selected editor.

## Reading replies

Headings, emphasis, nested lists, quotes, tables and code appear as replies stream. Cool-Code checks complete lines for secrets before showing them, so the last line of a reply can appear when the stream ends. A table takes shape when its separator row arrives.

**Copy** keeps the original Markdown. **Copy code** copies the code received so far without the surrounding fences. Links and images display as text. Use the file buttons below a reply to open project files. Code blocks never create file buttons.

The percentage below the composer shows how much of the model’s context window is in use. Hover for token counts or click to open **Activity**. Cool-Code uses the last reported input count when available and marks estimates in the details. If the window size is unknown, the footer shows a token count instead.

In **Activity → Pinned files and budget**, check the estimated cost in tokens of system instructions, pinned files, tool definitions and history. The input budget accounts for the reply reserve and local limits. It excludes your unsent draft and one-time attachments. Unpin a file to recalculate the estimate. This view makes no model request.

**Activity → Background jobs** appears when the agent starts a background command on Linux or macOS. Open **Output** for up to 100 recent log lines. Choose **Stop** and confirm to cancel one running job in the current thread. This leaves your interactive terminal alone.

## Chat preferences

In **Changes**, click the file name to see additions and deletions for each file with text changes. Pick a file or use the up and down arrows to move between change blocks. The list covers complete text diffs in the selected working or staged view. Binary changes and incomplete diffs remain in the original view.

To leave feedback, click a diff line or press **Ctrl+Shift+R** (**Cmd+Shift+R** on macOS). Use ↑ and ↓ to choose a line, Shift+↓ to extend the range, then Enter to add a note. Enter saves it locally and Esc cancels. Use **Comments** above the composer to inspect, edit, reselect or remove a note, or return to its source. Comments stay with this open draft and go together in one normal message. You can send them with or without a typed question. Nothing is posted to GitHub. **Review** still reviews the whole diff.

Each note covers up to 20 lines on one side of one working or staged hunk. Deleted lines use the old file. Renames can appear as separate additions and deletions. The desktop checks the current permitted diff again before sending. Reselect or remove stale notes, and refresh incomplete diffs. Each excerpt and note is limited to 2 KiB, with up to 12 notes and 24 KiB total including file selections and labels.

Type **@** or **@part-of-a-name** at a word boundary and press **Tab** or click **Choose file**. Filter up to 20,000 permitted project files, move with ↑ and ↓, then press Enter to preview. Escape returns to the picker and a second Escape cancels it. Only **Add lines to prompt** attaches content and replaces the fragment with the file path. Typing or sending an email address or path never attaches a file.

To include file lines once, click the first line in a file preview and Shift-click the other end of the range. You can also type a range such as `20-45`. Choose **Add lines to prompt** when ready. Or enter `/attach @src/parser.go#20-45` in either client. Spaces in the path are fine. Click the attachment to review the excerpt or × to remove it. In the terminal, Ctrl+G attaches a reference on its own final line or removes the last selection. Plain paths and examples stay text. Up to three ranges are checked again at delivery, including queued prompts. Each range can include 500 lines or 8 KiB, with a combined 24 KiB limit including labels. Files must be readable UTF-8 text up to 16 MiB. Selections are never pinned or saved.

Open **Settings → Chat** to change how the composer and saved conversations work on this device. **Preview Markdown as you type** shows a live excerpt above your draft. Turn on **Preview up to eight lines** for more context. The message keeps your original Markdown.

- **Enter** sends by default. Choose **Ctrl+Enter** to let Enter insert a newline. Shift+Enter always inserts a newline. Use Cmd on macOS.
- **Queue** waits until the current turn ends. **Steer** adds input at the next model request in that turn. It does not interrupt an active command. Press Ctrl+Enter for the opposite behavior once, or Ctrl+Shift+Enter if Ctrl+Enter is your send shortcut. On cancellation, undelivered messages stay paused.
- **Resize image attachments** fits the longest edge of a large `/image` attachment to 2,000 pixels. Turn it off to keep original dimensions. Both modes remove metadata and require a permitted project PNG or JPEG within 10 MiB, 12 megapixels and 8,192 pixels per side.
- **Subagents and side chats** can open in the side panel or main view. Ctrl-click or middle-click to open in the main view once. Choose **Side chat** from Project tools or use `/btw`. Each question uses the selected provider with limited thread context and no tools. Switching threads clears the side chat.
- **File links** open a local file preview in a dialog or the right pane. The dialog leaves the pane intact. File permissions still apply.
- **Reopen at my last message** scrolls to the latest user message in the loaded history.

## Subagents

Ask in chat, for example, “Use two agents to trace login and find where settings load.” When the model starts an investigation, a name appears beside **Browser** and **Terminal**. Click the name to see the task, tool activity and report in the right pane. You can keep typing in chat.

- Choose another name to switch reports. In a narrow pane or a thread with more agents, open the **1 of 3** menu to see all the names. **Ctrl+Shift+J** opens an active or recent agent.
- **Stop** inside the pane cancels only that agent. The stop button in chat cancels the whole turn. Hiding the pane leaves the work running.
- The parent can run two investigations at once. Read each report as it finishes. The parent receives the reports in request order. Click a named chat row to reopen a report, including in saved threads.
- To request a single investigation directly, type `/explore Where is the project path validated?` in the composer. Include the context the agent needs. These tasks run separately from chat. The desktop keeps up to 20 such reports per cached thread until the window closes or the thread leaves the cache.
- Agents can search and read project files. They cannot edit, run shell commands, use the interactive browser or delegate. They skip tools that require individual approval. Use **Settings → Permissions** to require approval for `spawn_agent` or deny it.

## Browser and terminal pane

Select the right pane icon in the header or **+** in an open pane. While the picker has focus, press **B** for Browser, **T** for Terminal, **F** for Files, **D** for Diff or **A** for Activity. The toolbar also has direct Browser and Terminal buttons. Drag the divider to resize the pane on the right. Chat and the pane scroll independently. Switch tabs to keep a page and a shell open at the same time. Use the expand button to fill the workspace and press it again to restore the split. Narrow windows show one view at a time.

**Ctrl+L** returns focus to the composer. In split view the pane stays visible while you type or send a message. **×** hides the pane and keeps both sessions running. Reopen it to pick up where you left off.

### Local terminal

Press **Ctrl + backtick** or use `/terminal` to start an interactive shell in the project folder. Each folder has its own shell. It keeps running when you switch threads or projects. Return to the folder and reopen Terminal to use the same shell. On Unix the desktop starts zsh, bash or fish without your usual interactive configuration, or falls back to `/bin/sh`. On Windows it starts `cmd.exe /D`.

- Scroll with the wheel, drag the scrollbar or use **Shift+Page Up** and **Shift+Page Down**. When you scroll back, the terminal tries to keep the same line at the top as you zoom or drag the divider. The shell keeps up to 2,000 lines of scrollback.
- **Find & select** opens a local snapshot of the terminal and its scrollback. Type to find matching rows. Enter and Shift+Enter move between matches. Closing the snapshot returns to the shell.
- **Copy view** copies the visible rows. **Ctrl+Shift+V** pastes a single line of up to 4 KiB without control characters. Press Enter to run it.
- **Ctrl+C** interrupts the foreground command. **End shell** stops the shell. Choose **New shell** to start over. Closing the window ends all its project shells.

Commands you type here run with your account’s permissions, without agent approval prompts. The agent runs its own commands separately. Both can change files in the same project.

### Attach output once

In the terminal snapshot, a project action result or the browser’s **Console → Find & select output**, click a line and Shift-click to extend the selection. Check the highlighted rows for sensitive text. Automatic redaction cannot detect every secret. Choose **Attach once** to add an excerpt to the draft, then type your question. Click the attachment to review it or × to remove it before sending.

The desktop sends only the selected rows with that prompt. The excerpt stays out of draft recovery and saved message text. Each prompt accepts one output excerpt of up to 500 rows or 8 KiB, within the 24 KiB attachment budget. Opening a snapshot does not rerun a command or refresh a page.

## Integrated browser

Open **Browser** from the toolbar or **Activity**, press **Ctrl+Shift+B**, or use `/browser`. Enter a trusted HTTP or HTTPS URL and press Enter. The browser can reach local apps such as `http://localhost:3000`. Navigation and interactions follow the thread’s command approvals and `browser` rule. **End session** remains available after a rule change.

The desktop and the agent share one isolated headless Chrome session per processor. The preview updates after actions. Use **⋮ → Refresh preview** to capture changes that happen later. The reload arrow reloads the website.

- Click, right-click, drag or scroll inside **Page**. A ring marks the last coordinate action. To enter text, click a page field, select the keyboard icon, type into the desktop field and choose **Type**. **Enter** sends the Enter key to the page. Page up and Page down are in **⋮**.
- Use **⋮ → Page text** to inspect the most recent accessibility snapshot. **Ctrl+F** searches those lines. **Preview zoom** magnifies the local image and adds scrollbars without changing the page or requesting a new snapshot. **Console** and **Network** request diagnostics.
- **×** hides the pane. **⋮ → End session** closes the isolated browser. Closing the window or evicting the thread also closes its session. A stored conversation does not restore a live page.

Try “Open my local app, find the Save button, hover over it, then click it and check the confirmation.” The agent can also double-click, right-click, drag between elements, toggle checkboxes, select options, type into the focused field and scroll. Pointer actions stay inside the 1280 × 720 Chrome viewport. The agent uses element references or asks for on-page coordinates. It cannot see your system desktop.

Ordinary chats advertise only browser navigation. Once Chrome opens, the agent gets the full controls. It can ask for just the controls, search the page, or page through the accessibility text. Small changes return a short update. [Browser tool details](agent-tools.md#integrated-browser) explain the limits.

Avoid entering secrets. The agent can inspect the same page, and browser text from agent tool calls can reach the provider and the saved conversation. The desktop keeps preview images local. Manual browsing does not create chat messages.

### Browser setup

Install Google Chrome and Node.js, then run `npm install -g @playwright/cli@0.1.23`. Restart the desktop with `playwright-cli` on your PATH. If the app menu uses a different PATH, launch from your configured terminal. Normal chat and subagents need no browser installation.

To check the driver from a source checkout, run the following commands.

```sh
COOLCODE_BROWSER_TEST=1 go test -count=1 ./internal/tools -run TestBrowser
(cd desktop && COOLCODE_BROWSER_TEST=1 go test -count=1 -run TestBrowserSharedLive)
```

Both checks use local test pages. The desktop check uses a scripted model and temporary credentials.

## Controls

Press **F1** or **Ctrl+/** to see your current bindings. The table lists the defaults. On macOS use **Cmd** in place of **Ctrl**, except for **Ctrl+Tab** and **Ctrl+Shift+Tab**.

Zoom is per window and works in menus, previews and the startup project picker. Click the percentage in the header or press **Ctrl+0** to reset it. In the model picker, **Ctrl+Shift+E** opens reasoning on supported providers. **Ctrl+M** returns to your model search without changing your selection.

| Action | Shortcut or command |
| --- | --- |
| Zoom in or out in 10% steps, from 70% to 200% | Ctrl++ or Ctrl+=, Ctrl+- |
| Reset zoom | Ctrl+0 |
| Show or hide the sidebar | Ctrl+B |
| Rename the open thread or highlighted search result | F2 |
| Return to the composer | Ctrl+L |
| Queue a follow-up or steer the active turn | Enter to queue, Ctrl+Enter to steer. Change these under **Settings → Chat** |
| Insert a newline | Shift+Enter |
| Decline a prompt, close search or a panel, or stop the turn | Esc |
| Stop the current turn directly | Ctrl+. |
| Search loaded messages, or the open file list, preview, status, diff or browser snapshot | Ctrl+F, then Enter or Shift+Enter for next or previous |
| Search saved threads by title or ID | Ctrl+K or `/sessions`, then ↑ / ↓ and Enter |
| Switch to a saved thread in list order | Ctrl+1 through Ctrl+9, including filtered results |
| Next or previous saved thread | Ctrl+Tab or Ctrl+Shift+Tab |
| Start a thread or fork the current one | Ctrl+N or `/fork` |
| Switch projects in the current window | Ctrl+O |
| Manage local folders and actions | **Settings → Projects** or `/projects` |
| Run a configured project action | Ctrl+Alt+1 through Ctrl+Alt+9 |
| Open Settings | Ctrl+, or `/settings` |
| Start or finish dictation | Ctrl+Shift+Space or the microphone beside Send |
| Model and reasoning menu | Ctrl+M or `/model` |
| Provider credentials | Ctrl+Shift+M or `/connect` |
| Choose reasoning effort | Ctrl+Shift+E, then ↑ / ↓ and Enter, or `/effort high` |
| Open files or working changes | Ctrl+P or Ctrl+Shift+G |
| Inspect files and changes | `/files **/*.go`, `/file main.go`, `/diff staged`, `/review working` |
| Inspect an agent | Ctrl+Shift+J or `/subagents` |
| Start a direct investigation | `/explore TASK` |
| Show or hide the browser | Ctrl+Shift+B or `/browser URL` |
| Show or hide the terminal | Ctrl + backtick or `/terminal` |
| View activity | Ctrl+Shift+U or `/tasks` |
| Manage context | `/context`, `/pin main.go`, `/unpin main.go`, `/add-dir PATH`, `/compact preview` |
| Manage permissions and inspect checks | Ctrl+Shift+A, `/permissions`, `/permissions clear-tests`, `/checks`, `/checkpoint` |
| Ask an aside or attach a project image | `/btw QUESTION`, `/image path.png QUESTION` |
| Browse available commands | Ctrl+Shift+P, `/help` or the grid icon in the composer |
| Show keyboard shortcuts | F1, Ctrl+/, `/shortcuts` or the keyboard icon beside Commands |
| Preview or customize a theme | **Settings → Appearance**, Ctrl+Shift+T or `/theme` |
| Apply or save a theme in the picker | Ctrl+S |
| Switch between Dark and Light | **Settings → General → Use Light** or **Use Dark** |

Find counts matching messages or lines. Inside a long reply, it jumps to the first matching paragraph, table row or line of code. You can keep scrolling with Find open. Load earlier messages to include them. With files, changes or a browser snapshot open, Find searches that panel. Beside other tools, it searches chat. Press **Ctrl+L** first if the terminal has focus. In short windows, Find temporarily hides the idle composer so you can read the results. **Esc** or **Ctrl+L** returns to your draft after a chat search.

During a turn, you can still zoom, check activity, find text, steer the turn or queue a message. Thread switching and configuration shortcuts are disabled until the turn finishes. A pending approval takes priority. Ctrl+Enter cannot grant permission. Escape declines the request and Ctrl+. stops the turn.

## Voice dictation

Use the microphone beside Send or press **Ctrl+Shift+Space** (**Cmd+Shift+Space** on macOS). The first time, Cool-Code opens **Settings → Voice** for setup.

1. Choose **Install engine** to download the [transcribe.cpp v0.6.0 runtime](https://github.com/handy-computer/transcribe.cpp/releases/tag/v0.6.0) for this computer. The desktop checks its size and SHA-256 before installation.
2. Choose **Download** beside a model, or **Select** for an existing file. The catalog includes Parakeet Unified English, Parakeet TDT v3, Cohere Transcribe 2 and Nano, Qwen3 ASR, Nemotron and Moonshine Tiny. Check the [published model cards and licenses](https://huggingface.co/handy-computer) before downloading. A trusted compatible GGUF file can also be selected by absolute path. If the same file is available in T3’s local speech model folder, Cool-Code offers to use it in place. Keep that file available while it is selected.
3. **Test model** starts a recording for the settings page only. Choose **Finish** to see a test transcript. To dictate into chat, return to the composer and use the microphone to start and finish. **Escape** cancels. Recordings stop after 45 seconds.
4. Review the appended text and press Enter when ready. Dictation cannot approve a tool or send a message by itself. Switching threads or hiding the composer behind the sidebar or a full-width tool cancels dictation.

**Hardware** switches between automatic acceleration and CPU. **Unload model** cycles through immediate unloading and 5 or 15 minutes of inactivity. **Unload now** stops the local worker. Model choices and dictionary entries are shared by desktop windows on this computer, independently of chat provider settings.

Under **Language and vocabulary**, leave the language blank for the model default or enter a supported language code. Cohere defaults to `en`. Add spellings or substitutions separated by commas, such as `Gio, cool code=Cool-Code`, and choose **Save**. The dictionary applies locally after transcription.

Audio stays in memory on this computer. The desktop stores preferences in `~/.coolcode/desktop-voice.json` and downloads in `~/.coolcode/voice/`. Text you submit follows the same provider and history rules as typed prompts. To troubleshoot an empty recording, check the system’s default input device and microphone permissions. If the model fails to load, try CPU or a smaller model.

## Themes

Open **Settings → Appearance** or press **Ctrl+Shift+T** (**Cmd+Shift+T** on macOS). Select Dark, Light, Midnight, Forest, Plum or Sand to preview it. You can also use ↑ / ↓ and Enter. Choose **Apply** below the choices to keep the preview or Escape to return to your previous colors. The **Use Light** or **Use Dark** button in General applies that preset immediately.

Choose **Customize**, enter a name and set the background, sidebar, surface, text and accent colors. Use six-digit hex values such as `#151B25` or choose an accent swatch. The preview keeps the last readable colors if an entry is incomplete or the text contrast is too low. **Save theme** makes your theme active.

Use **Edit theme** to change a saved theme. A different name saves a copy. Deleting the active theme restores Dark. Both desktop builds share colors in `~/.coolcode/desktop-themes.json`. Other windows load changes when you reopen Themes. The CLI and provider settings are separate.

## Switching threads and stopping turns

Search, the filter icon and the pencil share one row at the top of the sidebar. Click **Search** or press **Ctrl+K** to find a saved thread by title or ID. Use the filter icon to show **All threads**, **Last 7 days**, **With drafts**, **Pinned** or **Archived**. Choose **Search messages** to find text in saved prompts and replies. Enter opens the matching message, including earlier pages. The same search is available through `/sessions --text <query>` in both clients. Search runs locally and excludes tools, drafts and image messages. The terminal skips archived threads. Scans stop at 100 hits or 256 MiB and skip snapshots over 8 MiB. The filter also applies to keyboard navigation. **Esc** closes the menu first, then clears the search and filter.

- Drag the sidebar’s right edge to resize it. The window remembers the width while it is open.
- Choose **… → Preview** on another saved thread to read its last six visible excerpts without switching chats. Previews stay local and skip tool output, images and sessions over 8 MiB.
- Right-click a saved thread or click **…** to **Pin**, **Rename** or **Archive** it. **F2** renames the open thread or the highlighted search result. Clear the name and save to restore its automatic title. Pins stay above other threads.
- Archiving hides a thread from the regular desktop list and search. Choose **Archived** in the filter menu, select the thread and choose **Restore** to bring it back. Names, pins and archive state live in `~/.coolcode/desktop-threads.json`. The CLI can still resume the original conversation. Refresh the project list to see changes made in another window.
- **Drafts** stay in this window. Switch back to a saved chat to restore the text and selection. The pencil button or **Ctrl+N** starts a new thread. A dot on the pencil means it will resume your unsent draft. There is one unsent new-thread draft per project in this window.
- **Queued follow-ups** run in order after a successful reply. Stop or a failed turn pauses the queue. Click the queued count to pause follow-ups and review them while the current turn continues. Move any message up or down with its attachments, remove it, or choose **Edit** to move it into an empty composer. Closing the list keeps it paused. **Resume** continues in the new order after the current turn succeeds, or sends the first item immediately when idle. Check the model and permissions before resuming.
- **Load earlier messages** appears above the oldest visible message when more history is available. The initial page usually contains up to 75 messages. Earlier pages are included when you fork, even if you haven’t loaded them.
- **Fork from here** opens a new chat through that reply. Later messages and drafts stay in the original chat. To copy the entire conversation, open the active thread’s **…** menu in the sidebar and choose **Fork thread**, or type `/fork`. Choose **Open parent** in the fork’s menu to return to its source if it is in the active list. Forks never change files or rerun tools.
- The **Edit prompt** pencil opens a separate fork just before that prompt and puts the text in the composer. Revise it and press **Enter** to send. One-time images and slash commands cannot be replayed this way.
- Click **Copy code** to copy only a code block. A check mark confirms the copy.
- Consecutive tool calls share one line. The label shimmers while a tool runs, then shows a summary with any failures. Click the line to see individual calls. Click a finished call to read or copy its output. **Find** opens a matching result automatically. In **Activity**, each result opens independently of chat.
- In long chats, the ticks on the left show your reading position in the accent color. Longer ticks mark prompts. Hover to preview a prompt, click to jump, or drag through a long reply. Scroll anywhere in the chat pane with the wheel or trackpad. With the empty composer focused, **Page Up** and **Page Down** scroll the conversation. Zooming or resizing keeps the current passage in view. To return to the newest reply, click **Jump to latest**, the down arrow beside Commands in the composer.
- By default, closing the window discards unsent text, queued prompts and per-thread model choices. Enable **Settings → Chat → Recover drafts on this device** to save plain text, selections and follow-ups privately in ~/.coolcode/desktop-drafts.json, outside the transcript. Each project has a new-chat draft and one slot per saved chat. Recovered queues always wait for **Resume**. Attachments and approval decisions stay out of recovery. **Clear saved drafts** keeps the open copies in memory. Turning recovery off also clears saved copies.

## What persists

The [shared session code](../internal/app/session.go) saves messages, pinned files, additional roots and compaction history under `~/.coolcode/sessions/`. A resumed thread can access its saved directories. Check **Permissions** before sending a prompt. Commands run with your local account’s access. Stopping a turn leaves existing edits in place.

Each window keeps at most two agent processors, each with its own permissions. Switching back checks the saved revision. A conflicting update detected before saving leaves the other client's copy untouched. Use `/fork` to save the local version separately. There is no lock between processes, so avoid simultaneous edits to a single thread. Forks inherit the conversation, any migrated denials and project roots. They start with fresh approval state. In-memory grants, drafts and edit checkpoints do not survive a restart.

File discovery uses the [first glob page](glob-pages.md). Narrow the pattern for larger repositories. The UI supports tool-driven commands and test output. For an interactive shell, open **Terminal** in the right pane. See [Context and checks](context-and-checks.md) for compaction, recovery and verification limits.

The quiet sidebar, inline tool rows and adjacent diff draw on [T3 Code’s diff workflow](https://t3.codes/docs/diffs) and [Linear’s approach to visual hierarchy](https://linear.app/now/behind-the-latest-design-refresh). On narrow windows the sidebar collapses and inspectors occupy the conversation area.
