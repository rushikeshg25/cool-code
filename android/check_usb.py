"""Exercise background recovery on a debug device with a disposable host and provider."""
import asyncio
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

LOCAL = "127.0.0.1"


async def pump(reader, writer):
    try:
        while data := await reader.read(65536):
            writer.write(data)
            await writer.drain()
    except OSError:
        pass  # The test intentionally breaks both directions.
    finally:
        writer.close()


async def exercise(host, root, dev):
    package = "dev.coolcode.mobile" + (".dev" if dev else "") + ".debug"
    connections = set()
    requests = 0
    dropped = False
    interrupted = False

    async def fixture(reader, writer):
        nonlocal requests, dropped
        try:
            headers = await reader.readuntil(b"\r\n\r\n")
            if not headers.startswith(b"POST /v1/chat/completions "):
                writer.write(b'HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n{"data":[{"id":"fixture"}]}')
                return
            length = next(int(h.split(b":")[1]) for h in headers.lower().splitlines()
                          if h.startswith(b"content-length:"))
            await reader.readexactly(length)
            requests += 1
            writer.write(b"HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nConnection: close\r\n\r\n"
                         b'data: {"choices":[{"index":0,"delta":{"content":"Mobile test"}}]}\n\n')
            await writer.drain()
            await asyncio.sleep(0.6)
            dropped = True
            for connection in list(connections):
                connection.close()
            writer.write(b'data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}\n\n'
                         b'data: [DONE]\n\n')
        finally:
            writer.close()

    async def relay(reader, writer):
        nonlocal interrupted
        # Drop the first reconnect during TLS, before any HTTP request.
        if dropped and not interrupted:
            interrupted = True
            try:
                await asyncio.wait_for(reader.read(4096), 5)
            finally:
                writer.close()
            return
        upstream, out = await asyncio.open_connection(LOCAL, port)
        connections.update((out, writer))
        try:
            await asyncio.gather(pump(reader, out), pump(upstream, writer))
        finally:
            connections.difference_update((out, writer))

    provider = await asyncio.start_server(fixture, LOCAL, 0)
    base = f"http://{LOCAL}:{provider.sockets[0].getsockname()[1]}/v1"
    settings = root / ".coolcode"
    settings.mkdir(mode=0o700)
    (settings / ("settings-dev.json" if dev else "settings.json")).write_text(json.dumps({
        "llm": {"provider": "openai", "model": "fixture", "baseUrl": base, "allowInsecureHttp": True}
    }))
    project = root / "sample"
    project.mkdir()
    (project / "demo.go").write_text("package demo\n")
    env = {"HOME": str(root), "PATH": os.environ["PATH"], "COOLCODE_API_KEY": "local-test"}
    proc = await asyncio.create_subprocess_exec(
        host, "mobile", "--listen", LOCAL + ":0", cwd=project, env=env,
        stderr=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.DEVNULL)
    try:
        while line := await asyncio.wait_for(proc.stderr.readline(), 15):
            if line.startswith(b"cc1|127.0.0.1:"):
                break
        else:
            raise RuntimeError("Host did not issue a loopback invitation")
        port = int(line.split(b"|")[1].split(b":")[1])
        socket = f"localabstract:cool-code-{port}"
        proxy = await asyncio.start_server(relay, LOCAL, 0)
        async with provider, proxy:
            subprocess.run(["adb", "reverse", "--no-rebind", socket,
                            f"tcp:{proxy.sockets[0].getsockname()[1]}"], check=True)
            try:
                subprocess.run(["adb", "shell", "-T",
                                f"run-as {package} sh -c 'mkdir -p files && cat >files/test-invite'"],
                               input=line, check=True)
                run = await asyncio.create_subprocess_exec(
                    "adb", "shell", "am", "instrument", "-w", "-e", "background", "true",
                    "-e", "externalDrop", "true", package + ".test/dev.coolcode.mobile.DeviceCheck",
                    stdout=asyncio.subprocess.PIPE)
                try:
                    output, _ = await asyncio.wait_for(run.communicate(), 180)
                finally:
                    if run.returncode is None:
                        run.kill()
                        await run.wait()
                print(output.decode(errors="replace"))
                if run.returncode or b"result=PASS" not in output or not interrupted or requests != 1:
                    raise RuntimeError(f"Check failed. Interrupted handshake={interrupted}, requests={requests}")
                print("Recovered from the interrupted handshake with one provider request.")
            finally:
                subprocess.run(["adb", "reverse", "--remove", socket], check=True)
    finally:
        if proc.returncode is None:
            proc.terminate()
            await proc.wait()


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("Usage: python3 android/check_usb.py PATH_TO_COOL_CODE")
    gradle = Path(__file__).parent / "app" / "build.gradle.kts"
    with tempfile.TemporaryDirectory() as temp:
        asyncio.run(exercise(Path(sys.argv[1]).resolve(), Path(temp),
                             'applicationId = "dev.coolcode.mobile.dev"' in gradle.read_text()))
