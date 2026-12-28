# Google and Microsoft accounts

Gmail and Microsoft 365 don't accept the password of the account from programs that send email. The owner of the account signs in on a page of Google or Microsoft and allows gophish to use it (OAuth 2.0). This works for sending emails and for [watching the mailbox](#watching-a-mailbox-for-reported-emails) to which people forward suspicious ones. gophish never sees the password, and the permission can be withdrawn at any time.

You set this up once per account: register an application, copy its client ID and secret to a sending profile, and connect the account.

!!! tip "Gmail without registering an application"
    With 2-Step Verification on, a Google account can create an [app password](https://myaccount.google.com/apppasswords). Enter it in the profile as a normal password, with the server `smtp.gmail.com:587`. Google doesn't recommend app passwords, and organisations can disable them.

## Before you start

The panel has to be opened at an address that Google or Microsoft accepts to come back to:

- `https://localhost:3333` through an SSH tunnel (use the port of your tunnel), or
- a domain name with HTTPS.

The IP address of a server is not accepted. Always connect at the same address, because the redirect address is part of the registration.

## Google

1. Open the [Google Cloud console](https://console.cloud.google.com/) and create a project.
2. Set up the consent screen under **Google Auth Platform**. The **Audience** decides how long the connection lasts:

    | Audience | Who can connect | Lasts |
    |---|---|---|
    | Personal | only the Google account that created the application | until withdrawn |
    | Internal | accounts of your Google Workspace organisation | until withdrawn |
    | External, in production | anyone, after a warning that the app is not verified; at most 100 accounts | until withdrawn |
    | External, testing | the test users you list | **7 days** |

    Personal can't be changed to another audience later. Google also ends any connection that isn't used for six months, or when the password of the account changes.

3. Under **Clients** create a client of the type **Web application**. As the authorized redirect URI, enter the redirect address the sending profile in gophish shows, for example `https://localhost:3333/oauth/callback`.
4. In gophish, open **Sending profiles**, create a profile and choose **Google account** under **Sign in with**. Enter the Gmail address, the client ID and the client secret.
5. Choose **Save and connect to Google**, sign in to the same account and leave the permission to send email ticked.
6. Send a test email.

Gmail shows recipients the address of the account, whatever visible sender the template has, unless that address is set up as an alias of the account in Gmail. The display name of the template is kept. Google limits how many emails an account may send a day.

## Microsoft 365 and Outlook

1. Open the [Microsoft Entra admin center](https://entra.microsoft.com/) and register an application under **App registrations**. Add a redirect URI of the type **Web** with the address the sending profile shows.
2. Under **API permissions** add the delegated permission `SMTP.Send`. Some organisations require an admin to approve it.
3. Under **Certificates & secrets** create a client secret and copy its value. Secrets expire; a new one can be entered in the profile without connecting again.
4. In gophish choose **Microsoft account** under **Sign in with** and enter the mailbox, the client ID and the client secret. Enter the tenant (its domain or ID) if the application is only for your organisation.
5. Choose **Save and connect to Microsoft**, then send a test email.

The mailbox can also be a shared one: connect with an account that may send from it. Sending by SMTP (**Authenticated SMTP**) has to be allowed for the mailbox in the Microsoft 365 admin center.

## Watching a mailbox for reported emails

gophish can watch a mailbox to which people forward suspicious emails, and mark the campaign recipients who did.

1. Use the application from above, or register one in the same way. The redirect address is the same. For Microsoft, add the delegated permission `IMAP.AccessAsUser.All` instead of, or next to, `SMTP.Send`. IMAP has to be allowed for the mailbox.
2. Open **Settings → Reported emails** and choose the account under **Sign in with**. The server is filled in: `imap.gmail.com` or `outlook.office365.com`, port 993.
3. Enter the mailbox, the client ID and the client secret, tick **Watch this mailbox** and choose **Save and connect**.
4. Choose **Test the connection**.

An email counts as reported if it contains the link of a recipient, also when it was forwarded as an attachment or the link was rewritten by Microsoft Defender. gophish marks the emails it has read as read, so use a mailbox made for reports, or a folder.

This connection is separate from those of sending profiles, even for the same account.

## When it stops working

If the access is withdrawn, the password of a Gmail account changes, or a testing application reaches its 7 days, the profile becomes **Not connected**. Emails that were about to be sent get the status *Sending failed*. Connect the profile again, then open the **Edit** tab of the campaign and choose to try the failed emails again. Campaigns can't be started with a profile that isn't connected.

A mailbox with reported emails becomes **Not connected** in the settings, and isn't watched until you connect it again.

## Security

- The client secret and the refresh token are stored in the gophish database, like the passwords of other profiles. Whoever has the database can send as the account until the access is withdrawn at [Google](https://myaccount.google.com/connections) or [Microsoft](https://myapps.microsoft.com/). For Google, the permission also covers reading the mailbox, since there is none only for sending by SMTP. Use an account made for this purpose.
- Tokens are only sent over connections with a valid certificate.
- The API returns whether a profile is connected (`oauth_connected`, `oauth_account`), but never the tokens.
