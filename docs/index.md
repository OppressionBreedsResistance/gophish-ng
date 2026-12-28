# Gophish-NG

**Gophish-NG** is a phishing simulation platform for red teams. It started from the open-source [Gophish](https://github.com/gophish/gophish) 0.12.1 and is developed on its own since.

## What sets it apart

| Feature | Description |
|---------|-------------|
| [Attachment Tracking](features/attachment-tracking.md) | Track when a recipient executes a delivered payload |
| [Hosted Attachments](features/hosted-attachments.md) | Serve the payload directly from the phishing server — bypasses email attachment scanning |
| [Google and Microsoft Accounts](features/google-microsoft-accounts.md) | Send through Gmail and Microsoft 365, and watch a mailbox for reported emails, with OAuth 2.0 instead of a password |
| [Cloudflare Turnstile](features/turnstile.md) | Silent bot protection — blocks scanners before they reach your landing page |
| [Password-Protected ZIP](features/password-zip.md) | Send encrypted ZIP attachments with per-template passwords |
| [IOC Removal](features/ioc-removal.md) | Replace Gophish-specific headers and parameters |
| Script support | `.ps1`, `.bat`, `.pdf` files support placeholder substitution |
| [Edit and resume](user-guide/campaigns.md#changing-a-running-campaign) | Change a running campaign, resume a completed one, and see its full configuration |
| Campaign Results | "Clicked Attachment" and "Email Reported" status in results table |

## Quick Start

```bash
git clone https://github.com/OppressionBreedsResistance/gophish-ng.git
cd gophish-ng
go build
./gophish
```

Open `https://localhost:3333` in your browser. Login credentials are printed in the console on first run.

!!! warning "Authorized Use Only"
    Gophish-NG is intended for authorized security assessments, red team engagements, and security awareness training only.
