# IOC Removal

Gophish-NG removes or replaces indicators of compromise (IOCs) that are present in the original Gophish and can be used to fingerprint the framework.

## Changes

| What | Original value | New value |
|------|----------------|-----------|
| Email header | `X-Gophish-Contact` | `X-Contact` |
| Webhook header | `X-Gophish-Signature` | `X-Signature` |
| `X-Mailer` in emails, `X-Server` on pages | `gophish` | *(omitted)* |
| `Message-Id` | Host name of the server | Domain of the sender |
| Answer to a link with `+` added | Name of the server | Only with a [`contact_address`](../getting-started/configuration.md), otherwise a 404 |
| Recipient URL parameter | `rid` | `keyname` |
| 404 response | Go default page | Custom page |

## URL Parameter Change

Tracking links use `?keyname=...` instead of `?rid=...`.

!!! warning
    If you are using custom landing pages or external tooling that reads the `rid` parameter, update them to use `keyname` instead.
