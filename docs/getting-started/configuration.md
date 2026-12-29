# Configuration

Gophish-NG uses a `config.json` file in the root directory.

```json
{
  "admin_server": {
    "listen_url": "0.0.0.0:3333",
    "use_tls": true,
    "cert_path": "gophish_admin.crt",
    "key_path": "gophish_admin.key"
  },
  "phish_server": {
    "listen_url": "0.0.0.0:80",
    "use_tls": false
  },
  "db_name": "sqlite3",
  "db_path": "gophish.db",
  "migrations_prefix": "db/db_",
  "contact_address": "",
  "logging": {
    "filename": "",
    "level": ""
  },
  "turnstile": {
    "site_key": "",
    "secret_key": ""
  }
}
```

## Key Settings

| Key | Description |
|-----|-------------|
| `admin_server.listen_url` | Address and port for the admin panel |
| `admin_server.trusted_origins` | Addresses of the panel behind a proxy that changes the host name, such as `https://panel.example.com` |
| `admin_server.trusted_proxies` | Proxies in front of the panel, as addresses or networks. See [Behind a proxy](#behind-a-proxy) |
| `admin_server.allowed_internal_hosts` | See [Internal addresses](#internal-addresses) |
| `phish_server.listen_url` | Address and port for the phishing server (landing pages, tracking) |
| `phish_server.trusted_proxies` | Proxies in front of the phishing server, as addresses or networks. See [Behind a proxy](#behind-a-proxy) |
| `db_name` | Database driver: `sqlite3` or `mysql` |
| `db_path` | Path to the SQLite database file |
| `contact_address` | Email address for questions about the emails. When set, it is sent in the `X-Contact` header, and adding `+` to the `keyname` of a link shows it together with the time of sending. Empty: neither exists |
| `turnstile.site_key` | Cloudflare Turnstile site key — leave empty to disable bot protection |
| `turnstile.secret_key` | Cloudflare Turnstile secret key — leave empty to disable bot protection |

The file has secret keys, so only the user that Gophish-NG runs as should be able to read it: `chmod 600 config.json`.

## Behind a proxy

A proxy such as nginx passes on the address of the visitor in `X-Forwarded-For` or `X-Real-IP`. Visitors can send these headers too, so they only count when they come from a trusted proxy:

- one on the same computer, always;
- Cloudflare, for the phishing server;
- those in `trusted_proxies`.

If a proxy runs on another computer or in another container, add it. Otherwise all visitors have its address, and share the limit for signing in to the panel:

```json
"phish_server": {
  "listen_url": "0.0.0.0:80",
  "trusted_proxies": ["172.17.0.0/16", "192.0.2.10"]
}
```

With Docker, set `ADMIN_TRUSTED_PROXIES` and `PHISH_TRUSTED_PROXIES` to lists separated by commas.

## Internal addresses

The server makes connections for its users: to mail servers, webhooks and imported websites. Link-local addresses such as `169.254.169.254`, where cloud providers keep the credentials of a server, are never reached.

Importing a landing page shows what is on it, so only administrators can import one from an internal address.

`allowed_internal_hosts` is a list of addresses or networks. When it is set, it applies to everybody and to all connections: internal addresses that are not on the list can't be reached at all, and those on it can be imported by every user.

```json
"admin_server": {
  "allowed_internal_hosts": ["10.0.0.25", "192.168.10.0/24"]
}
```
