"""Minimal SMTP sink: accepts every message and writes it to OUTDIR/<n>.eml."""
import asyncio
import os
import sys

OUTDIR = sys.argv[1]
PORT = int(sys.argv[2])
os.makedirs(OUTDIR, exist_ok=True)
counter = 0


async def handle(reader, writer):
    global counter

    def send(line):
        writer.write((line + "\r\n").encode())

    send("220 sink ESMTP")
    await writer.drain()
    while True:
        line = await reader.readline()
        if not line:
            break
        cmd = line.decode(errors="replace").strip()
        up = cmd.upper()
        if up.startswith("EHLO"):
            send("250-sink")
            send("250 8BITMIME")
        elif up.startswith("HELO") or up.startswith("MAIL") or up.startswith("RCPT") or up.startswith("RSET") or up.startswith("NOOP"):
            send("250 OK")
        elif up == "DATA":
            send("354 go ahead")
            await writer.drain()
            data = []
            while True:
                l = await reader.readline()
                if l in (b".\r\n", b".\n", b""):
                    break
                data.append(l)
            counter += 1
            with open(os.path.join(OUTDIR, f"{counter}.eml"), "wb") as f:
                f.write(b"".join(data))
            send("250 queued")
        elif up == "QUIT":
            send("221 bye")
            await writer.drain()
            break
        else:
            send("502 not implemented")
        await writer.drain()
    writer.close()


async def main():
    server = await asyncio.start_server(handle, "127.0.0.1", PORT)
    async with server:
        await server.serve_forever()


asyncio.run(main())
