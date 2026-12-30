# Cool-Code Desktop

The optional [Gio](https://gioui.org/) client runs the Go agent in the same process as its window. Use it to explore a project, follow a turn, approve a command and review the resulting changes alongside the conversation. See [the laptop benchmarks](benchmarks.md) for the framework decision.

![A Cool-Code conversation beside the working tree diff after a Go test passed](desktop.png)

This capture uses a temporary project and a scripted local provider. The edit, Git diff and Go test ran on the host.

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

From a terminal, omit the path to use the current directory. When you launch from an app menu, enter the full path of a trusted project before the agent starts. Replace the example ID with a full session ID or its unique eight-character prefix. The [desktop module](../desktop/go.mod) depends on the local checkout. Ordinary CLI builds and tests work without Gio or a display server. Building the desktop produces a separate executable and leaves the installed CLI alone.

## First conversation

1. Open **Settings → Provider and model** or press **Ctrl+M**. Select a provider and enter a model ID. **Find models** queries only that provider using existing credentials. Filter the results and press Enter to fill in the ID. Choose **Apply model** to use it.
2. New threads start in **Agent**. Ask “Which test covers this file?” or request a change and its tests. Use **Plan** to investigate with read-only tools and get a proposal. To proceed, switch to Agent and ask it to implement the plan.
3. Check the permission label below the composer. It reflects the current command and edit defaults. For individual edit previews, open **Settings → Permissions**, enter `edit_file` and choose **Ask first**. A test approval can be limited to one invocation or the exact command, project root and timeout in this chat. The same command can execute different code after a file changes.
4. Choose **Changes** to inspect the working tree, staged diff or Git status. **Review** sends the selected diff to the configured model for a read-only review. **Files** previews allowed files. **Activity** shows tool results, tasks and token usage.

The desktop reads the CLI’s `~/.coolcode/settings.json`, `~/.coolcode/credentials.json`, permitted project preferences and inherited environment. It does not load a project’s `.env`. For a custom endpoint, supply credentials through the trusted environment settings described in [Providers](../README.md#providers). The window remembers the provider, model and reasoning effort you choose for each thread, even after switching between three or more chats. A fresh thread uses your configured defaults. Restoring a choice still uses the normal credential and endpoint checks. The provider may limit which effort levels a model supports.

## Settings and navigation

Open **Settings** with **Ctrl+,** or `/settings`. **This thread** groups provider, model, mode, reasoning effort and permissions. **Desktop** contains themes, keyboard shortcuts and zoom. Use the back arrow or Escape to return to the previous page. Escape from a model list returns to the form. Escape from a file preview returns to Files with the previous filter.

- **Provider and model** keeps the form open if setup fails. Leave the API key blank to reuse existing credentials. **Save key and apply** replaces the stored key for that provider across threads. For an active custom connection, manage credentials through its environment. Switching providers or leaving the form discards an unsaved key.
- **Permissions → Read only** blocks edits, commands and interactive browser actions. Toggle it with **Ctrl+Shift+A** and the **Read only** row, or use `/permissions read-only on` and `/permissions read-only off`. Plan stays read-only even when the setting is off. Switching modes preserves the setting and reasoning effort. Older `/ask` threads open in Agent with Read only enabled.
- **Permissions** shows the current defaults. Choose **Show rules and test approvals** to inspect overrides. Enter a tool name and choose **Ask first**, **Deny** or **Reset**. Changing a rule clears test approvals and automatic checks. **Clear test approvals** removes only the remembered test grants.
- **Commands** searches names and descriptions. Use the arrow keys and Enter to choose. With an unsent message, commands that need the composer open a separate **Run command** form. You can supply arguments or go back without losing the draft.
- **Open project** accepts an absolute path or a path relative to the current project. Press Enter to open a separate window. An invalid path stays in the form for correction.

## Subagents

Open **Subagents** from the toolbar or **Activity**. You can also use **Ctrl+Shift+J** or `/subagents`. Type a question such as “Where do we validate the project path?” and press **Run**. The task uses the thread’s model and permitted read-only tools. It starts with project context and your task. Include any details it needs from the chat.

- **Stop** beside a running task cancels that child. **Stop turn** cancels the parent request and its children.
- The parent can request parallel investigations with `spawn_agent`. Up to two run at once. Their reports return to the parent in request order. The page also shows subagent results from loaded history.
- Tasks started with **Run** stay separate from the chat. The window keeps up to 20 of these reports per cached thread. They disappear when the window closes or the processor is evicted.
- Subagents cannot edit files, execute shell commands, browse interactively or spawn children. They skip tools that require individual approval. In **Settings → Permissions**, use `spawn_agent` to ask before delegation or to deny it.

## Integrated browser

Open **Browser** from the toolbar or **Activity**, press **Ctrl+Shift+B**, or use `/browser`. In **Agent** with **Read only** off, enter a trusted HTTP or HTTPS URL and choose **Go**. The browser can reach local apps such as `http://localhost:3000`. Navigation and interactions follow the thread’s command approvals and `browser` rule. **End session** remains available after a mode or rule change.

The desktop and the agent share one isolated headless Chrome session per processor. The preview updates after actions. Use the lower refresh button to capture changes that happen later. The upper reload button reloads the website.

- Click inside **Page** to interact. To enter text, click a page field, select the keyboard icon, type into the desktop field and choose **Type**. **Enter** sends the Enter key to the page. The arrows scroll by one page.
- **Text** shows the last accessibility snapshot. **Console** and **Network** request diagnostics. Use a wider or taller window for all controls at high zoom.
- **Back** leaves the panel. **End session** closes the isolated browser. Closing the window or evicting the thread also closes its session. A stored conversation does not restore a live page.

Avoid entering secrets. The agent can inspect the same page, and browser text from agent tool calls can reach the provider and the saved conversation. The desktop keeps preview images local. Manual browsing does not create chat messages.

### Browser setup

Install Google Chrome and Node.js, then run `npm install -g @playwright/cli@0.1.23`. Restart the desktop with `playwright-cli` on your PATH. If the app menu uses a different PATH, launch from your configured terminal. Normal chat and subagents need no browser installation.

To check the driver from a source checkout, run the following commands.

```sh
COOLCODE_BROWSER_TEST=1 go test -count=1 ./internal/tools -run TestBrowserLive
(cd desktop && COOLCODE_BROWSER_TEST=1 go test -count=1 -run TestBrowserSharedLive)
```

Both checks use local test pages. The desktop check uses a scripted model and temporary credentials.

## Controls

Press **F1** or **Ctrl+/** to open the in-app shortcut guide. On macOS use **Cmd** in place of **Ctrl**, except for **Ctrl+Tab** and **Ctrl+Shift+Tab**. Zoom is per window, relative to the display scale. Click the percentage in the header to return to 100%.

| Action | Shortcut or command |
| --- | --- |
| Zoom in or out in 10% steps, from 70% to 200% | Ctrl++ or Ctrl+=, Ctrl+- |
| Reset zoom | Ctrl+0 |
| Show or hide the sidebar | Ctrl+B |
| Return to the composer | Ctrl+L |
| Send or queue a follow-up during a turn | Enter or Ctrl+Enter |
| Insert a newline | Shift+Enter |
| Decline a prompt, close search or a panel, or stop the turn | Esc |
| Stop the current turn directly | Ctrl+. |
| Find in loaded messages, files, preview, status or diff | Ctrl+F, then Enter or Shift+Enter for next or previous |
| Search saved threads by title or ID | Ctrl+K or `/sessions`, then ↑ / ↓ and Enter |
| Switch to a saved thread in list order | Ctrl+1 through Ctrl+9, including filtered results |
| Next or previous saved thread | Ctrl+Tab or Ctrl+Shift+Tab |
| Start a thread or fork the current one | Ctrl+N or `/fork` |
| Open another project in its own window | Ctrl+O |
| Choose mode | Ctrl+Shift+D, then ↑ / ↓ and Enter, or `/agent` and `/plan` |
| Open Settings | Ctrl+, or `/settings` |
| Provider and model | Ctrl+M, Ctrl+Shift+M, `/model` or `/connect` |
| Choose reasoning effort | Ctrl+Shift+E, then ↑ / ↓ and Enter, or `/effort high` |
| Open files or working changes | Ctrl+P or Ctrl+Shift+G |
| Inspect files and changes | `/files **/*.go`, `/file main.go`, `/diff staged`, `/review working` |
| Run or inspect subagents | Ctrl+Shift+J, `/subagents` or `/explore TASK` |
| Open the browser | Ctrl+Shift+B or `/browser URL` |
| View activity | Ctrl+Shift+U or `/tasks` |
| Manage context | `/context`, `/pin main.go`, `/unpin main.go`, `/add-dir PATH`, `/compact preview` |
| Manage permissions and inspect checks | Ctrl+Shift+A, `/permissions`, `/permissions clear-tests`, `/checks`, `/checkpoint` |
| Ask an aside or attach a project image | `/btw QUESTION`, `/image path.png QUESTION` |
| Browse available commands | Ctrl+Shift+P, `/help` or the plus button |
| Show keyboard shortcuts | F1, Ctrl+/, `/shortcuts` or the keyboard icon beside Commands |
| Preview or customize a theme | Ctrl+Shift+T, `/theme` or the palette icon beside Settings |
| Apply or save a theme in the picker | Ctrl+S |
| Switch between Dark and Light | Sun or moon icon beside Settings |

Find counts matching messages or lines. Load earlier messages to include them. With a file or diff open, Find searches that panel. Escape closes Find first.

During a turn, you can still zoom, check activity, find text and queue a message. Thread switching and configuration shortcuts are disabled until the turn finishes. A pending approval takes priority. Ctrl+Enter cannot grant permission. Escape declines the request and Ctrl+. stops the turn.

## Themes

Open **Themes** with **Ctrl+Shift+T** or **Cmd+Shift+T**. Select Dark, Light, Midnight, Forest, Plum or Sand to preview it. You can also use ↑ / ↓ and Enter. Choose **Apply** to keep the preview or **Cancel** to return to your previous colors.

Choose **Customize**, enter a name and set the background, sidebar, surface, text and accent colors. Use six-digit hex values such as `#151B25` or choose an accent swatch. The preview keeps the last readable colors if an entry is incomplete or the text contrast is too low. **Save theme** makes your theme active.

Use **Edit theme** to change a saved theme. A different name saves a copy. Deleting the active theme restores Dark. Both desktop builds share colors in `~/.coolcode/desktop-themes.json`. Other windows load changes when you reopen Themes. The CLI and provider settings are separate.

## Switching threads and stopping turns

- **Drafts** stay in this window. Switch back to a saved chat to restore the text and selection. **Resume draft** or **Ctrl+N** returns to a draft started before its first send. There is one unsent new-thread draft per window.
- **Follow-ups** entered during a reply run in order after it succeeds. Stop or a failed turn pauses the queue. Return to the same thread and select **Resume** to continue, **Remove** to discard the first queued prompt, or **Edit** to move it into an empty composer. Editing pauses the remaining prompts. Check the mode and model before resuming.
- **Load earlier messages** appears above the oldest visible message when more history is available. The initial page usually contains up to 75 messages. A fork includes the full saved conversation, including earlier pages.
- Closing the window discards unsent text, queued prompts and per-thread model choices. The desktop keeps these in memory and never adds pending prompts to the saved transcript.

## What persists

The [shared session code](../internal/app/session.go) saves messages, mode, the Read only setting, pinned files, additional roots and compaction history under `~/.coolcode/sessions/`. A resumed thread can reopen in **Agent** mode with access to its saved directories. Confirm the mode before sending a prompt. Commands run with your local account’s access. Stopping a turn leaves existing edits in place.

Each window keeps at most two agent processors, each with its own permissions. Switching back checks the saved revision. A conflicting update detected before saving leaves the other client's copy untouched. Use `/fork` to save the local version separately. There is no lock between processes, so avoid simultaneous edits to a single thread. Forks inherit the conversation, mode, Read only setting and project roots. They start with fresh approval state. In-memory grants, drafts and edit checkpoints do not survive a restart.

The desktop currently displays basic Markdown and fenced code. File discovery uses the [first glob page](glob-pages.md). Narrow the pattern for larger repositories. The UI supports tool-driven commands and test output. For an interactive shell, keep a terminal open alongside it. See [Context and checks](context-and-checks.md) for compaction, recovery and verification limits.

The quiet sidebar, inline tool rows and adjacent diff draw on [T3 Code’s diff workflow](https://t3.codes/docs/diffs) and [Linear’s approach to visual hierarchy](https://linear.app/now/behind-the-latest-design-refresh). On narrow windows the sidebar collapses and inspectors occupy the conversation area.
