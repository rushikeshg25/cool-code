# 6. Android from pairing to reconnect

[Guide](README.md) · [Setup commands](../mobile.md) · [Measured checks](../benchmarks/mobile.md)

You have one project on the laptop. You want to start a task at your desk,
walk away with your phone, check a diff and decide whether to run a command.
The laptop must stay on and connected. The phone is a remote control for
that laptop session.

## Step 1. Choose a route

An **address** identifies an endpoint. A **port** identifies the listening
program there. In `192.168.1.20:7443` the last number is the port. Replace the
example IP with the laptop's address on your trusted network.

| Route | What connects the devices | What to check |
| --- | --- | --- |
| Wi-Fi | Phone → laptop's private address | The phone can reach the laptop on the chosen port. Some guest networks isolate devices. |
| USB | Phone → named Android socket → ADB over the cable → laptop loopback | USB debugging is authorized for this laptop and the mapping uses the host port. |
| Tailscale | Phone → laptop's Tailscale address | Both devices are on the same private network and its access rules allow the connection. |

`127.0.0.1` means “this device”. On the phone it refers to the phone itself.
**ADB** is Android Debug Bridge. Its reverse mapping lets an app on the phone
reach a service on the laptop. Use the [USB commands](../mobile.md#usb-with-adb)
on the laptop.

The newer USB route uses a local socket named `cool-code-7443` on Android.
The phone opens it by name, avoiding the phone's TCP loopback connection.
ADB forwards the bytes to laptop TCP port 7443. The app still checks the
laptop certificate. If the named socket is unavailable, the app can use
the older TCP mapping. A cable alone does not create either mapping.

## Step 2. Pair once with the running host

```mermaid
sequenceDiagram
    participant P as Android
    participant H as Laptop host
    participant A as Agent
    H-->>P: You scan or paste a private invitation
    P->>H: Verify certificate and POST /pair
    H-->>P: Return a device credential
    P->>H: Open authenticated /live WebSocket
    H-->>P: Current chat snapshot
    P->>H: POST /action with session and turn IDs
    H->>A: Dispatch accepted request
    A-->>H: Progress, pending approval or result
    H-->>P: Live updates
    P->>H: Reopen /live after a dropped link
    H-->>P: Fresh snapshot of the same running session
```

The invitation contains a format version, address, certificate fingerprint
and one-use secret. It expires after five minutes. Treat the QR code and
the complete invitation as private. Anyone with access to a valid invitation
and the host network may be able to claim that one connection.

The **fingerprint** is a digest of the temporary laptop certificate. Checking
it answers “is this the host I paired with?” The **device credential** returned
by the laptop answers “is this phone allowed to use this session?” Android
encrypts that credential using a key held by Android Keystore. The provider's
API key stays on the laptop.

## Step 3. Send one message

There are two paths over the encrypted connection.

- `POST /action` carries a request such as send, stop, list files or show a
  diff. A response confirms the host handled that request. A successful send
  can be followed by a long-running model turn.
- `/live` is a WebSocket, a connection the host can use to send updates as
  they happen. The first message contains a snapshot. Subsequent messages
  can contain just the added rows and the new part of a streaming reply.

A **cursor** records how far the host has sent the transcript. If a reply
changes earlier text, the host replaces the stream instead of adding text
to the wrong prefix. After a disconnect it sends a fresh bounded snapshot
with up to 80 recent rows, current output and any outstanding question.

## Step 4. Review a command

The host owns the pending decision. Android shows the current request and
uses device authentication for one-time approvals. Truncated or redacted
requests need laptop review. If you approve a command on the laptop while
the phone still shows it, the old prompt ID has expired. Refresh the view
before acting again.

## How reconnect works

With **Background alerts** off, leaving the app pauses the live view.
With alerts on, Android runs a foreground service, a component that can
continue while the screen is hidden. Allow notifications so Android can
show completion, failure and approval alerts.

1. If a connection breaks, the app retries the live view after 1, 2, 4, 8,
   16 and then 32 seconds between attempts. A valid update resets the delay.
2. If the network comes back or Android leaves deep idle, monitoring refreshes
   the affected connections. USB does not depend on the default Wi-Fi route.
3. If the agent finishes while the app misses the busy update, a changed
   turn ID and the final status in the same chat can still trigger an alert.
4. A different certificate or rejected credential stops automatic retries.
   Verify that you are connecting to the right host before pairing again.

A foreground service cannot guarantee instant delivery. Android can suspend
network access during [Doze](https://developer.android.com/training/monitoring-device-state/doze-standby).
A manufacturer can also restrict background activity. If you explicitly
force-stop the app, reopen it to resume monitoring. A restarted host needs
a new invitation even if you resume the same saved chat.

## When something breaks

| Symptom | Check first | Next action |
| --- | --- | --- |
| Phone cannot see the laptop over USB | `adb devices` should show the intended phone as `device` | Accept the laptop authorization on the phone. Check the port with `adb reverse --list`. |
| Pairing works, then file requests hang | Look for a TCP-only reverse mapping | Use the named USB mapping with an updated app and a fresh host. |
| “Pair again” | Did you restart the laptop host or revoke the device? | Verify the project and scan a fresh invitation. Do not bypass the identity check. |
| “No confirmation” after sending | Was the message accepted before the link dropped? | Reconnect and check the transcript and project state before resending. |
| Live chat works but alerts are missing | Check Background alerts and Android's notification permission and channels | Allow agent updates and check app-specific battery restrictions. Reopen to resync. |
| The wrong files appear | Check the laptop folder and selected phone session | Stop the incorrect share. Start the host from the intended project. |

**End access** with **Model → Revoke on laptop** or stop the share on the laptop.
**Forget on this phone** removes the local credential. For USB, remove the
specific ADB mapping too. See [the transport source](../../android/app/src/main/java/dev/coolcode/mobile/Transport.kt)
and [host endpoints](../../internal/mobile/host.go) for the implementation.
