"""Stands in for Google in oauth_smoke.py. No request leaves the machine.

Usage: python3 oauth_fake.py <dir>

- 127.0.0.1:3128 is an HTTPS proxy that answers for oauth2.googleapis.com itself.
- 127.0.0.1:1587 is a mail server that only takes XOAUTH2 with the newest access token.
- 127.0.0.1:1993 is an IMAP server with an empty mailbox that only takes XOAUTH2 with one of the access tokens.

All use a certificate of a CA made here. Start gophish with SSL_CERT_FILE=<dir>/ca.pem HTTPS_PROXY=http://127.0.0.1:3128
"""
import asyncio
import base64
import json
import os
import re
import ssl
import subprocess
import sys
import urllib.parse

DIR = sys.argv[1]
os.makedirs(DIR, exist_ok=True)
os.chdir(DIR)


def openssl(*args, stdin=""):
    subprocess.run(["openssl", *args], check=True, capture_output=True, input=stdin.encode())


openssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2", "-subj", "/CN=smoke CA", "-keyout", "ca.key", "-out", "ca.pem")
openssl("req", "-newkey", "rsa:2048", "-nodes", "-subj", "/CN=localhost", "-keyout", "key.pem", "-out", "req.pem")
with open("ext", "w") as f:
    f.write("subjectAltName=DNS:localhost,DNS:oauth2.googleapis.com")
openssl("x509", "-req", "-in", "req.pem", "-CA", "ca.pem", "-CAkey", "ca.key", "-CAcreateserial", "-days", "2", "-extfile", "ext", "-out", "cert.pem")
tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
tls.load_cert_chain("cert.pem", "key.pem")
state = {"n": 0, "revoked": False}


def note(kind, what):
    with open("log", "a") as f:
        f.write(json.dumps([kind, what]) + "\n")


async def proxy(r, w):
    target = (await r.readuntil(b"\r\n\r\n")).split()[1].decode()
    note("connect", target)
    if target != "oauth2.googleapis.com:443":
        w.write(b"HTTP/1.1 403 Forbidden\r\n\r\n")
        w.close()
        return
    w.write(b"HTTP/1.1 200 OK\r\n\r\n")
    await w.drain()
    await w.start_tls(tls)
    head = (await r.readuntil(b"\r\n\r\n")).decode()
    size = next(int(line.split(":")[1]) for line in head.split("\r\n") if line.lower().startswith("content-length"))
    form = dict(urllib.parse.parse_qsl((await r.readexactly(size)).decode()))
    note("token", {k: v for k, v in form.items()})
    if form["grant_type"] == "refresh_token" and os.path.exists("revoked"):
        status, body = "400 Bad Request", {"error": "invalid_grant", "error_description": "Token has been expired or revoked."}
    else:
        state["n"] += 1
        claims = base64.urlsafe_b64encode(json.dumps({"email": form.get("code", "").removeprefix("4/") or "jan.testowy@gmail.com"}).encode()).decode().rstrip("=")
        # The first token expires at once, so that sending has to refresh it.
        status, body = "200 OK", {"access_token": f"access-{state['n']}", "expires_in": 30, "refresh_token": "refresh", "token_type": "Bearer", "scope": "https://mail.google.com/ openid email", "id_token": f"e30.{claims}.x"}
    data = json.dumps(body).encode()
    w.write(f"HTTP/1.1 {status}\r\nContent-Type: application/json\r\nContent-Length: {len(data)}\r\nConnection: close\r\n\r\n".encode() + data)
    await w.drain()
    w.close()


async def mail(r, w):
    secure = False

    async def say(line):
        w.write((line + "\r\n").encode())
        await w.drain()

    await say("220 fake")
    while line := (await r.readline()).decode(errors="replace").strip():
        up = line.upper()
        if up.startswith("EHLO"):
            await say("250-fake\r\n250 AUTH LOGIN PLAIN XOAUTH2" if secure else "250-fake\r\n250 STARTTLS")
        elif up == "STARTTLS":
            await say("220 go")
            await w.start_tls(tls)
            secure = True
        elif up.startswith("AUTH XOAUTH2 "):
            given = base64.b64decode(line.split()[2]).decode()
            note("auth", given)
            if given == f"user=jan.testowy@gmail.com\x01auth=Bearer access-{state['n']}\x01\x01":
                await say("235 2.7.0 Accepted")
            else:
                await say("334 " + base64.b64encode(b'{"status":"401"}').decode())
                await r.readline()
                await say("535 5.7.8 Username and Password not accepted")
        elif up.startswith("AUTH"):
            await say("534 5.7.9 Application-specific password required")
        elif up == "DATA":
            await say("354 go")
            data = (await r.readuntil(b"\r\n.\r\n")).decode(errors="replace")
            note("mail", data)
            await say("250 queued")
        elif up == "QUIT":
            await say("221 bye")
            break
        else:
            await say("250 ok")
    w.close()


async def imap(r, w):
    async def say(line):
        w.write((line + "\r\n").encode())
        await w.drain()

    await say("* OK [CAPABILITY IMAP4rev1 SASL-IR AUTH=XOAUTH2] fake")
    while line := (await r.readline()).decode(errors="replace").strip():
        tag, cmd = line.split(" ", 1)
        up = cmd.upper()
        if up == "CAPABILITY":
            await say("* CAPABILITY IMAP4rev1 SASL-IR AUTH=XOAUTH2")
        elif up.startswith("AUTHENTICATE XOAUTH2 "):
            given = base64.b64decode(cmd.split()[2]).decode()
            note("imap", given)
            m = re.fullmatch("user=zgloszenia@gmail.com\x01auth=Bearer access-([0-9]+)\x01\x01", given)
            if not m or int(m[1]) > state["n"]:
                await say("+ " + base64.b64encode(b'{"status":"400"}').decode())
                await r.readline()
                await say(tag + " NO [AUTHENTICATIONFAILED] Invalid credentials (Failure)")
                continue
        elif up.startswith(("LOGIN", "AUTHENTICATE")):
            await say(tag + " NO [ALERT] Application-specific password required (Failure)")
            continue
        elif up.startswith("SELECT"):
            await say("* 0 EXISTS\r\n* 0 RECENT\r\n* FLAGS (\\Seen \\Deleted)")
        elif up.startswith("UID SEARCH"):
            await say("* SEARCH")
        elif up == "LOGOUT":
            await say("* BYE")
        await say(tag + " OK done")
        if up == "LOGOUT":
            break
    w.close()


async def main():
    await asyncio.start_server(proxy, "127.0.0.1", 3128)
    await asyncio.start_server(mail, "127.0.0.1", 1587)
    await asyncio.start_server(imap, "127.0.0.1", 1993, ssl=tls)
    print("ready", flush=True)
    await asyncio.Event().wait()


asyncio.run(main())
