"""Two-factor authentication in the browser (Edge through Playwright).

Usage: python two_factor_smoke.py <temporary admin password> <screenshot dir>

Start the server with `ts_env.sh fresh ""` first. The codes are computed here, apart from the server's code.
"""
import base64
import hashlib
import hmac
import os
import struct
import sys
import time

from playwright.sync_api import expect, sync_playwright

ADMIN = "https://127.0.0.1:3399"
TEMP_PW, SHOTS = sys.argv[1:3]
PW = "Smoke-Test-2026-xyz"
os.makedirs(SHOTS, exist_ok=True)
results = []


def check(name, ok, detail=""):
    results.append(bool(ok))
    print(("PASS " if ok else "FAIL ") + name + (f" | {detail}" if detail and not ok else ""), flush=True)


def totp(secret, offset=0):
    key = base64.b32decode(secret + "=" * (-len(secret) % 8))
    mac = hmac.new(key, struct.pack(">Q", int(time.time() + offset) // 30), hashlib.sha1).digest()
    at = mac[-1] & 15
    return f"{(struct.unpack('>I', mac[at:at + 4])[0] & 0x7FFFFFFF) % 1000000:06d}"


with sync_playwright() as p:
    browser = p.chromium.launch(channel="msedge")

    def visitor():
        page = browser.new_context(ignore_https_errors=True, viewport={"width": 1400, "height": 900}, accept_downloads=True).new_page()
        page.set_default_timeout(8000)
        page.on("console", lambda m: errors.append(m.text) if m.type == "error" and "401" not in m.text and "400" not in m.text else None)
        page.on("pageerror", lambda e: errors.append(str(e)))
        return page

    def password(page, pw=PW, path="/login"):
        page.goto(ADMIN + path)
        page.fill("#username", "admin")
        page.fill("#password", pw)
        page.keyboard.press("Enter")

    errors = []
    page = visitor()
    dialog = page.get_by_role("dialog")
    password(page, TEMP_PW)
    page.fill("#password", PW)
    page.fill("#confirm", PW)
    page.click("button[type=submit]")
    page.wait_for_url(ADMIN + "/")

    page.goto(ADMIN + "/settings")
    page.get_by_role("button", name="Turn on", exact=True).click()
    dialog.get_by_label("Your password").fill("wrong")
    page.keyboard.press("Enter")
    expect(dialog.get_by_text("The password is not correct")).to_be_visible()
    dialog.get_by_label("Your password").fill(PW)
    page.keyboard.press("Enter")
    expect(dialog.locator("img.qr")).to_be_visible()
    check("T1 the QR code is drawn", dialog.locator("img.qr").evaluate("i => i.naturalWidth") >= 200)
    secret = dialog.locator(".copyable").inner_text().strip()
    page.screenshot(path=os.path.join(SHOTS, "2fa-1-scan.png"))
    dialog.get_by_label("Code the app shows").fill("000000")
    page.keyboard.press("Enter")
    expect(dialog.get_by_text("This code is not correct")).to_be_visible()
    dialog.get_by_label("Code the app shows").fill(totp(secret, -30))
    page.keyboard.press("Enter")
    expect(dialog.locator(".codes li")).to_have_count(10)
    codes = dialog.locator(".codes li").all_inner_texts()
    page.screenshot(path=os.path.join(SHOTS, "2fa-2-codes.png"))
    with page.expect_download() as d:
        dialog.get_by_role("button", name="Download").click()
    check("T2 the downloaded file has the codes", all(c in open(d.value.path(), encoding="utf-8").read() for c in codes))
    dialog.get_by_role("button", name="I saved the codes").click()
    expect(page.get_by_text("10 recovery codes left.")).to_be_visible()
    page.reload()
    expect(page.get_by_text("10 recovery codes left.")).to_be_visible()
    check("T3 it is on and this browser stays signed in", True)
    page.screenshot(path=os.path.join(SHOTS, "2fa-3-settings.png"), full_page=True)

    other = visitor()
    password(other, path="/login?next=/campaigns")
    expect(other.get_by_label("Code from your authenticator app")).to_be_visible()
    other.screenshot(path=os.path.join(SHOTS, "2fa-4-code.png"))
    other.goto(ADMIN + "/campaigns")
    check("T4 the password alone opens nothing", "/login" in other.url, other.url)
    password(other, path="/login?next=/campaigns")
    other.fill("#code", "000000")
    other.keyboard.press("Enter")
    expect(other.get_by_text("This code is not correct")).to_be_visible()
    now = totp(secret)
    other.fill("#code", now[:3] + " " + now[3:])
    other.keyboard.press("Enter")
    other.wait_for_url(ADMIN + "/campaigns")
    check("T5 the code opens the page that was asked for", True)

    third = visitor()
    password(third)
    third.fill("#code", codes[0].lower())
    third.keyboard.press("Enter")
    third.wait_for_url(ADMIN + "/")
    expect(third.get_by_text("Codes left: 9")).to_be_visible()
    check("T6 a recovery code signs in and says how many are left", True)

    third.goto(ADMIN + "/users")
    expect(third.locator("tr", has_text="admin").get_by_text("On", exact=True)).to_be_visible()
    check("T7 the list of users shows it", True)
    third.goto(ADMIN + "/settings")
    third.get_by_role("button", name="Turn off", exact=True).click()
    d = third.get_by_role("dialog")
    d.get_by_label("Your password").fill(PW)
    d.get_by_label("Code from the app").fill(codes[1])
    third.keyboard.press("Enter")
    expect(third.get_by_role("button", name="Turn on", exact=True)).to_be_visible()
    fourth = visitor()
    password(fourth)
    fourth.wait_for_url(ADMIN + "/")
    check("T8 after turning it off, the password is enough", True)
    third.set_viewport_size({"width": 390, "height": 800})
    third.goto(ADMIN + "/settings")
    third.wait_for_load_state("networkidle")
    check("T9 no sideways scrolling on a phone", third.evaluate("document.documentElement.scrollWidth <= innerWidth"))
    check("T10 no errors in the browser console", not errors, "\n".join(errors[:5]))
    browser.close()

print(f"\n{sum(results)}/{len(results)} passed")
sys.exit(0 if all(results) else 1)
