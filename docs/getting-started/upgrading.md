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

## A clone of the earlier repository

This repository starts with version 1.0 and has no common history with the earlier one, so `git pull` doesn't work in an old clone. Clone it again.
