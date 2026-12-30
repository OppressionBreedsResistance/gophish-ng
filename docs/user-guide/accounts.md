# Accounts and access

## Passwords and sessions

Change your password in **Settings**. This signs you out in every other browser and replaces your API key, so scripts that use the key need the new one. The same happens when an admin sets a new password for you. Setting the password that is required at the first sign-in leaves the API key as it is.

A sign-in lasts five days. Logging out ends it at once, and so does a restart of the server.

## Two-factor authentication

Optional, and set by each user in **Settings**. When it is on, signing in takes the password and a six-digit code from an authenticator app (Google Authenticator, Microsoft Authenticator, Aegis, 1Password and others). Turning it on or off signs you out in every other browser.

You also get ten recovery codes. Each of them replaces the code from the app once, for when you don't have your phone. They are shown only once, so save them right away. You can create new ones in **Settings**, which cancels the old ones.

If someone loses both the phone and the recovery codes:

- an admin turns their two-factor authentication off under **Users**;
- if no admin can sign in, run this in the gophish directory, as the user gophish runs as: `./gophish --disable-two-factor=admin`

Things to know:

- The API key works without a code, because scripts can't enter one. Treat it like a password.
- The clock of the server has to be right to within 30 seconds.
- After ten attempts with a wrong code, one more is allowed every two minutes.
- The secret is stored in the gophish database, so protect the database file and its copies.

## Read code for passwords

Submitted passwords are stored encrypted. The read code, which you create in **Settings**, is needed to read them. Creating another one takes the password of your account. See [Campaign Results](campaign-results.md#passwords).

## Theme

The icon next to your name at the bottom of the side bar opens the list of themes: **System** follows your computer, **Light**, **Dark** and **Red** stay as chosen. The choice is kept in the browser, so it also applies to the sign-in page.

## Locking an account

An admin can lock an account under **Users**. The user is signed out and their API key stops working until the account is unlocked. Their campaigns go on. Nobody can lock their own account, and one admin who can sign in always remains.

## Several people at once

When someone else, or you in another tab, saves a template, page, profile or group that you have open, your own save is refused and says so, so that no change gets lost.

API clients get the same protection by sending the `modified_date` they read in the `If-Match` header:

```
PUT /api/templates/12
If-Match: "2026-12-28T10:15:00.123456789Z"
```

The answer is `412` if the template was saved since then. Without the header the request overwrites whatever is there. Names have to be unique for each kind of object, and a name that is taken is answered with `409`.
