"""End-to-end Turnstile test on the phishing server (real Edge, Cloudflare test keys).

Usage:
  python turnstile_smoke.py pass <temp admin password> <out dir>   # secret 1x...AA (always passes)
  python turnstile_smoke.py fail <out dir>                         # secret 2x...AA (always fails)
The "pass" run writes state.json (API key, RIds) into <out dir> for the "fail" run.
"""
import base64
import io
import json
import os
import sys
import time
import zipfile

from playwright.sync_api import sync_playwright, Error as PWError

ADMIN = "https://127.0.0.1:3399"
PHISH = "http://127.0.0.1:8199"
SITE_KEY = "1x00000000000000000000AA"
MAILDIR = r"\\wsl.localhost\Ubuntu-24.04\tmp\gp-ts\mail"
ZIP_PW = "Tajne-123"
NEW_PW = "Ts-Smoke-2026-xyz"
MODE = sys.argv[1]
OUT = sys.argv[-1]
os.makedirs(OUT, exist_ok=True)
results = []


def check(name, ok, detail=""):
    results.append((name, bool(ok), detail))
    print(("PASS " if ok else "FAIL ") + name + (" | " + detail if detail else ""), flush=True)


def events(api, auth, cid, rid):
    res = api.get(f"{ADMIN}/api/campaigns/{cid}/results", headers=auth).json()
    return [e["message"] for e in res.get("timeline", []) if e.get("email") and
            any(r["id"] == rid and r["email"] == e["email"] for r in res["results"])]


def is_challenge(html):
    return 'class="cf-turnstile"' in html and SITE_KEY in html


def pass_challenge(page, url, wait_text):
    """Open url, let the Turnstile widget solve itself and wait for the real page."""
    page.goto(url)
    first = page.content()
    page.wait_for_function(f"document.body && document.body.innerText.includes({json.dumps(wait_text)})",
                           timeout=45000)
    return first


with sync_playwright() as p:
    browser = p.chromium.launch(channel="msedge")

    if MODE == "pass":
        temp_pw = sys.argv[2]
        admin = browser.new_context(ignore_https_errors=True)
        page = admin.new_page()
        page.goto(ADMIN + "/login")
        page.fill("input[name=username]", "admin")
        page.fill("input[name=password]", temp_pw)
        page.click("button[type=submit]")
        try:
            page.wait_for_url("**/reset_password**", timeout=15000)
        except PWError:
            page.screenshot(path=os.path.join(OUT, "login_fail.png"))
            raise SystemExit("login failed, url=" + page.url)
        pw = page.locator("input[type=password]")
        pw.nth(0).fill(NEW_PW)
        pw.nth(1).fill(NEW_PW)
        page.click("button[type=submit]")
        page.wait_for_url(lambda u: "reset_password" not in u, timeout=15000)
        page.goto(ADMIN + "/settings")
        api_key = page.evaluate("JSON.parse(document.getElementById('boot').textContent).apiKey")
        check("S1 logowanie do panelu, klucz API", bool(api_key))
        api = admin.request
        auth = {"Authorization": "Bearer " + api_key}

        buf = io.BytesIO()
        with zipfile.ZipFile(buf, "w", zipfile.ZIP_DEFLATED) as z:
            z.writestr("info.txt", "Czesc {{.FirstName}}, id {{.RId}}")
            z.writestr("logo.bin", b"\x00\x01binary")
        zip_b64 = base64.b64encode(buf.getvalue()).decode()

        def post(path, obj):
            r = api.post(ADMIN + path, headers=auth, data=json.dumps(obj))
            if r.status != 201:
                raise SystemExit(f"{path}: {r.status} {r.text()[:200]}")
            return r.json()

        post("/api/smtp/", {"name": "TS SMTP", "host": "127.0.0.1:1025", "from_address": "ts@example.com",
                            "interface_type": "SMTP", "ignore_cert_errors": True})
        post("/api/templates/", {"name": "TS Tpl", "subject": "Test {{.FirstName}}",
                                 "html": "<html><body>Kliknij <a href=\"{{.URL}}\">tutaj</a>{{.Tracker}}</body></html>",
                                 "attachments": [{"name": "dokument.zip", "type": "application/zip",
                                                  "content": zip_b64, "password": ZIP_PW}]})
        post("/api/pages/", {"name": "TS Page", "capture_credentials": True, "capture_passwords": False,
                             "html": "<html><body><h1>TS Landing</h1><form method=\"POST\" action=\"\">"
                                     "<input name=\"username\"><input name=\"password\" type=\"password\">"
                                     "<button id=\"go\" type=\"submit\">Go</button></form></body></html>"})
        post("/api/groups/", {"name": "TS Group", "targets": [
            {"first_name": "Jan", "last_name": "Testowy", "email": "jan.testowy@example.com"}]})
        camp = {"smtp": {"name": "TS SMTP"}, "template": {"name": "TS Tpl"}, "page": {"name": "TS Page"},
                "groups": [{"name": "TS Group"}], "url": PHISH}
        ca = post("/api/campaigns/", dict(camp, name="TS Link"))
        cb = post("/api/campaigns/", dict(camp, name="TS Hosted ZIP", host_attachment=True))
        rid_a, rid_b = ca["results"][0]["id"], cb["results"][0]["id"]
        check("S2 dwie kampanie mailowe utworzone (zwykla + hostowany ZIP)", rid_a and rid_b)

        # Mails delivered to the sink
        mails = []
        for _ in range(30):
            mails = [open(os.path.join(MAILDIR, f), "rb").read().decode(errors="replace")
                     for f in os.listdir(MAILDIR)] if os.path.isdir(MAILDIR) else []
            if len(mails) >= 2:
                break
            time.sleep(1)
        import email as _email
        decoded = ""
        for m in mails:
            msg = _email.message_from_string(m)
            decoded += "".join(str(k) + ": " + str(v) + "\n" for k, v in msg.items())
            for part in msg.walk():
                if part.get_content_type() == "text/html":
                    decoded += part.get_payload(decode=True).decode(errors="replace")
        check("S3 oba maile w odbiorniku, linki z keyname, bez X-Gophish",
              len(mails) >= 2 and f"keyname={rid_a}" in decoded and f"keyname={rid_b}" in decoded
              and "x-gophish" not in decoded.lower(), f"{len(mails)} maili")

        # T1-T3: requests without a browser session
        bare = p.request.new_context()
        r = bare.get(f"{PHISH}/?keyname={rid_a}")
        check("T1 bez ciasteczka: strona wyzwania Turnstile zamiast landingu",
              r.status == 200 and is_challenge(r.text()) and "TS Landing" not in r.text(), f"status {r.status}")
        check("T1b wyzwanie ma Cache-Control no-store", "no-store" in r.headers.get("cache-control", ""),
              r.headers.get("cache-control", ""))
        r = bare.get(f"{PHISH}/")
        check("T2 brak keyname -> 403", r.status == 403, f"status {r.status}")
        r = bare.get(f"{PHISH}/track?keyname={rid_a}")
        check("T3 /track zwolniony z Turnstile (piksel) -> 200 image", r.status == 200 and "image" in r.headers.get("content-type", ""),
              f"status {r.status} {r.headers.get('content-type')}")
        r = bare.post(f"{PHISH}/ts-verify", form={"keyname": rid_a})
        check("T4 /ts-verify bez tokenu -> 403", r.status == 403, f"status {r.status}")
        r = bare.get(f"{PHISH}/?keyname={rid_a}", headers={"Cookie": f"ts_v={rid_a}|{int(time.time())}|deadbeef"})
        check("T5 podrobione ciasteczko ts_v -> nadal wyzwanie", is_challenge(r.text()), f"status {r.status}")

        # T6-T9: real browser solves the challenge, siteverify goes to Cloudflare from Go
        victim = browser.new_context()
        vp = victim.new_page()
        first = pass_challenge(vp, f"{PHISH}/?keyname={rid_a}", "TS Landing")
        check("T6 Edge: wyzwanie -> automatyczne przejscie -> landing", is_challenge(first) and "TS Landing" in vp.content(), vp.url)
        vp.screenshot(path=os.path.join(OUT, "t6_landing.png"))
        ck = [c for c in victim.cookies() if c["name"] == "ts_v"]
        check("T7 ciasteczko ts_v: HttpOnly, SameSite=Lax, przypisane do RId",
              ck and ck[0]["httpOnly"] and ck[0]["sameSite"] == "Lax" and ck[0]["value"].startswith(rid_a + "|"),
              str({k: ck[0][k] for k in ("httpOnly", "sameSite")}) if ck else "brak")
        vp.fill("input[name=username]", "jan.testowy")
        vp.fill("input[type=password]", "nieistotne")  # name is stripped when capture_passwords=false
        with vp.expect_response(lambda r: r.request.method == "POST" and "keyname=" in r.url) as ri:
            vp.click("#go")
        check("T8 wyslanie formularza z landingu (sesja Turnstile) -> 200", ri.value.status == 200, f"status {ri.value.status}")
        r = victim.request.get(f"{PHISH}/?keyname={rid_b}")
        check("T9 ciasteczko jednego odbiorcy nie odblokowuje innego RId", is_challenge(r.text()), f"status {r.status}")
        time.sleep(2)
        ev = events(api, auth, ca["id"], rid_a)
        check("T10 zdarzenia: Email Opened, Clicked Link, Submitted Data",
              all(x in ev for x in ("Email Opened", "Clicked Link", "Submitted Data")), ", ".join(ev))

        # Z1-Z4: hosted ZIP behind Turnstile
        dl_ctx = browser.new_context(accept_downloads=True)
        dp = dl_ctx.new_page()
        with dp.expect_download(timeout=45000) as di:
            try:
                dp.goto(f"{PHISH}/?keyname={rid_b}")
            except PWError:
                pass  # navigation turns into a download
        d = di.value
        zpath = os.path.join(OUT, "pobrany.zip")
        d.save_as(zpath)
        check("Z1 hostowany ZIP pobrany po przejsciu Turnstile", d.suggested_filename == "dokument.zip",
              f"{d.suggested_filename} z {d.url.replace(PHISH, '')}")
        with zipfile.ZipFile(zpath) as z:
            infos = z.infolist()
            enc = all(i.flag_bits & 0x1 for i in infos)
            txt = z.read("info.txt", pwd=ZIP_PW.encode()).decode()
            binok = z.read("logo.bin", pwd=ZIP_PW.encode()) == b"\x00\x01binary"
        check("Z2 ZIP zaszyfrowany (ZipCrypto), wszystkie pliki", enc, f"{len(infos)} plikow")
        check("Z3 szablonowanie w ZIP per odbiorca (haslo dziala)", txt == f"Czesc Jan, id {rid_b}" and binok, txt)
        r = bare.get(f"{PHISH}/static/attachments/{cb['id']}/{rid_b}/dokument.zip")
        check("Z4 bezposredni URL ZIP-a bez ciasteczka -> wyzwanie, nie plik", is_challenge(r.text()),
              f"status {r.status} {r.headers.get('content-type')}")
        r = bare.get(f"{PHISH}/attachment?keyname={rid_b}")
        check("Z5 /attachment (sledzenie otwarcia) zwolniony z Turnstile", r.status in (200, 204), f"status {r.status}")
        time.sleep(2)
        ev = events(api, auth, cb["id"], rid_b)
        check("Z6 zdarzenia: Clicked Link, Clicked Attachment", "Clicked Link" in ev and "Clicked Attachment" in ev, ", ".join(ev))

        json.dump({"api_key": api_key, "rid_a": rid_a, "cid_a": ca["id"]}, open(os.path.join(OUT, "state.json"), "w"))

    else:  # fail: server restarted with the always-failing secret
        st = json.load(open(os.path.join(OUT, "state.json")))
        ctx = browser.new_context()
        pg = ctx.new_page()
        with pg.expect_response(lambda r: r.url.endswith("/ts-verify"), timeout=45000) as ri:
            pg.goto(f"{PHISH}/?keyname={st['rid_a']}")
        check("F1 siteverify odrzuca token -> /ts-verify 403", ri.value.status == 403, f"status {ri.value.status}")
        check("F2 brak ciasteczka ts_v po odrzuceniu", not [c for c in ctx.cookies() if c["name"] == "ts_v"])
        r = ctx.request.get(f"{PHISH}/?keyname={st['rid_a']}")
        check("F3 landing nadal niedostepny", is_challenge(r.text()) and "TS Landing" not in r.text(), f"status {r.status}")

    browser.close()

failed = [r for r in results if not r[1]]
print(f"\n{len(results) - len(failed)}/{len(results)} PASS")
sys.exit(1 if failed else 0)
