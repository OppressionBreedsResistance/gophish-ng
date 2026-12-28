![gophish-ng logo](static/images/gophish-ng_logo.png)

# Gophish-NG

A phishing simulation platform for red teams: email, SMS and QR code campaigns, payload delivery with per-recipient tracking, and bot protection in front of the landing pages. One binary, one SQLite file, a web panel and an API.

**Documentation: <https://oppressionbreedsresistance.github.io/gophish-ng/>**

> [!WARNING]
> Only for security assessments, red team engagements and awareness training that the tested organisation has authorised.

## Features

| | |
|---|---|
| **Campaigns** | Set up in steps with previews, a test email and a check before the launch. [Edit a running campaign, resume a completed one](docs/user-guide/campaigns.md), and see exactly what was sent. |
| **Sending** | SMTP with a password, or [Gmail and Microsoft 365 with OAuth 2.0](docs/features/google-microsoft-accounts.md). |
| **SMS** | [Smishing](docs/features/smishing.md): a tracked link per recipient, exported to CSV for your own gateway. |
| **QR codes** | [`{{.QR}}`](docs/features/qr-code.md) puts a code with the recipient's link into the email. |
| **Payloads** | [Variables in attachments](docs/user-guide/attachments.md), also inside ZIP files and [encrypted ones](docs/features/password-zip.md). [Tracking of who ran them](docs/features/attachment-tracking.md), and [hosting them](docs/features/hosted-attachments.md) instead of attaching. |
| **Bot protection** | [Cloudflare Turnstile](docs/features/turnstile.md) in front of landing pages and hosted files. |
| **Results** | Opened, clicked, submitted, ran the attachment, and [reported the email](docs/features/google-microsoft-accounts.md#watching-a-mailbox-for-reported-emails) to a mailbox that gophish watches. |
| **Fewer traces** | [No headers and parameters](docs/features/ioc-removal.md) that give the tool away. |
| **Accounts** | [Several users, two-factor authentication](docs/user-guide/accounts.md), API keys. |

## Quick start

On a fresh Ubuntu or Debian server, the setup script installs everything, with nginx, TLS certificates and a systemd service ([details](docs/getting-started/vps-setup.md)):

```bash
git clone https://github.com/OppressionBreedsResistance/gophish-ng.git
cd gophish-ng
sudo bash setup_vps.sh
```

To build it yourself you need Go 1.26 or newer and gcc:

```bash
go build
./gophish
```

Then open `https://localhost:3333`. The password of the user `admin` is in the output of the first start.

Coming from version 0.12.1? See [Upgrading](docs/getting-started/upgrading.md).

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). What changed is in [CHANGELOG.md](CHANGELOG.md).

## Origin and license

Gophish-NG started from [Gophish](https://github.com/gophish/gophish) 0.12.1 by Jordan Wright and its contributors (commit [`9561846`](https://github.com/gophish/gophish/commit/95618469799295e2c0fec980805a2dfbb818816b)) and is developed on its own since. It isn't affiliated with the original project.

Released under the [MIT License](LICENSE).
