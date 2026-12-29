# Campaign Results

The **Results** tab of a campaign refreshes itself every minute while the campaign is running.

## Status of a recipient

| Status | Meaning |
|--------|---------|
| Scheduled, Sending, Retrying | The email is still waiting, being sent, or will be tried again |
| Error | Sending failed; open the row to see the answer of the mail server |
| Sent | The mail server accepted the email |
| Opened | The tracking image was loaded |
| Clicked | The recipient opened the link |
| Submitted data | The recipient submitted a form on the landing page |

Two things are recorded next to the status, because they can happen at any point:

- **Attachment** — the recipient ran the payload. See [Attachment Tracking](../features/attachment-tracking.md).
- **Reported** — the recipient reported the message. It is set by the mailbox configured under **Settings → Reported emails**, or by hand with the flag button.

## Details

Open a row to see everything one recipient did, with times, device and submitted data. **Replay submitted data** sends the captured form to an address of your choice in a new tab.

Of each submission, the first 64 kB are stored. For one recipient there are up to 1000 events and 1 MB of submitted data; whatever comes after that still changes the status.

## Exports

**Export results** has one row per recipient, **Export events** one row per event. **Export SMS list** has the tracked link of each recipient.

When the list is narrowed by a search or a filter, the first two export only the people shown. The filter is part of the page address, so it can be bookmarked.

If the campaign recorded passwords, **Export events** asks whether to include them. Without them, the file is complete except for `(hidden)` in their place. With them, it contains the passwords as plain text, so keep it somewhere safe.

## Passwords

A landing page saves what people submit, except passwords. To save those as well, for example for a password audit agreed with the client, choose **Save passwords too** on the landing page.

Passwords are stored encrypted, and reading them takes your **read code**:

1. Create the code under **Settings**, or when you first choose **Save passwords too**. It is shown once, so save it in your password manager. The code is used from the moment you confirm that you saved it.
2. In the results, **Show passwords**, **Replay submitted data** and the export with passwords ask for the code. It is remembered until you leave or reload the page.

The server has only the key for encrypting. So a copy of the database, or of the whole disk, doesn't reveal the passwords in it. Someone in control of the running server could still see new ones as they are submitted, and the code when you enter it.

- **Without the code, the passwords can't be read by anybody.** All other results stay available.
- You can create a new code at any time, for example for each client. Passwords saved before still take the earlier code.
- The code belongs to your account. Other users of the panel have their own.
- Whatever may be a password is encrypted: password fields, fields with a name like one, hidden fields that a script filled in, and fields that are not on the page. Other fields are stored as they are, so a password that someone types into the field for the login is too.
- If the page doesn't save passwords, these fields are not stored and the results say `(not saved)`. An exception are ordinary fields that a script adds under a name of its own.
- Webhooks get the names of the encrypted fields that are on the page, but not what was typed.
- The access log of Gophish-NG leaves out what is sent in the address of a page. Forms don't send it that way, but a script could, and then a proxy in front, such as nginx, may log it.
- The API returns the passwords of a campaign for `POST /api/campaigns/<id>/passwords` with `{"code": "<read code>"}`, by the `id` in the `sealed` part of each event.
