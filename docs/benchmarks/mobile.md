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

On Android 14 over USB, both signed builds installed and their on-device
checksums matched. The locked phone rejected a bad pin, paired with the
standalone service and listed a file in an instrumented run with monitoring
enabled. Network requests timed out intermittently as the phone returned
to sleep. The end-to-end chat check did not pass on that device. Unlocked
interaction, biometric confirmation, camera scanning, speech recognition,
background alert delivery and Wi-Fi to Tailscale handoff still need manual
verification.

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
