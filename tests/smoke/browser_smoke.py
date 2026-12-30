"""Browser smoke test of the admin panel (Edge through Playwright).

Usage: python browser_smoke.py <temporary admin password> <screenshot dir> <mail dir of sink.py>

Start the server with `ts_env.sh fresh` first. The admin panel is on 127.0.0.1:3399, never 3333: on the
Windows host 3333 is usually the SSH tunnel to a real panel, which would take the test's requests instead.
"""
import email
import email.policy
import glob
import os
import re
import sys
import time
import traceback

from playwright.sync_api import expect, sync_playwright

ADMIN = os.environ.get("ADMIN", "https://127.0.0.1:3399")
PHISH = "http://127.0.0.1:8199"
TEMP_PW, SHOTS, MAIL = sys.argv[1:4]
PW, PW2 = "Smoke-Test-2026-xyz", "Smoke-Test-2026-abc"
LONG = "katarzyna.wisniewska-kowalczyk.dzial-zamowien-publicznych@departament-informatyzacji.ministerstwo.example.com"
results = []


def check(name, ok, detail=""):
    results.append(bool(ok))
    print(("PASS " if ok else "FAIL ") + name + (f" | {detail}" if detail and not ok else ""), flush=True)


def mails():
    out = []
    for f in sorted(glob.glob(os.path.join(MAIL, "*.eml")), key=lambda p: int(re.sub(r"\D", "", os.path.basename(p)))):
        with open(f, "rb") as fh:
            out.append(email.message_from_binary_file(fh, policy=email.policy.default))
    return out


def wait_for(cond, seconds=15):
    end = time.time() + seconds
    while time.time() < end:
        if cond():
            return True
        time.sleep(0.3)
    return False


def link_for(address, subject):
    for m in reversed(mails()):
        if address in m["To"] and subject in m["Subject"]:
            return re.search(r'href="([^"]*keyname=[^"]+)"', m.get_body(("html",)).get_content()).group(1).replace("&amp;", "&")
    return None


with sync_playwright() as p:
    browser = p.chromium.launch(channel="msedge")
    context = browser.new_context(ignore_https_errors=True, viewport={"width": 1400, "height": 900}, accept_downloads=True)
    context.set_default_timeout(8000)
    page = context.new_page()
    errors = []
    page.on("console", lambda m: errors.append(f"{page.url}: {m.text}") if m.type == "error" and "about:srcdoc" not in m.text else None)  # previews block scripts on purpose
    page.on("pageerror", lambda e: errors.append(f"{page.url}: {e}"))
    asked, asked_on_save = [], []  # where the browser asked whether to leave the page
    page.on("dialog", lambda d: (asked.append(page.url), d.accept()))

    def shot(name, full=True):
        page.screenshot(path=os.path.join(SHOTS, name + ".png"), full_page=full)

    def go(path):
        page.goto(ADMIN + path)
        page.wait_for_selector("h1")
        page.wait_for_load_state("networkidle")

    def button(name, scope=None):
        return (scope or page).get_by_role("button", name=name, exact=True)

    def saved(path):
        page.wait_for_url(ADMIN + path)
        page.wait_for_selector(".toast")
        asked_on_save.extend(asked)
        asked.clear()

    def code(text):
        page.locator(".cm-content").click()
        page.keyboard.press("Control+a")
        page.locator(".cm-content").evaluate("(el, t) => { const d = new DataTransfer(); d.setData('text/plain', t); el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: d, bubbles: true, cancelable: true })); }", text)

    dialog = page.get_by_role("dialog")

    def new_read_code(scope):
        """Goes through the dialog that shows the code once."""
        d = scope.get_by_role("dialog")
        button("Create", d).click()
        text = d.locator(".copyable").inner_text().strip()
        if not button("Use this code", d).is_disabled():
            raise AssertionError("the code can be used without saving it")
        d.get_by_label("I have saved the code").check()
        button("Use this code", d).click()
        scope.wait_for_selector("dialog", state="detached")
        return text

    def exported(name):
        with page.expect_download() as d:
            name()
        with open(d.value.path(), encoding="utf-8-sig") as fh:
            return fh.read()

    try:
        # A. Signing in
        page.goto(ADMIN + "/login")
        shot("01-login")
        page.fill("#username", "admin")
        page.fill("#password", "wrong")
        page.click("button[type=submit]")
        check("A1 wrong password is refused", "Invalid" in page.locator(".notice").inner_text())
        page.fill("#username", "admin")
        page.fill("#password", TEMP_PW)
        page.click("button[type=submit]")
        page.wait_for_url("**/reset_password**")
        page.fill("#password", PW)
        page.wait_for_selector("#strength:not([hidden])")
        page.fill("#confirm", PW)
        shot("02-reset")
        page.click("button[type=submit]")
        page.wait_for_url(ADMIN + "/")
        page.wait_for_load_state("networkidle")
        check("A2 dashboard after setting the password", page.locator("h1").inner_text() == "Dashboard")
        shot("03-dashboard-legacy")
        errors[:] = [e for e in errors if "401" not in e]

        # B. Old data
        go("/campaigns")
        shot("04-campaigns-legacy")
        for tab in ("#", "#completed"):
            page.goto(ADMIN + "/campaigns" + tab)
            page.reload()
            page.wait_for_load_state("networkidle")
            if page.locator("tbody a").count():
                break
        page.locator("tbody a").first.click()
        page.get_by_role("tab", name="Configuration").click()
        check("B1 an old campaign says that no snapshot exists", page.get_by_text("before gophish-ng started recording").count() == 1)
        shot("05-config-legacy")

        # C. Recipients
        go("/groups/new")
        button("Import or paste").click()
        csv = ("Imię;Nazwisko;Email;Stanowisko;Telefon\r\n"
               f"Katarzyna;Wiśniewska;{LONG};Główna księgowa;+48500100200\r\n"
               "Łukasz;Żółć;lukasz@example.com;Informatyk;+48500100201\r\n"
               "Anna;Nowak;anna@example.com;Kadry;+48500100202\r\n"
               "Anna;Nowak;ANNA@example.com;Kadry;+48500100202\r\n"
               "Jan;Zły;jan.zly@;Kadry;\r\n"
               "Ewa;Literówka;ewa@gmial.com;Kadry;+48500100203\r\n").encode("cp1250")
        page.locator('dialog input[type=file]').set_input_files({"name": "lista.csv", "mimeType": "text/csv", "buffer": csv})
        page.wait_for_selector("dialog table")
        text = dialog.inner_text()
        check("C1 import lists the duplicate, the bad address and the typo", "1 duplicate" in text and "jan.zly@" in text and "gmail.com" in text, text)
        check("C2 Polish letters from Excel survive", "Wiśniewska" in text and "Główna księgowa" in text, text)
        shot("06-import", False)
        dialog.get_by_role("button", name=re.compile("^Add 4")).click()
        page.get_by_label("Group name").fill("Test people")
        button("Use ewa@gmail.com").click()
        fits = page.locator("input[type=email]").evaluate_all("els => els.every(e => e.scrollWidth <= e.clientWidth + 1)")
        check("C3 the whole long address is visible", fits and page.locator("input[type=email]").first.input_value() == LONG)
        shot("07-group")
        button("Save group").click()
        saved("/groups")
        page.get_by_role("link", name="Test people", exact=True).click()
        page.wait_for_selector("input[type=email]")
        page.get_by_label("Position, row 2").fill("Administrator")
        button("Save group").click()
        saved("/groups")
        page.get_by_role("link", name="Test people", exact=True).click()
        page.wait_for_selector("input[type=email]")
        check("C4 editing in the row is saved", page.locator('input[aria-label^="Position"]').evaluate_all("e => e.map(x => x.value)").count("Administrator") == 1)
        check("C5 the group has 4 people", page.locator("input[type=email]").count() == 4)
        button("Add a person").click()
        page.keyboard.type("nowa@example.com")
        check("C6 a new row can be typed into at once", page.locator("input[type=email]").last.input_value() == "nowa@example.com")
        button("Delete row 1").click()
        check("C7 a row is removed", page.locator("input[type=email]").count() == 4)
        button("Undo").click()
        check("C8 removing a row can be undone", page.locator("input[type=email]").first.input_value() == LONG and page.locator("input[type=email]").count() == 5)
        page.locator("input[type=email]").last.fill("zle@")
        button("Save group").click()
        expect(page.locator(".has-error input[type=email]")).to_be_focused()
        check("C9 saving with an error leads to the bad address", page.locator(".has-error input[type=email]").input_value() == "zle@")
        go("/groups/new")
        check("C10 leaving with unsaved changes asks first", len(asked) == 1, str(asked))
        asked.clear()
        page.get_by_label("Group name").fill("Other client")
        for address in ("ktos@gmial.com", LONG):
            button("Add a person").click()
            page.keyboard.type(address)
        button("Save group").click()
        saved("/groups")

        # D. Template, page and profile
        go("/templates/new")
        page.get_by_label("Template name").fill("Smoke mail")
        page.get_by_label("Visible sender").fill("Dział IT <it@example.com>")
        page.get_by_label("Subject").fill("Aktualizacja konta {{.FirstName}}")
        html = ('<html><body><p>Dzień dobry {{.FirstName}},</p><table><tr><td>Stanowisko</td></tr>'
                '{{if .Position}}<tr><td>{{.Position}}</td></tr>{{end}}</table><p><a href="{{.URL}}">Zaloguj się</a></p></body></html>')
        code(html)
        frame = page.frame_locator("iframe").first
        expect(frame.locator("body")).to_contain_text("Zaloguj się")
        check("D1 the preview fills in the variables", "{{" not in frame.locator("body").inner_text())
        shot("08-template")
        button("Save template").click()
        saved("/templates")
        tpl = [t for t in page.evaluate("async () => (await fetch('/api/templates/', { headers: { Authorization: 'Bearer ' + JSON.parse(document.getElementById('boot').textContent).apiKey } })).json()") if t["name"] == "Smoke mail"][0]
        check("D2 the HTML is saved as written, plus the tracking image", tpl["html"] == html.replace("</body>", "{{.Tracker}}</body>"), tpl["html"])

        # Typing in the preview, and a template the preview must refuse to edit
        go("/templates/new")
        page.get_by_label("Template name").fill("Edited in preview")
        code('<html><head></head><body><p>Witaj {{.FirstName}}</p><p><a href="{{.URL}}">Dalej</a></p></body></html>')
        page.wait_for_timeout(300)
        button("Edit text here").click()
        inner = page.frame_locator("iframe").first
        inner.locator("p").first.click()
        page.keyboard.press("End")
        page.keyboard.type(", masz nowe pismo")
        source = page.locator(".cm-content")
        expect(source).to_contain_text("Witaj {{.FirstName}}, masz nowe pismo")
        check("D3 typing in the preview updates the code", 'href="{{.URL}}"' in source.inner_text(), source.inner_text())
        source.click()
        page.keyboard.press("Control+Home")
        page.keyboard.type("<!-- kod -->")
        inner.locator("p").first.click()
        page.keyboard.press("End")
        page.keyboard.type("!")
        expect(source).to_contain_text("pismo!")
        check("D4 both sides can be used in turns", source.inner_text().count("masz nowe pismo") == 1, source.inner_text())
        code(html)
        check("D5 a condition inside a table can't be broken in the preview", wait_for(lambda: page.get_by_text("conditions inside a table").count() == 1, 5))
        button("Back to preview").click()
        code("<p>{{.URL}}</p>")
        button("Import an email").click()
        dialog.get_by_label("Email source").fill("Subject: Z importu\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>Tekst z importu</p>")
        dialog.get_by_role("button", name="Import", exact=True).click()
        expect(source).to_contain_text("Tekst z importu")
        check("D6 importing replaces the code and the subject", page.get_by_label("Subject").input_value() == "Z importu")
        button("Save template").click()
        saved("/templates")

        for name, body in (("Smoke page", "Logowanie"), ("Second page", "Druga strona")):
            go("/landing_pages/new")
            page.get_by_label("Page name").fill(name)
            code(f'<html><body><h1>{body}</h1><script>document.title="x"</script><form method="POST"><input name="login"><input name="haslo" type="password"><button type="submit">OK</button></form></body></html>')
            page.get_by_label("Save what people submit").check()
            if name == "Smoke page":
                page.get_by_label("Save passwords too").click()
                button("Create", dialog).click()
                dialog.locator(".copyable").wait_for()
                shot("09a-read-code", False)
                page.keyboard.press("Escape")
                page.wait_for_selector("dialog", state="detached")
                check("D6b a code that wasn't saved is not used", not page.get_by_label("Save passwords too").is_checked())
                page.get_by_label("Save passwords too").click()
                read_code = new_read_code(page)
                check("D7 saving passwords starts with a read code", page.get_by_label("Save passwords too").is_checked() and re.fullmatch(r"([A-Z2-7]{4}-){6}[A-Z2-7]{4}", read_code), read_code)
                shot("09-page")
            button("Save page").click()
            saved("/landing_pages")

        go("/sending_profiles/new")
        page.get_by_label("Profile name").fill("Smoke profile")
        page.get_by_label("Sent from").fill("noreply@example.com")
        page.get_by_label("Mail server").fill("127.0.0.1:1025")
        page.get_by_label("Ignore certificate errors").check()
        shot("10-profile")
        button("Save profile").click()
        saved("/sending_profiles")

        # E. The campaign wizard
        go("/campaigns/new")
        page.get_by_label("Campaign name").fill("Smoke campaign")
        shot("11-wizard-basics")
        button("Next: Message").click()
        page.get_by_label("Email template").select_option("Smoke mail")
        page.get_by_label("Sending profile").select_option("Smoke profile")
        page.get_by_label("Link address (URL)").fill(PHISH + "/portal")
        page.get_by_label("Landing page").select_option("Smoke page")
        page.get_by_role("tab", name="Email").click()
        expect(page.frame_locator("iframe").first.locator("body")).to_contain_text("Zaloguj się")
        shot("12-wizard-message")
        before = len(mails())
        button("Send a test email").click()
        dialog.get_by_label("Email").first.fill("me@example.com")
        shot("13-test-email", False)
        dialog.get_by_role("button", name=re.compile("^Send")).click()
        check("E1 the test email arrives", wait_for(lambda: len(mails()) == before + 1))
        page.wait_for_selector("dialog", state="detached")
        button("Next: Recipients").click()
        page.get_by_label("Test people").check()
        expect(page.locator("h2", has_text="4 recipients")).to_be_visible()
        shot("14-wizard-recipients")
        button("Next: Sending").click()
        shot("15-wizard-sending")
        button("Next: Check and launch").click()
        page.wait_for_load_state("networkidle")
        text = page.locator("main").inner_text()
        missing = [w for w in ("Smoke campaign", "Smoke mail", "Smoke page", "Smoke profile", "127.0.0.1:1025", "noreply@example.com", PHISH + "/portal", "Test people") if w not in text]
        check("E2 the check step shows the whole configuration", not missing, str(missing))
        shot("16-wizard-check")
        go("/campaigns/new")
        check("E2b a new campaign starts empty and offers the unfinished one", page.get_by_label("Campaign name").input_value() == "" and page.locator(".rows", has_text="Smoke campaign").count() == 1)
        shot("16b-unfinished")
        page.get_by_role("link", name="Continue").click()
        page.wait_for_load_state("networkidle")
        page.reload()
        page.wait_for_load_state("networkidle")
        check("E3 a reload keeps the draft", page.get_by_label("Campaign name").input_value() == "Smoke campaign")
        page.get_by_role("button", name=re.compile("Check and launch$")).last.click()
        before = len(mails())
        button("Launch campaign").click()
        text = dialog.inner_text()
        check("E3b the last question names the group, the sender and the open warnings", all(w in text for w in ("Test people", "it@example.com", "still open")), text)
        shot("16c-launch", False)
        dialog.get_by_role("button", name="Launch to 4 people").click()
        page.wait_for_url(re.compile(r"/campaigns/\d+$"))
        campaign = page.url
        check("E4 all 4 emails are sent", wait_for(lambda: len(mails()) == before + 4), str(len(mails()) - before))

        # F. A recipient opens the link and signs in
        link = link_for(LONG, "Katarzyna")
        victim = browser.new_context().new_page()
        victim.goto(link)
        check("F1 the landing page opens", victim.locator("h1").inner_text() == "Logowanie")
        victim.fill("input[name=login]", "kasia")
        victim.fill("input[name=password]", "tajne, ąę")
        victim.click("button")
        page.goto(campaign)
        page.wait_for_selector("tbody tr")
        row = page.locator("tbody tr", has_text=LONG)
        check("F2 the result is recorded", "Submitted" in row.inner_text(), row.inner_text())
        row.get_by_role("button", name="Show details").click()
        check("F3a passwords are hidden at first", "tajne" not in page.locator(".events").inner_text() and "kasia" in page.locator(".events").inner_text())
        button("Show passwords").click()
        dialog.get_by_label("Read code").fill("AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA")
        button("Read", dialog).click()
        expect(dialog).to_contain_text("doesn't match")
        errors[:] = [e for e in errors if "status of 400" not in e]
        shot("17a-read", False)
        dialog.get_by_label("Read code").fill(read_code.lower())
        button("Read", dialog).click()
        page.wait_for_selector("dialog", state="detached")
        text = page.locator(".events").inner_text()
        check("F3 details show the submitted data", "kasia" in text and "tajne" in text and "keyname" not in text, text)
        shot("17-results")
        button("Export events").click()
        shot("17b-export", False)
        text = exported(lambda: button("Export", dialog).click())
        check("F3b the export leaves passwords out", "tajne" not in text and "(hidden)" in text and "kasia" in text and "sealed" not in text, text[-600:])
        button("Export events").click()
        dialog.get_by_label("Include passwords").check()
        text = exported(lambda: button("Export", dialog).click())
        check("F3c the export has them on request, without asking for the code again", "tajne, ąę" in text and "sealed" not in text, text[-600:])
        button("Replay submitted data").click()
        dialog.get_by_label("Address").fill(PHISH + "/echo")
        with context.expect_page() as opened:
            button("Open and submit", dialog).click()
        opened.value.close()
        # A second read code, for another submission
        go("/settings")
        button("Create a new read code").click()
        dialog.get_by_label("Your password").fill(PW)
        second_code = new_read_code(page)
        victim.goto(link)
        victim.fill("input[name=password]", "drugie")
        victim.click("button")
        page.goto(campaign)
        page.wait_for_selector("tbody tr")
        stored = page.evaluate("""async () => (await fetch('/api' + location.pathname + '/results', {headers: {Authorization: 'Bearer ' + JSON.parse(document.getElementById('boot').textContent).apiKey}})).text()""")
        check("F3d the server only has them encrypted", "tajne" not in stored and "drugie" not in stored and stored.count("sealed") == 2, stored[-800:])
        button("Export events").click()
        dialog.get_by_label("Include passwords").check()
        check("F3e a reload forgets the code", button("Export", dialog).is_disabled())
        dialog.get_by_label("Read code").fill(second_code)
        button("Export", dialog).click()
        expect(dialog).to_contain_text("1 submission was saved with another read code")
        shot("17c-export-other", False)
        dialog.get_by_label("Read code").fill(read_code)
        text = exported(lambda: button("Export", dialog).click())
        check("F3f several read codes work together", "tajne, ąę" in text and "drugie" in text and "(hidden)" not in text, text[-600:])
        button("Mark lukasz@example.com as reported").click()
        dialog.get_by_role("button", name="Mark as reported").click()
        page.wait_for_selector("dialog", state="detached")
        expect(page.locator("tbody tr", has_text="lukasz@example.com")).to_contain_text("Yes")
        with page.expect_download() as d:
            button("Export results").click()
        with open(d.value.path(), encoding="utf-8-sig") as fh:
            check("F4 the results export has everyone", fh.read().count("@") >= 4)
        page.get_by_role("button", name="Submitted data", exact=True).click()
        with page.expect_download() as d:
            button("Export these 1").click()
        with open(d.value.path(), encoding="utf-8-sig") as fh:
            text = fh.read()
        check("F5 a narrowed list exports only what it shows", LONG in text and "lukasz@" not in text, text)
        page.reload()
        page.wait_for_selector("tbody tr")
        check("F6 the filter survives a reload", page.locator("tbody tr").count() == 1)
        page.get_by_label("Show", exact=True).select_option("")
        button("Complete").click()
        page.keyboard.press("Escape")
        page.wait_for_selector("dialog", state="detached")
        check("F7 closing a dialog returns the focus", button("Complete").evaluate("e => e === document.activeElement"))

        # G. Configuration and changes while running
        page.get_by_role("tab", name="Configuration").click()
        check("G1 the configuration tab shows the launch version", page.get_by_role("button", name=re.compile("^Launched")).count() == 1)
        shot("18-configuration")
        page.get_by_role("tab", name="Edit").click()
        page.get_by_label("Landing page").wait_for()
        page.get_by_label("Landing page").select_option("Second page")
        shot("19-edit")
        page.get_by_role("tab", name="Results").click()
        page.get_by_role("tab", name=re.compile("^Edit")).click()
        check("G1b looking at another tab keeps unsaved changes", page.get_by_label("Landing page").input_value() == "Second page")
        button("Save changes").click()
        dialog.get_by_role("button", name="Save changes").click()
        page.get_by_role("button", name=re.compile("^Edited")).click()
        text = page.locator(".changes").inner_text()
        check("G2 the history shows what changed", "Smoke page" in text and "Second page" in text, text)
        shot("20-history")
        victim.goto(link)
        check("G3 a link already sent opens the new page", victim.locator("h1").inner_text() == "Druga strona")

        # Adding a group to a running campaign sends emails, so it has to ask.
        page.get_by_role("tab", name="Edit").click()
        page.get_by_label("Other client").check()
        before = len(mails())
        button("Save and send to 1 person").click()
        text = dialog.inner_text()
        check("G4 adding people asks first and warns about the typo", all(w in text for w in ("Other client", "like a typo", "it@example.com")), text)
        shot("20b-add-people", False)
        dialog.get_by_role("button", name="Cancel").click()
        check("G5 cancelling sends nothing", len(mails()) == before)
        button("Undo changes").click()
        t_id = tpl["id"]
        go(f"/templates/{t_id}")
        page.locator(".notice", has_text="Used by 1 active campaign").wait_for()
        shot("20c-template-in-use")
        check("G6 a template in use says so", page.locator(".notice").get_by_role("link", name="Smoke campaign").count() == 1)
        button("Save as a copy").click()
        saved("/templates")
        expect(page.get_by_role("link", name="Copy of Smoke mail", exact=True)).to_be_visible()
        check("G7 it can be saved as a copy", True)
        go(campaign.replace(ADMIN, ""))

        # H. Complete and resume
        button("Complete").click()
        dialog.get_by_role("button", name="Complete campaign").click()
        button("Resume").wait_for()
        check("H1 links stop working after completing", victim.goto(link).status == 404)
        before = len(mails())
        button("Resume").click()
        dialog.wait_for()
        shot("21-resume", False)
        dialog.get_by_role("button", name=re.compile("^Resume")).click()
        button("Complete").wait_for()
        check("H2 links work again after resuming", victim.goto(link).status == 200)
        time.sleep(1)
        check("H3 resuming doesn't send anything by itself", len(mails()) == before)

        # I. Edit a scheduled campaign, stop it before sending, resume with the rest
        go("/campaigns/new?copy=" + campaign.rsplit("/", 1)[1])
        check("I1 copying fills in the wizard", page.get_by_label("Campaign name").input_value() == "Copy of Smoke campaign")
        button("Next: Message").click()
        button("Next: Recipients").click()
        button("Next: Sending").click()
        page.get_by_text("Start later").click()
        button("Next: Check and launch").click()
        button("Launch campaign").click()
        before = len(mails())
        dialog.get_by_role("button", name="Launch to 4 people").click()
        page.wait_for_url(re.compile(r"/campaigns/\d+$"))
        page.goto(page.url + "#edit")
        page.reload()
        page.get_by_label("Link address (URL)").fill(PHISH + "/nowy")
        shot("22-edit-scheduled")
        button("Save changes").click()
        page.wait_for_selector(".toast")
        button("Complete").click()
        dialog.get_by_role("button", name="Complete campaign").click()
        button("Resume").wait_for()
        check("I2 a scheduled campaign sends nothing when completed early", len(mails()) == before)
        button("Resume").click()
        dialog.get_by_role("button", name="Resume", exact=True).click()
        button("Complete").wait_for()
        go(page.url.replace(ADMIN, "").split("#")[0])
        check("I2b the results tell who was left out", page.locator("tbody", has_text="Not sent, not queued").count() == 1)
        page.get_by_role("tab", name="Edit").click()
        page.get_by_label(re.compile("^Send to the 4 people left out")).check()
        shot("22b-left-out")
        button("Save and send to 4 people").click()
        dialog.get_by_role("button", name="Save and send to 4 people").click()
        page.wait_for_selector("dialog", state="detached")
        page.get_by_role("tab", name="Edit").click()
        check("I2c they are queued from the Edit tab", page.locator(".numbers", has_text="4Waiting").count() == 1 or "left out" not in page.locator("main").inner_text())
        button("Complete").click()
        dialog.get_by_role("button", name="Complete campaign").click()
        button("Resume").wait_for()
        button("Resume").click()
        dialog.get_by_label(re.compile("^Send to the 4 people")).check()
        check("I2 the dialog says when sending starts", dialog.get_by_text("sending starts on").count() == 1)
        dialog.get_by_role("button", name=re.compile("^Resume and send 4")).click()
        button("Complete").wait_for()
        check("I3 a resumed campaign keeps its schedule", "Scheduled" in page.locator(".head").inner_text(), page.locator(".head").inner_text())
        page.get_by_role("tab", name="Edit").click()
        page.get_by_label("Start of sending").fill(time.strftime("%Y-%m-%dT%H:%M"))
        button("Save changes").click()
        page.get_by_role("button", name=re.compile("^Edited")).first.wait_for()

        # J. SMS
        go("/campaigns/new")
        page.get_by_text("gophish creates the tracked links").click()
        page.get_by_label("Campaign name").fill("Smoke SMS")
        button("Next: Message").click()
        page.get_by_label("Link address (URL)").fill(PHISH + "/s?a=1")
        page.get_by_label("Landing page").select_option("Smoke page")
        button("Next: Recipients").click()
        page.get_by_label("Test people").check()
        button("Next: Sending").click()
        button("Next: Check and launch").click()
        shot("23-sms-check")
        button("Launch campaign").click()
        dialog.get_by_role("button", name="Launch campaign").click()
        page.wait_for_url(re.compile(r"/campaigns/\d+$"))
        page.wait_for_selector("tbody tr")
        shot("24-sms-results")
        with page.expect_download() as d:
            button("Export SMS list").click()
        with open(d.value.path(), encoding="utf-8-sig") as fh:
            text = fh.read()
        m = re.search(r"http[^,\s\"]+", text)
        check("J1 the exported link keeps its parameters", m and "/s?a=1&keyname=" in m.group(0), text[:300])
        check("J2 the exported link works", m and victim.goto(m.group(0)).status == 200)

        go("/campaigns")
        cells = page.locator("tbody tr", has_text="Smoke SMS").locator("td").all_inner_texts()
        check("J3 the list doesn't claim that text messages were sent", cells[5:7] == ["–", "–"], str(cells))

        # K. Settings, users, webhooks
        go("/settings")
        page.get_by_label("Current password").fill(PW)
        page.get_by_label("New password", exact=True).fill(PW2)
        page.get_by_label("New password again").fill(PW2)
        shot("25-settings")
        button("Change password").click()
        check("K1 the password is changed", "Password changed" in page.locator(".toast").first.inner_text())
        page.get_by_role("tab", name="Reported emails").click()
        page.wait_for_load_state("networkidle")
        shot("26-imap")
        go("/users")
        button("New user").click()
        dialog.get_by_label("Username").fill("zwykly")
        dialog.get_by_label("Password", exact=True).fill(PW)
        dialog.get_by_label("Password again").fill(PW)
        dialog.get_by_label("Ask for a new password at the next sign-in").uncheck()
        shot("27-user", False)
        button("Save user", dialog).click()
        page.get_by_role("button", name="zwykly", exact=True).wait_for()
        go("/webhooks")
        button("New webhook").first.click()
        dialog.get_by_label("Name").fill("Hook")
        dialog.get_by_label("Address").fill("http://127.0.0.1:9/")
        button("Save webhook", dialog).click()
        page.get_by_role("cell", name="Hook", exact=True).wait_for()
        shot("28-webhooks")
        check("K2 users and webhooks can be added", True)

        # L. Plain user, dark theme and narrow screen
        other = browser.new_context(ignore_https_errors=True).new_page()
        other.goto(ADMIN + "/login")
        other.fill("#username", "zwykly")
        other.fill("#password", PW)
        other.click("button[type=submit]")
        other.wait_for_url(ADMIN + "/")
        other.wait_for_selector("nav a")
        check("L1 a plain user doesn't see the admin pages", other.get_by_role("link", name="Users").count() == 0 and other.get_by_role("link", name="Webhooks").count() == 0)
        check("L2 a plain user can't open them", other.goto(ADMIN + "/users").status == 403)

        # N. Fields of a landing page, and parallel tabs
        api = """async ([method, path, body]) => (await fetch('/api' + path, {method, body: body && JSON.stringify(body),
            headers: {Authorization: 'Bearer ' + JSON.parse(document.getElementById('boot').textContent).apiKey}})).json()"""
        html = '<html><body><form><input name="login"><input type="password" name="pw"></form></body></html>'
        other.goto(ADMIN + "/")
        made = other.evaluate(api, ["POST", "/pages/", {"name": "Fields", "html": html}])
        other.goto(f"{ADMIN}/landing_pages/{made['id']}")
        other.get_by_label("Save what people submit").check()
        other.get_by_label("Save passwords too").click()
        button("Create", other.get_by_role("dialog")).click()
        other.get_by_label("I have saved the code").check()
        button("Use this code", other).click()
        check("N1 fields kept aside are not reported as nameless", other.get_by_text("no name, so what people type").count() == 0)
        button("Save page", other).click()
        other.wait_for_url(ADMIN + "/landing_pages")
        saved = other.evaluate(api, ["GET", f"/pages/{made['id']}", None])["html"]
        check("N2 turning the capture on brings the fields back", ' name="login"' in saved and ' name="password"' in saved and 'method="post"' in saved, saved)
        bare = other.evaluate(api, ["POST", "/pages/", {"name": "Bare", "html": "<form><input></form>", "capture_credentials": True}])
        other.goto(f"{ADMIN}/landing_pages/{bare['id']}")
        expect(other.get_by_text("no name, so what people type")).to_be_visible()
        check("N3 a field without a name is pointed out", True)

        other.goto(ADMIN + "/groups/new")
        other.get_by_label("Group name").fill("Unsaved")
        button("Add a person", other).click()
        other.get_by_label("Email address, row 1").fill("ola@example.com")
        tab = other.context.new_page()
        tab.goto(ADMIN + "/settings")
        tab.get_by_label("Current password").fill(PW)
        tab.get_by_label("New password", exact=True).fill(PW2)
        tab.get_by_label("New password again").fill(PW2)
        button("Change password", tab).click()
        tab.get_by_text("Password changed").wait_for()
        button("Save group", other).click()
        other.wait_for_url(ADMIN + "/groups")
        expect(other.get_by_role("link", name="Unsaved", exact=True)).to_be_visible()
        check("N4 another tab can still save after the password was changed", True)

        page.evaluate("localStorage.setItem('gophish.theme', 'dark'); localStorage.setItem('gophish.use_map', 'true')")
        page.goto(campaign)
        page.wait_for_selector("tbody tr")
        page.wait_for_load_state("networkidle")
        shot("29-results-dark")
        go("/")
        shot("30-dashboard-dark")
        page.get_by_role("link", name="Campaigns", exact=True).click()
        page.set_viewport_size({"width": 390, "height": 800})
        for name, path in (("31-narrow-campaign", campaign.replace(ADMIN, "")), ("32-narrow-dashboard", "/"), ("33-narrow-wizard", "/campaigns/new")):
            go(path)
            wide = page.evaluate("document.documentElement.scrollWidth - innerWidth")
            check(f"L3 {name} doesn't scroll sideways", wide <= 0, f"{wide}px")
            shot(name)
        # The worker picks up queued emails once a minute.
        ok = wait_for(lambda: len(mails()) == before + 4, 65)
        check("I4 starting it now sends the remaining 4", ok, str(len(mails()) - before))
        check("I5 they use the edited address", ok and "/nowy" in link_for("lukasz@example.com", "Aktualizacja"))

        # O. Remove personal data
        page.evaluate("localStorage.removeItem('gophish.theme'); localStorage.removeItem('gophish.use_map')")
        page.set_viewport_size({"width": 1400, "height": 900})
        page.goto(campaign)
        page.wait_for_selector("tbody tr")
        check("O1 a running campaign doesn't offer to remove the data", button("Remove personal data").count() == 0)
        numbers = page.locator(".funnel").inner_text()
        button("Complete").click()
        dialog.get_by_role("button", name="Complete campaign").click()
        button("Remove personal data").click()
        dialog.get_by_label(re.compile("^Delete the group “Test people”")).check()
        check("O1b the dialog finds every group with people of the campaign", dialog.get_by_label(re.compile("^Delete the group")).count() >= 2, dialog.inner_text())
        shot("34-remove-data", False)
        button("Remove personal data", dialog).click()
        page.get_by_text("was removed on").wait_for()
        shot("35-data-removed")
        check("O2 the numbers stay", page.locator(".funnel").inner_text() == numbers, page.locator(".funnel").inner_text())
        stored = page.evaluate("""async () => (await fetch('/api' + location.pathname + '/results', {headers: {Authorization: 'Bearer ' + JSON.parse(document.getElementById('boot').textContent).apiKey}})).text()""")
        check("O3 the people are gone", "@" not in stored and "kasia" not in stored and "sealed" not in stored and "127.0.0.1" not in stored, stored[-800:])
        check("O3b no timeline is left", '"timeline"' not in stored and page.get_by_text("When it happened").count() == 0)
        check("O4 there is nothing left to resume, edit or export", not any(button(n).count() for n in ("Resume", "Remove personal data", "Export results", "Export events")) and page.get_by_role("tab", name="Edit").count() == 0 and page.locator("tbody tr").count() == 0)
        page.goto(campaign + "#edit")
        page.reload()
        page.get_by_text("was removed on").wait_for()
        go("/groups")
        check("O5 only the chosen group is deleted", page.get_by_role("link", name="Test people", exact=True).count() == 0 and page.get_by_role("link", name="Other client", exact=True).count() == 1)

        # P. Themes
        theme = page.get_by_label("Theme", exact=True)
        check("P1 the themes are listed by name", theme.locator("option").all_inner_texts() == ["System", "Light", "Dark", "Red"], str(theme.locator("option").all_inner_texts()))
        unreadable = r"""() => {
            const parts = (c) => c.match(/[\d.]+/g).map(Number);
            const light = (c) => parts(c).slice(0, 3).map((v) => v / 255).map((v) => v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4).reduce((sum, v, i) => sum + v * [.2126, .7152, .0722][i], 0);
            return [...document.querySelectorAll('.cm-search .cm-textfield, .cm-search .cm-button')].map((el) => {
                const s = getComputedStyle(el), [hi, lo] = [light(s.color), light(s.backgroundColor)].sort((a, b) => b - a);
                return {name: el.name, ratio: (hi + .05) / (lo + .05), image: s.backgroundImage, solid: parts(s.backgroundColor).length === 3};
            }).filter((x) => x.ratio < 4.5 || x.image !== 'none' || !x.solid);
        }"""
        go("/templates")
        page.locator("tbody a").first.click()
        for name in ("Light", "Dark", "Red"):
            theme.select_option(label=name)
            page.locator(".cm-content").click()
            page.keyboard.press("Control+f")
            check(f"P2 {name}: the search in the editor is readable", page.locator(".cm-search .cm-button").count() > 3 and not page.evaluate(unreadable), str(page.evaluate(unreadable)))
            shot(f"36-editor-{name.lower()}", False)
        page.reload()
        page.wait_for_selector("h1")
        black = "rgb(12, 12, 12)"
        check("P3 the chosen theme stays", theme.input_value() == "red" and page.locator(".side").evaluate("el => getComputedStyle(el).backgroundColor") == black)
        for path, name in (("/", "37-dashboard-red"), ("/settings", "38-settings-red"), ("/groups", "39-groups-red"), ("/users", "40-users-red"), ("/webhooks", "41-webhooks-red"), ("/campaigns/new", "42-wizard-red")):
            go(path)
            shot(name)
        page.goto(ADMIN + "/logout")
        page.wait_for_selector("#username")
        check("P4 it also applies when signing in", page.locator(".auth").evaluate("el => getComputedStyle(el).backgroundColor") == black)
        shot("43-login-red")
        page.fill("#username", "admin")
        page.fill("#password", PW2)
        page.click("button[type=submit]")
        page.wait_for_url(ADMIN + "/")
        theme.select_option(label="System")
        check("P5 System follows the computer again", page.evaluate("document.documentElement.dataset.theme === undefined"))
        check("M1 no errors in the browser console", not errors, "\n".join(errors[:10]))
        check("M2 saving never asks whether to leave the page", not asked_on_save, "\n".join(asked_on_save))
    except Exception as e:  # noqa: BLE001 - report where the run stopped
        line = next((f.lineno for f in reversed(traceback.extract_tb(e.__traceback__)) if f.filename == __file__), 0)
        check(f"stopped at line {line}, {page.url}", False, str(e)[:900])
        print("\n".join(errors[:10]))
        shot("99-stopped", False)
    browser.close()

print(f"\n{sum(results)}/{len(results)} passed")
sys.exit(0 if all(results) else 1)
