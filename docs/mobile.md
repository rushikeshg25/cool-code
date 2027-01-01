# Control Cool-Code from Android

Pair an Android 11 or newer phone with one or more projects on your laptop. The
laptop runs the model connection, commands and file operations. It must stay
awake and reachable. The phone stores an encrypted device token and keeps chat
content in memory. Provider configuration stays on the laptop.

Read [the illustrated walkthrough](project-guide/06-android.md) to see what
runs on each device. For a cable connection, go to [USB with ADB](#usb-with-adb).

## First connection

1. The [0.1.0 APK and Linux x86-64 host](https://github.com/rushikeshg25/cool-code/releases/tag/mobile-dev-v0.1.0)
   include the original client and a compatible laptop host. The new USB
   route and reconnect changes require Android app **0.1.1 or later**.
   Use an updated signed APK or [build the app](#build-and-test).
   Check downloaded files against `SHA256SUMS`. Install the APK, and extract the host
   archive into its own directory. The v2.14.2 desktop and CLI predate mobile
   sharing. On another laptop platform, build the host from this branch.
2. Configure a provider locally in Cool-Code. In a trusted project, run **one**
   of the commands below from a terminal. Replace the example with a private
   address assigned to the laptop. Use the full path to the new binary if it
   isn't on PATH.
3. On the phone, tap **Scan QR code** or paste the complete invitation beginning
   with `cc1|`. A code grants control over the shared project. Keep it private.
   Each code works once and expires after five minutes.
4. Send a prompt. Try asking the agent to read the README and summarize the
   project. Check **Activity** for tool calls and subagent reports. Use **Files**
   to view a file or a staged or unstaged diff.

```sh
# A standalone session. Keep the process alive while using the phone.
cool-code-dev mobile --listen 192.168.1.20:7443

# Or share an interactive terminal.
cool-code-dev --mobile 192.168.1.20:7443

# Or share the project in a desktop window. The terminal prints the invitation.
cool-code-desktop-dev --mobile 192.168.1.20:7443 .
```

To resume a saved project thread, add `--resume ID` to the standalone command
or select it in **Chats**. Start a second project on another port and tap
**Pair another project**. The dashboard shows each paired host and its active
session. Each host owns its own live thread. Avoid opening the same saved
thread for editing in two processes.

## Networks and access

- On Wi-Fi both devices need a route to the specified private address. On
  Tailscale, connect both devices to the same tailnet and use the laptop's
  Tailscale IP instead. Only allow the phone to reach the selected port.
  Do not forward the port to the internet.
- Pairing pins the laptop's ephemeral TLS certificate. The service rejects
  public and wildcard binds, unpaired requests and browser origins. Stop
  the host or close the shared window to revoke access. Changing desktop
  projects ends the share. Restart sharing to get a new invitation.
- **Model → Revoke on laptop** invalidates the token. **Forget on this phone**
  only removes the saved connection. If the phone is lost, stop the host.
  Stop the host and start again if an invitation was exposed.
- A phone can read allowed files, inspect saved conversations and send agent
  prompts. Treat it as a trusted controller. A workspace is not a command
  sandbox. Shell commands run with your laptop account's privileges. Review
  command and edit permissions locally before sharing. The app requires
  device authentication for one-time approvals. Truncated or redacted
  approvals need review on the laptop. The host accepts only the current
  prompt ID. The first decision wins.
- A disconnect leaves the agent running. A pending approval waits for input.
  On reconnect the app refreshes the active turn, current output and up to
  80 recent rows. Individual text fields are bounded to about 16 KiB.
  Actions are never automatically replayed. Check the conversation if the
  connection drops while submitting a message.

## USB with ADB

Use a data cable and a laptop you trust. Enable USB debugging on the phone
and accept the authorization for that laptop. Install Android platform tools.
Run the following from a trusted project on the laptop. With more than one
device connected, add `-s SERIAL` after `adb` in each command.

```sh
adb devices
adb reverse --no-rebind localabstract:cool-code-7443 tcp:7443
adb reverse --list
cool-code-dev mobile --listen 127.0.0.1:7443
```

Scan the invitation in the Android app. Keep the host running. For a desktop
session, use `cool-code-desktop-dev --mobile 127.0.0.1:7443 .` in place of the last
command. Use one host per port. If 7443 is busy, replace all three occurrences
of that port in the startup commands with the same free port.

This route bypasses unreliable TCP connections inside some Android phones.
The name always starts with `cool-code-`, including in development builds.
If a mapping already exists, inspect it before changing it. The older
`tcp:7443` phone mapping remains a fallback.

Stop the host when finished and remove only your own forwarding rule.

```sh
adb reverse --remove localabstract:cool-code-7443
```

## Daily use

**Chat** streams Markdown. Queue a follow-up during a run, or use **Interrupt**
to send a replacement prompt. **Stop** cancels the current run. Dictation uses
Android's installed speech recognizer. It can process audio online. Review
the resulting draft before sending.

**Model** offers the configured provider's models and supported reasoning
levels while idle. Fast appears when supported and can cost more. A phone
cannot change provider credentials or grant lasting permissions.

**Background alerts** starts an optional Android foreground service. Allow
notifications to see requests, failures and completions. Without monitoring,
leaving the app pauses its live connection. With monitoring enabled, the app
can recover the current state after a network change, a temporary handshake
failure or a return from deep idle. Android may restart the service if its
process is reclaimed. Disabling alerts stops the service.

Android can delay network access during [Doze](https://developer.android.com/training/monitoring-device-state/doze-standby).
Keep the laptop awake and reachable. If a request loses its confirmation,
inspect the chat before retrying. [Troubleshoot missing updates](project-guide/06-android.md#when-something-breaks).

## Build and test

Use Go as specified in [go.mod](../go.mod) and the [desktop build dependencies](desktop.md).
Build the CLI with `go build -o cool-code-dev .` and the desktop with
`(cd desktop && go build -o ../cool-code-desktop-dev .)`. Android requires JDK 21,
Android SDK platform 37.0 and build tools 37.0.0.

```sh
go test -race ./internal/mobile ./internal/tui ./cmd
(cd desktop && go test -race ./...)
cd android
./gradlew :app:assembleDebug :app:assembleDebugAndroidTest
```

### Reproduce a broken USB connection

Use a dedicated test device. Install the two debug packages from the same
branch. The command below runs from `android/` after the build above. Select
the test device with `ANDROID_SERIAL` if more than one is connected.

```sh
adb install -r app/build/outputs/apk/debug/app-debug.apk
adb install -r app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
python3 check_usb.py ../cool-code-dev
```

The [Python check](../android/check_usb.py) uses Python 3.9+ and ADB.
It starts the CLI with a temporary home, a sample file and a local model
fixture. It hides the activity, drops the live link during a reply and breaks
the first reconnect during the TLS handshake. A pass requires automatic
recovery, one user message, one provider request and successful revocation.
If notifications are enabled, the check also requires a completion alert.
The script removes its own ADB rule and temporary host when it exits.

### Exercise the foreground UI

The opt-in device check needs a disposable Git project with a staged
`demo.go` and a configured test provider. It sends one prompt asking for
“Mobile test”. Use a local fixture or account for provider charges. Start
a fresh host on loopback, redirect stderr to a private temporary file, and
set `INVITE_FILE` to its path. Use a dedicated device or emulator, and set
`ANDROID_SERIAL` if several are connected. From `android/`, run the following.

```sh
adb install -r app/build/outputs/apk/debug/app-debug.apk
adb install -r app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb reverse --no-rebind localabstract:cool-code-7443 tcp:7443
grep '^cc1|' "$INVITE_FILE" | adb shell -T "run-as dev.coolcode.mobile.dev.debug sh -c 'mkdir -p files; cat > files/test-invite'"
adb shell am instrument -w -e ui true dev.coolcode.mobile.dev.debug.test/dev.coolcode.mobile.DeviceCheck
adb reverse --remove localabstract:cool-code-7443
```

Expect `result=PASS`. Stop the host and delete the temporary invitation.
The device check rejects a wrong pin, pairs, checks encrypted persistence
and invite replay, lists files, sends a prompt, disconnects, recovers the reply,
inspects the staged diff and chats, and revokes the session. Leave off
`-e ui true` for transport-only testing. Use `-e background true` instead
to start monitoring and move the activity out of view. For a LAN test, omit
both reverse commands and pass `-e testAddress IP:PORT` with the exact private
address and port of the test host. Keep the full invitation out of arguments.

For a signed build, supply `COOL_MOBILE_KEYSTORE` and `COOL_MOBILE_PASSWORD`
from a private signing environment. The key alias is `mobile`. Run
`./gradlew :app:assembleRelease` and verify the APK with `apksigner verify`.
Never commit signing material. See the [mobile checks](benchmarks/mobile.md).
