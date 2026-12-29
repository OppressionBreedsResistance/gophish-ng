# Email Templates

An email template has a subject, an HTML and a text version, and attachments.

## Available Placeholders

| Placeholder | Description |
|-------------|-------------|
| `{{.FirstName}}` | Recipient's first name |
| `{{.LastName}}` | Recipient's last name |
| `{{.Position}}` | Recipient's position/title |
| `{{.Email}}` | Recipient's email address |
| `{{.From}}` | Sender address |
| `{{.URL}}` | Tracking/phishing URL |
| `{{.RId}}` | Unique recipient ID |

These placeholders work in the email body, subject, **and** inside supported attachment files (`.ps1`, `.bat`, `.pdf`, and files inside `.zip` archives).

Conditions and functions of [Go templates](https://pkg.go.dev/text/template) work too, for example `{{if .Position}}, {{.Position}}{{end}}`. Loops (`range`) and templates within templates (`template`, `block`) can't be used.

## Tracking URL

The `{{.URL}}` placeholder expands to the phishing server URL with the recipient's unique identifier:

```
https://your-server.com/?keyname=RECIPIENT_ID
```

!!! note
    Gophish-NG uses `keyname` instead of `rid` as the URL parameter. Update any landing pages or external tooling accordingly.
