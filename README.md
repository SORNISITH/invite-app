# invite-app: Online invitations with a guest list

Make invitations in Khmer and English for weddings, birthdays and other events. Every guest gets a link and a QR with their own name, opens an envelope and answers on the phone. Users design the card by themselves, premium customers get help from your studio. Printed cards can be ordered in the print shop that is inside.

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
| `web/invite.html` `web/invite.css` | envelope, designs `silk` `photo` `line` `party`, printed card |
| `cards.go` | first card of the designer, titles of the columns for the import |
| `studio.go` | premium customers |
| `web/guests.js` | sending the links, picture for chats |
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
| `POST` | `/events/:id/import` | list from Excel, CSV or contacts, to check it |
| `GET` | `/events/:id/guests/:code/qr.png` | QR with the link of one guest |
| `POST` | `/events/:id/state` `/events/:id/preview` | closes or opens the links; picture for chats |
| `GET` | `/cards/:id` | card designer |
| `GET` `POST` | `/studio` | premium customers and their login links |
| `GET` | `/e/:id/preview.png` | simple picture for chats |
| `GET` | `/events/:id/guests.csv` `/events/:id/card` | table, card for the printer |
| `GET` `POST` | `/door/:secret` `/in/:code` | entrance: search or scan, save people and gift |
| `GET` | `/print` `/print/order` `/print/admin` | print shop |

## Normal and premium

| | Normal | Premium |
| --- | --- | --- |
| Starts | makes an account | you add the email on `/studio` and send the login link, it works once in 7 days |
| Design | card designer, free parts and templates | also premium parts and templates, and you can design it |
| Guests | by hand or from a file | also by you |
| Links | the host sends them one by one | the same |

- You are a designer with the role `root`, or give another role the permission `invites` / `manage` on `/admin/roles`.
- An old premium template: open the shelf in the card designer and choose "Everybody".

| State of a link | Guests see | Data |
| --- | --- | --- |
| open | the invitation | kept |
| closed: one guest, all, or some days after the event | "This invitation is closed" | kept |
| deleted | not found | deleted |

## Limits

- Chats keep a picture they have shown already. After closing, uploaded pictures can still be opened by a person who has their exact address.
- The picture for chats is drawn when the host opens the guest list after a change.

- Until the template has a release: the modules in the `replace` lines of `go.mod` must be next to this folder.
- The Khmer texts need a check by a Khmer speaker before real use.
- Dates are in the normal calendar, not the Khmer lunar calendar.
- Gifts are written down, the app does not see payments to the KHQR.
- Who has the link of a guest can answer for this guest.
- Music: only files you are allowed to use.
- 20 invitations for each account, 2000 guests for each invitation.
- Videos: MP4 or WebM up to 20 MB, no `.mov`.
- Fonts of others: [THIRD_PARTY.md](THIRD_PARTY.md). MinIO has the license AGPL-3.0; it runs as its own program and is not changed.
