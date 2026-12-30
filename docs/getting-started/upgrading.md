# Upgrading

## From Gophish-NG 0.12.1

Version 1.0 changes the database when it starts for the first time. The old version can't be used with it afterwards, so **the backup is the way back**.

1. Wait until no campaign is sending.
2. Stop the service and copy the whole directory, including `gophish.db` and `config.json`:

    ```bash
    sudo systemctl stop gophish
    sudo cp -a /opt/gophish-ng /opt/gophish-ng.old
    ```

3. Replace `gophish`, `VERSION`, `db/`, `static/` and `templates/` with those of the new version. Keep `gophish.db`, `config.json`, the certificates and `static/endpoint/`.
4. Start the service and check that the migrations ran:

    ```bash
    sudo systemctl start gophish
    sudo journalctl -u gophish -n 50
    ```

To go back, stop the service, put the copied directory back and start it.

### Afterwards

- Open and save every landing page you still use once. Forms are corrected when a page is saved.
- Campaigns from before the upgrade show their results as usual, but not the configuration they were started with.
- Changing a password replaces the API key, so scripts need the new one.
- Behind a proxy that changes the host name, add the address of the panel to `trusted_origins`, with `https://`.

## From 1.0.0

The database changes when the new version starts, so make a copy first, as [above](#from-gophish-ng-0121). Check these before you replace the files:

- **A proxy on another computer or in another container** has to be in `trusted_proxies`. One on the same computer and Cloudflare in front of the phishing server need nothing. See [Behind a proxy](configuration.md#behind-a-proxy).
- **Reading `gophish.db` directly**, for example for a backup, takes the user that Gophish-NG runs as, its group, or `sudo`. Other users of the server lose access to it.
- **Sending profiles for a mail server without encryption** don't send a password any more, unless the server is on the same computer. With the methods other than `LOGIN` this was the case before.
- **Landing pages that save passwords** need a [read code](../user-guide/campaign-results.md#passwords). Until you create one in **Settings**, submissions are recorded without the passwords. Those saved by an earlier version stay readable as they are.
- **What was deleted earlier is cleaned up once.** Earlier versions left deleted people in the database file. The first start removes them, together with the recipients of all test emails, and writes the file anew. This takes free disk space of about twice the size of the database; without it, the log has an error and the next start tries again. Links in test emails sent before stop working.
- **The copy you made still has the deleted people.** Delete it when you no longer need it, along with older ones.
- **Going back to an earlier version**: turn **Save passwords too** off on all pages first, because it would store new passwords as plain text.
- **Templates with `range`, `template` or `block`** are refused, and so are archives with more than 100 MB of files.

An existing installation keeps its files as they are, so do this once:

```bash
sudo chmod 600 /opt/gophish-ng/config.json
```

## A clone of the earlier repository

This repository starts with version 1.0 and has no common history with the earlier one, so `git pull` doesn't work in an old clone. Clone it again.
