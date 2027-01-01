# 4. Run it locally

[Guide](README.md) · Previous — [Code map](03-structure.md) · Next — [Design decisions](05-decisions.md)

Pick one component to start with. The CLI is the shortest route through
the model and tool loop. Desktop and Android add their own interfaces.

| Component | What builds it | What runs it |
| --- | --- | --- |
| CLI and agent | Go, with versions pinned in [go.mod](../../go.mod) | Laptop terminal. Cobra parses commands and Bubble Tea runs the interactive interface. |
| Native desktop | A [second Go module](../../desktop/go.mod) with Gio and native graphics dependencies | A desktop session with a display. The module uses the local Go core. |
| Mobile host | Part of the CLI and desktop binaries | A running laptop process with one shared project |
| Android app | Kotlin, Jetpack Compose, Gradle and the Android SDK | Android 11 or newer. OkHttp provides HTTP and WebSocket connections. |
| Tools | Built-in Go implementations plus selected project tools | The laptop environment. A Go test needs Go, a JavaScript test needs the project's runtime. |

## Build the laptop components

Run these from the repository root. The Go toolchain can fetch dependencies
the first time. The tests below exercise the code without requiring a
paid model account.

```sh
go version
go build -o cool-code-dev .
./cool-code-dev --version
go test ./internal/mobile ./internal/agent ./internal/tools
```

To run only a connection test, use the following command. The Go test
creates a temporary host and client on loopback, pairs, reads updates,
checks a pending approval after reconnecting and revokes access.

```sh
go test -count=1 -run '^TestPairStreamReconnectRevoke$' ./internal/mobile
```

For the desktop, install the [platform dependencies](../desktop.md#build-on-linux)
first. Run the desktop tests separately because Go treats a nested module as
its own build. Open a trusted project in place of `.` when you start the GUI.

```sh
(cd desktop && go test ./... && go build -o ../cool-code-desktop-dev .)
./cool-code-desktop-dev .
```

## Build the phone app

Use JDK 21, Android SDK platform 37.0, build tools 37.0.0 and the repository's
Gradle wrapper. [The Android build file](../../android/app/build.gradle.kts)
pins the plugins and libraries. A debug build gets its own package name so
you can keep an installed release alongside it.

```sh
(cd android && ./gradlew :app:assembleDebug :app:assembleDebugAndroidTest)
```

The first task builds the app. The second builds a separate test package
that drives it. Neither task proves the phone can reach your laptop.
Follow [the device checks](../mobile.md#build-and-test) for that.

## Choose the right check

| Change | First check | Next check |
| --- | --- | --- |
| Prompt or permission handling | `go test ./internal/agent ./internal/tools` | Trace an allowed action and a rejected one in a disposable project |
| Model adapter | `go test ./internal/llm ./cmd` | Check one authorized connection with the configured provider |
| Terminal behavior | `go test ./internal/tui` | Start the interactive CLI and try the exact key sequence |
| Desktop interaction | `(cd desktop && go test ./...)` | Exercise the control in a real window |
| Pairing or reconnect | `go test -race ./internal/mobile` | Interrupt a device connection during a turn and check for a single reply |

A **fixture** is a local program that returns a predictable model response.
It makes timing and failure cases repeatable. A **live test** contacts the
configured provider and can spend credits. [Benchmarks](../benchmarks.md)
and [device checks](../benchmarks/mobile.md) describe which kind each run used.

## When a build succeeds but the app behaves differently

A file you built in this folder can differ from the one your shell starts.
Compare `command -v cool-code-dev` with `./cool-code-dev --version` and check which
desktop executable you launched. For Android, compare the application ID and
version on the phone with the build file. A passing emulator test tells you
about that virtual device. Test sleep and USB on the phone you intend to use.

## From a source change to an installed app

A Git commit records a source snapshot. Pushing it updates the remote branch.
[Continuous integration](../../.github/workflows/ci.yml) defines automated
checks for the project, including compilation of the Android debug app and
its test package. Building a test package does not run the tests on a phone.

A signed APK is the installable Android file. For an in-place update, check
the application ID, version code and signing certificate. An update preserves
app data. Uninstalling can remove saved pairings. A hash match checks whether
the file on the phone is the same file you built. Run the [USB check](../mobile.md#reproduce-a-broken-usb-connection)
to exercise the connection itself.

Publishing a [release](../../.github/workflows/release.yml) and installing
a local build are separate steps. Check the listed assets for the platform
and component you need. A CLI version and an Android version can differ.
