# invite-app: Online invitations with a guest list

Make invitations in Khmer and English for weddings, birthdays and other events. Every guest gets a link with their own name, answers on the phone and is checked in at the entrance. Printed cards can be ordered in the print shop that is inside.

![Invitation](screenshot.png)

## Configuration

```bash
make project TEMPLATE=invite DIR=../my-invites # in nzshare, keys come from nzs.pri
cd ../my-invites
make run  # http://localhost:8080
make seed # in a second terminal: an example, prints its link
```

- Needs Go, Docker, `make` and `poppler-utils`.
- `make run` starts PostgreSQL and MinIO, and makes `.env` with new passwords when it is missing.
- Everyone can make an account and own invitations. The owner of the app (`ADMIN_EMAILS`) also sees `/print/admin`.

### Config

| Variable | Purpose | Default |
| --- | --- | --- |
| `APP_NAME` | name of the app | `My invitations` |
| `ADMIN_EMAILS` / `ADMIN_PASSWORD` | owner account, change it before the first start | `owner@example.com` / random |
| `TZ` | time of your country | `Asia/Phnom_Penh` |
| `PRINT_CURRENCY` | `USD` in cents or `KHR` in riel, for the prices in `shop.go` | `USD` |
| `DATABASE_URL` | PostgreSQL; empty = SQLite in `DATA_DIR` | made by `make setup` |
| `S3_*` | MinIO, Amazon S3 or Cloudflare R2; empty `S3_ENDPOINT` = folder in `DATA_DIR` | made by `make setup` |
| `SMTP_*` | email server | log only; required online |
| `ALERT_EMAIL` | gets app errors | off |
| `DOMAIN` | your domain | required online |

## Custom

| File | Change |
| --- | --- |
| `texts.go` | fixed words in Khmer, colors of the days |
| `web/invite.html` `web/invite.css` | designs `silk` and `photo`, printed card |
| `web/app.css` | pages of the host |
| `shop.go` | products and prices of the print shop |
| `invite.go` | events and guests; a new field with a `db` tag becomes a column |

## Commands

| Command | Does |
| --- | --- |
| `make run` | starts everything |
| `make seed` | an example invitation |
| `make test` | checks the code |
| `make stop` | stops everything, the data stays |
| `make psql` | opens the database |
| `make backup` | saves the database in `backups/` |
| `make restore FILE= SURE=yes` | replaces the database with a backup |
| `make deploy` / `make logs` | online with HTTPS / its log |

## Endpoints

| Method | Path | Returns |
| --- | --- | --- |
| `GET` `POST` | `/i/:code` | invitation of one guest, saves the answer |
| `GET` | `/e/:id` `/e/:id/event.ics` `/e/:id/qr.png` | invitation without a name, calendar file, QR |
| `GET` `POST` | `/events` `/events/:id` | own invitations |
| `GET` `POST` | `/events/:id/guests` | guest list, answers, gifts |
| `GET` | `/events/:id/guests.csv` `/events/:id/card` | table, card for the printer |
| `GET` `POST` | `/door/:secret` `/in/:code` | entrance: search or scan, save people and gift |
| `GET` | `/print` `/print/order` `/print/admin` | print shop |

## Limits

- Until the template has a release: the modules in the `replace` lines of `go.mod` must be next to this folder.
- The Khmer texts need a check by a Khmer speaker before real use.
- Dates are in the normal calendar, not the Khmer lunar calendar.
- Gifts are written down, the app does not see payments to the KHQR.
- Who has the link of a guest can answer for this guest.
- Music: only files you are allowed to use.
- 20 invitations for each account, 2000 guests for each invitation.
- Deleting an invitation does not delete its pictures, deleting the account does.
- Fonts of others: [THIRD_PARTY.md](THIRD_PARTY.md). MinIO has the license AGPL-3.0; it runs as its own program and is not changed.
