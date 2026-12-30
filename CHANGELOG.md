# Changelog

## Unreleased

**New**

- **Remove personal data** makes the recipients of a completed campaign anonymous and keeps the statistics.
- A **Red** theme, and a list to choose the theme by name instead of a button that goes through them. The light theme has a light side bar, warmer greys, and warnings and errors that are easier to tell apart.

**Security**

- Deleted people are gone from the database file (SQLite). Before, they could still be read from it. The first start cleans up what earlier versions left behind.
- The recipients of test emails are deleted together with the template, page or user, and with any campaign of the user. Before, they were kept forever.
- Submitted passwords are stored encrypted. Reading them takes a read code, which only the user has and which is created in **Settings**. Landing pages can't save passwords without one.
- Password fields outside of a form, hidden fields filled in by a script and data sent in an unusual form are not stored unless the page saves passwords.
- What visitors send in the address of a page is kept out of the log.
- The panel serves only its own scripts and icons without a login, not other files from `static/`.
- Addresses of visitors are taken from proxy headers only if these come from a trusted proxy. The limit for signing in can't be avoided with them.
- Limits for what one recipient can store, for templates, archives and imported websites, so that none of them can use up the memory.
- Malformed emails in the mailbox for reports, broken CSV files and a lack of file descriptors don't stop the server or the reports.
- Passwords for mail servers with `LOGIN` authentication are only sent over an encrypted connection.
- Only administrators can import landing pages from internal addresses.
- The Turnstile check covers the recipient whose page or attachment is opened.
- The database, the log file and `config.json` are kept from other users of the server, and API keys are kept out of the log.
- The answer to a wrong login takes as long for unknown usernames as for others.
- `setup_vps.sh` installs a pinned version of acme.sh, and the Docker image doesn't print its configuration.

**Changed**

- New settings `trusted_proxies` for the panel and the phishing server. They are needed if a proxy runs on another computer or in another container.
- `allowed_internal_hosts` no longer blocks the Internet.
- **Export events** leaves passwords out unless you include them. New events in the API and in webhooks have them only in encrypted form.
- `/api/import/group` answers 400 with the reason if the file can't be read.

**Fixed**

- The browser asked whether to leave the page after saving a template, landing page, sending profile or group, although everything was saved.
- The search in the HTML editor (Ctrl+F) was unreadable in the dark theme.
- Deleting a campaign fails with a message if its hosted attachments can't be deleted. Before, they were left behind without one.
- Large forms are recorded with their first 64 kB. Above 10 MB, they weren't recorded at all.
- People imported from a CSV file through the API don't get missing values from the row before.

See [Upgrading](docs/getting-started/upgrading.md#from-100) before you replace 1.0.0.

## 1.0.0

The first version in this repository. Earlier changes were made in a fork of [Gophish](https://github.com/gophish/gophish) 0.12.1.

**New**

- A new admin panel, with campaigns set up in steps, previews and a check before the launch.
- The full configuration of a campaign, editing while it runs, and resuming after it was completed.
- Two-factor authentication.
- Sending through Google and Microsoft accounts, and watching their mailboxes for reported emails, with OAuth 2.0.
- SMS campaigns, QR codes, hosted attachments, attachment tracking, encrypted ZIP attachments and Cloudflare Turnstile.

**Changed**

- Go 1.26, and current versions of all libraries.
- Changing a password also replaces the API key and signs out other browsers.
- Names are unique per user (409), and saving something that was changed in the meantime is refused if `If-Match` is given (412).
- Campaigns created through the API need a URL.

**Fixed**

- Completing a campaign stops emails that were already queued, and restarting the server doesn't send any twice.
- Deleting a sending profile while it sends no longer stops the server.
- Reported emails are counted again. Links with `keyname` weren't recognised, and "Only from this domain" refused usual senders.
- Forms with `multipart` or without `method="post"` keep their data.

See [Upgrading](docs/getting-started/upgrading.md) for what to do with an existing installation.
