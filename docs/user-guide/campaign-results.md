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

Submitted passwords are hidden on the page until you choose **Show passwords**. The exports contain them.
