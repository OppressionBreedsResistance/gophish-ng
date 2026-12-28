"""Connecting Gmail accounts, sending with one and watching the mailbox of another, in the browser (Edge through Playwright).

Usage: python oauth_smoke.py <temporary admin password> <screenshot dir> <dir of oauth_fake.py>

Start oauth_fake.py, then the server with `ts_env.sh fresh ""` and the variables oauth_fake.py names.
"""
import json
import os
import sys
import urllib.parse

from playwright.sync_api import expect, sync_playwright

ADMIN = "https://127.0.0.1:3399"
TEMP_PW, SHOTS, FAKE = sys.argv[1:4]
PW = "Smoke-Test-2026-xyz"
os.makedirs(SHOTS, exist_ok=True)
results = []


def check(name, ok, detail=""):
    results.append(bool(ok))
    print(("PASS " if ok else "FAIL ") + name + (f" | {detail}" if detail and not ok else ""), flush=True)


def log(kind):
    with open(os.path.join(FAKE, "log"), encoding="utf-8") as f:
        return [what for k, what in map(json.loads, f) if k == kind]


with sync_playwright() as p:
    browser = p.chromium.launch(channel="msedge")
    page = browser.new_context(ignore_https_errors=True, viewport={"width": 1400, "height": 900}).new_page()
    page.set_default_timeout(8000)
    errors, asked = [], []
    page.on("console", lambda m: errors.append(m.text) if m.type == "error" and "500" not in m.text else None)
    page.on("pageerror", lambda e: errors.append(str(e)))

    def google(route):
        """The page of Google: a click on Allow leads back, as a navigation from another site."""
        q = dict(urllib.parse.parse_qsl(urllib.parse.urlsplit(route.request.url).query))
        asked.append(q)
        back = q["redirect_uri"] + "?" + urllib.parse.urlencode({"state": q["state"], "code": "4/" + q["login_hint"], "scope": q["scope"]})
        no = q["redirect_uri"] + "?" + urllib.parse.urlencode({"state": q["state"], "error": "access_denied"})
        route.fulfill(content_type="text/html", body=f'<h1>Google</h1><a href="{back.replace("&", "&amp;")}">Allow</a> <a href="{no.replace("&", "&amp;")}">Deny</a>')

    page.route("https://accounts.google.com/**", google)
    page.goto(ADMIN + "/login")
    page.fill("#username", "admin")
    page.fill("#password", TEMP_PW)
    page.keyboard.press("Enter")
    page.fill("#password", PW)
    page.fill("#confirm", PW)
    page.click("button[type=submit]")
    page.wait_for_url(ADMIN + "/")

    page.goto(ADMIN + "/sending_profiles/new")
    page.get_by_label("Profile name").fill("Gmail test")
    page.get_by_label("Sent from").fill("jan.testowy@gmail.com")
    page.get_by_label("Mail server").fill("smtp.gmail.com:587")
    expect(page.get_by_text("Gmail doesn't accept the password")).to_be_visible()
    page.get_by_label("Mail server").fill("")
    page.get_by_label("Sign in with").select_option("google")
    check("O1 choosing Google fills in the server and the account", page.get_by_label("Mail server").input_value() == "smtp.gmail.com:587" and page.get_by_label("Account", exact=True).input_value() == "jan.testowy@gmail.com")
    check("O2 the redirect address is shown", page.get_by_text(ADMIN + "/oauth/callback").count() == 1)
    page.screenshot(path=os.path.join(SHOTS, "oauth-1-form.png"), full_page=True)
    page.get_by_label("Mail server").fill("localhost:1587")
    page.get_by_label("Client ID").fill("client-1.apps.googleusercontent.com")
    page.get_by_label("Client secret").fill("GOCSPX-secret")
    check("O3 no test email before connecting", page.get_by_role("button", name="Send a test email").is_disabled())
    page.get_by_role("button", name="Save and connect to Google").click()
    page.get_by_role("link", name="Deny").click()
    page.wait_for_url(ADMIN + "/sending_profiles/*")
    expect(page.get_by_text("did not allow it: access_denied")).to_be_visible()
    expect(page.get_by_text("Not connected yet")).to_be_visible()
    check("O4 refusing keeps the profile and says why", page.get_by_label("Profile name").input_value() == "Gmail test")
    page.goto(ADMIN + "/sending_profiles")
    expect(page.get_by_text("Not connected")).to_be_visible()
    page.get_by_role("link", name="Gmail test", exact=True).click()

    page.get_by_role("button", name="Save and connect to Google").click()
    page.get_by_role("link", name="Allow").click()
    expect(page.get_by_text("Connected to jan.testowy@gmail.com. Send a test email")).to_be_visible()
    expect(page.get_by_text("Connected to jan.testowy@gmail.com.", exact=True)).to_be_visible()
    q = asked[-1]
    check("O5 asks for lasting access to send, for the right account", q["access_type"] == "offline" and "https://mail.google.com/" in q["scope"] and q["login_hint"] == "jan.testowy@gmail.com" and q["code_challenge_method"] == "S256", str(q))
    check("O6 the code went to Google with the secret", log("token")[0].get("code") == "4/jan.testowy@gmail.com" and log("token")[0].get("client_secret") == "GOCSPX-secret")
    page.screenshot(path=os.path.join(SHOTS, "oauth-2-connected.png"), full_page=True)

    def send_test():
        page.get_by_role("button", name="Send a test email").click()
        page.get_by_role("dialog").get_by_label("Email address").fill("odbiorca@example.com")
        page.get_by_role("dialog").get_by_role("button", name="Send test").click()

    send_test()
    expect(page.get_by_text("Test email sent to odbiorca@example.com")).to_be_visible()
    check("O7 the email is delivered with a refreshed token", len(log("mail")) == 1 and "odbiorca@example.com" in log("mail")[0] and log("auth") == ["user=jan.testowy@gmail.com\x01auth=Bearer access-2\x01\x01"], str(log("auth")))

    open(os.path.join(FAKE, "revoked"), "w").close()
    send_test()
    expect(page.get_by_role("dialog").get_by_text("not connected")).to_be_visible()
    check("O8 after access was withdrawn, it says to connect again", len(log("mail")) == 1)
    page.reload()
    expect(page.get_by_text("Not connected yet")).to_be_visible()
    page.set_viewport_size({"width": 390, "height": 800})
    check("O9 no sideways scrolling on a phone", page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
    page.set_viewport_size({"width": 1400, "height": 900})

    os.remove(os.path.join(FAKE, "revoked"))
    page.goto(ADMIN + "/settings")
    page.get_by_role("tab", name="Reported emails").click()
    page.get_by_label("Watch this mailbox").check()
    page.get_by_label("Sign in with").select_option("google")
    check("R1 choosing Google fills in the server", page.get_by_label("Mail server (IMAP)").input_value() == "imap.gmail.com" and page.get_by_label("Use TLS").count() == 0)
    page.get_by_label("Mail server (IMAP)").fill("localhost")
    page.get_by_label("Port").fill("1993")
    page.get_by_label("Account", exact=True).fill("zgloszenia@gmail.com")
    page.get_by_label("Client ID").fill(" client-1.apps.googleusercontent.com")
    page.get_by_label("Client secret").fill("GOCSPX-secret")
    check("R2 no test before connecting", page.get_by_role("button", name="Test the connection").is_disabled())
    page.screenshot(path=os.path.join(SHOTS, "oauth-3-mailbox.png"), full_page=True)
    page.get_by_role("button", name="Save and connect to Google").click()
    page.get_by_role("link", name="Allow").click()
    expect(page.get_by_text("Connected to zgloszenia@gmail.com. Test the connection")).to_be_visible()
    expect(page.get_by_text("Connected to zgloszenia@gmail.com.", exact=True)).to_be_visible()
    check("R3 it comes back to the mailbox, which stays switched on", page.get_by_label("Watch this mailbox").is_checked() and page.get_by_label("Port").input_value() == "1993")
    page.get_by_role("button", name="Test the connection").click()
    expect(page.get_by_text("Signed in to localhost.")).to_be_visible()
    check("R4 signed in with a token", log("imap")[0].startswith("user=zgloszenia@gmail.com\x01auth=Bearer access-"), str(log("imap")))
    page.screenshot(path=os.path.join(SHOTS, "oauth-4-mailbox-connected.png"), full_page=True)
    page.get_by_label("Folder").fill("INBOX")
    page.get_by_role("button", name="Save", exact=True).click()
    expect(page.get_by_text("Settings saved")).to_be_visible()
    expect(page.get_by_text("Connected to zgloszenia@gmail.com.", exact=True)).to_be_visible()
    before = len(log("imap"))
    for _ in range(30):
        if len(log("imap")) > before:
            break
        page.wait_for_timeout(1000)
    check("R5 gophish watches the mailbox on its own", len(log("imap")) > before)
    open(os.path.join(FAKE, "revoked"), "w").close()
    page.get_by_role("button", name="Test the connection").click()
    expect(page.get_by_text("The mailbox is not connected")).to_be_visible()
    page.reload()
    expect(page.get_by_text("Not connected yet")).to_be_visible()
    check("R6 after access was withdrawn, it says to connect again", True)
    page.set_viewport_size({"width": 390, "height": 800})
    check("R7 no sideways scrolling on a phone", page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
    check("O10 only Google was contacted", set(log("connect")) == {"oauth2.googleapis.com:443"}, str(set(log("connect"))))
    check("O11 no errors in the browser console", not errors, "\n".join(errors[:5]))
    browser.close()

print(f"\n{sum(results)}/{len(results)} passed")
sys.exit(0 if all(results) else 1)
