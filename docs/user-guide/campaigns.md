# Campaigns

A campaign ties together:

- a **sending profile** (SMTP server),
- an **email template** (with optional attachments),
- a **landing page**,
- one or more **groups of recipients**.

## Creating a campaign

Go to **Campaigns → New campaign**. The steps can be visited in any order:

1. **Basics** — email or [SMS](../features/smishing.md), and a name that only you see.
2. **Message** — template, sending profile, link address and landing page, with a preview of both. You can send yourself a test email from here.
3. **Recipients** — the groups. Someone who is in several groups gets one email, also when the letter case of the address differs.
4. **Sending** — right away or at a chosen time, as fast as possible or spread evenly until a chosen time.
5. **Check and launch** — the complete configuration on one page, with a list of problems found. **Change** next to a section takes you back to it.

A campaign you started but didn't launch is kept while the browser tab is open, and **New campaign** offers to continue it. **Copy** on an existing campaign starts a new one with the same settings.

## Configuration of a campaign

The **Configuration** tab shows what the campaign was launched with: the content of the email and the page, the sender, the schedule and the groups. Gophish-NG records it at launch and again after every change, so it stays accurate even if the template or page is edited later. In that case the tab lists what is different now.

Campaigns launched before this feature existed show their current state only. Passwords and attachment contents are never recorded.

## Changing a running campaign

Use the **Edit** tab.

| Setting | Takes effect for |
|---------|------------------|
| Landing page | Everyone at once, including links that were already sent |
| Email template, sending profile, link address | Emails that haven't been sent yet |
| Schedule | Emails that haven't been sent yet |
| Added groups | New people only; nobody is added twice |

When a change sends emails, the button says to how many people, for example **Save and send to 13 people**, and a summary with the groups, the sender and any warnings has to be confirmed first.

Failed emails can be tried again. People who were left out when the campaign was resumed can be sent the email from here too. The type of the campaign and hosting of the attachment can't be changed; copy the campaign instead.

## Completing and resuming

**Complete** stops the campaign: links stop working and emails that are still waiting are not sent. An email that is being handed to the mail server at that moment is finished, and the campaign can be resumed right after that. Hosted attachments can no longer be downloaded. Campaigns are never completed automatically.

**Resume** makes the links work again and adds new events to the existing results. Nothing is sent unless you choose to send to the people who were still waiting, or to try failed emails again. If the emails were being spread over time and that time has passed, you choose the new pace.

## Removing personal data

When a project is over, **Remove personal data** in a completed campaign makes its recipients anonymous. Nothing is removed by itself, and it can't be undone, so finish your report and export what you need first.

| Stays | Is deleted |
|-------|------------|
| How many people opened, clicked, submitted data, ran the attachment or reported the message | Names, addresses, phone numbers and positions |
| The configuration of the campaign | IP addresses, locations, browsers and everything people typed, also encrypted passwords |
| | The timeline, because the time of an event can tell who it was |
| | The IDs in the links, hosted attachments, and the recipients of all your test emails |

The results are stored in random order, so that nobody can be found by their place in the list of recipients. The campaign can't be resumed afterwards.

The same people are usually still in a group. The dialog lists the groups that have people of the campaign, and deletes those you choose.

!!! warning "What this doesn't reach"
    Backups and snapshots of the server, exported files, data sent to webhooks, and logs. The log of Gophish-NG has the address of everybody who was sent an email, and the log of a web server in front of it has the IDs from the links.

With SQLite, Gophish-NG writes the database file anew after personal data, a campaign, a group or a user was deleted, so that nothing is left in it. This takes free disk space of about twice the size of the database. If it fails, the log says so and the next start tries again. With MySQL, it depends on the server when deleted data is really gone.

## Templates, pages and profiles in use

The lists of templates, landing pages and sending profiles show which active campaigns use them, and their forms say so before you save. **Save as a copy** leaves the campaigns as they are.

## API

| Request | Purpose |
|---------|---------|
| `GET /api/campaigns/active` | Campaigns that are not completed, the objects they use and how much they still have to send |
| `GET /api/campaigns/{id}/config` | Current configuration, recorded versions and the state of the queue |
| `PUT /api/campaigns/{id}/config` | Change `name`, `url`, `template`, `page`, `smtp`, `launch_date`, `send_by_date`, `add_groups`, `retry_failed`, `send_unsent`; leave out what should stay |
| `POST /api/campaigns/{id}/resume` | Resume, with `send_remaining`, `retry_failed` and `send_by_date` |
| `GET /api/campaigns/{id}/groups` | Your groups that have people of the campaign |
| `POST /api/campaigns/{id}/remove-personal-data` | Remove the personal data of a completed campaign, and the groups whose IDs are in `groups` |
| `POST /api/campaigns/{id}/results/{rid}/report` | Mark a recipient as having reported the message |
