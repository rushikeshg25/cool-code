# Android companion checks

Measured on 1 January 2027 with a Linux laptop (Core i7-1370P). These are
single device runs on a shared machine. They are useful for regression checks,
not estimates of internet latency or provider speed.

## Android 17 emulator

The debug APK was driven through the native UI on a disposable project over
ADB reverse. The test rejected an incorrect certificate, paired, verified
Keystore persistence, rejected invitation reuse, listed project files and
sent a prompt. It disconnected for 1.8 seconds and reopened the connection.
It then verified the assistant reply, staged diff, saved chat, activity,
model settings and revocation.

| Host | Pair through first snapshot | Send through first run update | Reconnect through recovered answer |
| --- | ---: | ---: | ---: |
| Main standalone service, scripted local provider | 3,256 ms | 1,067 ms | 156 ms |
| Dev desktop, live provider | 3,087 ms | 861 ms | 516 ms |

Pair time includes activity launch, the wrong-pin check and UI interaction.
The first update is a busy indication or reply. Recovery time excludes the
intentional disconnection and includes any remaining wait for model output.
The runs used different providers and cannot rank the branches. The release
APKs also installed and launched separately. See the [device test procedure](../mobile.md#build-and-test).

## Physical device

The 0.1.0 client intermittently timed out listing files on the Realme RMX3392
(Android 14) with TCP forwarding over USB. A separate echo probe on the
locked phone timed out opening four of eight TCP connections. The Android
abstract socket reached the same laptop listener on all eight attempts,
then on 32 more connections. This isolates a problem on the phone's TCP
route. It does not identify the operating system or driver responsible.

The 0.1.1 client uses [named USB forwarding](../mobile.md#usb-with-adb).
A second failure came from treating an interrupted TLS handshake as a
permanently rejected identity. The [regression test](../../android/check_usb.py)
drops the existing connection and interrupts the next handshake. Before
the reconnect fix, this produced “Pair again”. Both final runs recovered
automatically. Each local fixture received exactly one chat request.

| Locked phone, activity in background | Pair through first snapshot | First run update | From disconnect to recovered reply |
| --- | ---: | ---: | ---: |
| Main, local fixture | 2,025 ms | 183 ms | 3,063 ms |
| Dev, local fixture | 2,143 ms | 186 ms | 3,149 ms |

Recovery here includes reconnect delays and the failed handshake. The earlier
emulator table used a manual pause, so the recovery columns measure different
intervals. These are individual instrumented runs on a charging device.

- A separate dev desktop run over USB used a live provider. After an
  intentional 1.8 second pause, the completed reply appeared in 985 ms.
- Wi-Fi pairing, file access, chat, recovery and revocation passed on both
  branches. One locked Wi-Fi run waited for a screen wake during test launch.
  The final background test observes the activity launch without waiting for
  a frame on the locked display.
- Android 17 emulator monitoring posted a completion notification after
  the interrupted handshake. Notification permission was off for the
  Realme test packages, so this did not verify an alert on that phone.
- Both installed signed 0.1.1 APKs matched their build checksums and the
  previous signing certificates. Automated flows used debug APKs.
- A locked screen while charging does not simulate prolonged Android Doze.
  Camera scanning, biometric approvals, voice, extended idle and a Tailscale
  handoff remain separate device checks.

## Laptop event cost

Run from the Go module root.

```sh
GOMAXPROCS=5 go test -run '^$' -bench '^BenchmarkMobileIncremental$' -benchtime=1s -count=3 -benchmem ./internal/mobile
```

The benchmark keeps 80 previous 1 KiB replies and encodes a 512-byte
current reply after acknowledging the history. It measures snapshot and JSON
encoding before WebSocket and TLS overhead. The three runs took 12,811,
11,860 and 11,369 ns/op. The median was **11.86 µs** with 6 allocations
and 793 bytes of JSON per operation. The socket sends only a new suffix
when a sanitized prefix is unchanged. Reconnects send a bounded snapshot.
This microbenchmark does not measure battery use or end-to-end throughput.
