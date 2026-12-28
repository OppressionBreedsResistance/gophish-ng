# Changelog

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
