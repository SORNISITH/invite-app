# invite-app: Online invitations with a guest list

Make invitations in Khmer and English for weddings, birthdays and other events. Every guest gets a link and a QR with their own name, opens an envelope and answers on the phone. Users design the card by themselves, plan ceremonies and tables, and see who has opened the invitation. Premium customers pay by KHQR and get help from your studio. Printed cards can be ordered in the print shop that is inside.

![A card from the empty start to the finished invitation](screenshot.png)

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

### Change a setting

- `app.config`, or http://localhost:8080/settings-dev: titles, limits and more, then start the app again.
- `make settings`: shows every setting for `app.config`, its value now and what it does.
- Another value online: `{"online": {"file-api": {"MaxFiles": 500}}}` in `app.config`.
- `make check`: says what is wrong in `app.config` and missing in `.env` before you go online.

### Config

| Variable | Purpose | Default |
| --- | --- | --- |
| `APP_NAME` | name of the app | `My invitations` |
| `ADMIN_EMAILS` / `ADMIN_PASSWORD` | owner account, change it before the first start | `owner@example.com` / random |
| `TZ` | time of your country | `Asia/Phnom_Penh` |
| `PRINT_CURRENCY` | `USD` in cents or `KHR` in riel, for the prices in `shop.go` | `USD` |
| `TRY_PER_DAY` | tests without an account in one day, `0` = off | `200` |
| `PREMIUM_PRICE` | price of premium for one invitation in US dollars: `19.90` | required with KHQR |
| `KHQR_ACCOUNT` `KHQR_NAME` or `KHQR_QR`, `BAKONG_TOKEN` | payments for premium, see `khqr-api` | off, you switch premium on in `/studio` |
| `DATABASE_URL` | PostgreSQL; empty = SQLite in `DATA_DIR` | made by `make setup` |
| `S3_*` | MinIO, Amazon S3 or Cloudflare R2; empty `S3_ENDPOINT` = folder in `DATA_DIR` | made by `make setup` |
| `SMTP_*` | email server | log only; required online |
| `ALERT_EMAIL` | gets app errors | off |
| `PHONE_LOGIN` / `HUMAN_CHECK` | `true` = login by phone number, free with `TELEGRAM_BOT_TOKEN` / task for the browser before sign-up | off / on when online |
| `WHATSAPP_*` `TELEGRAM_GATEWAY_TOKEN` | paid codes for the phone login | off |
| `DOMAIN` | your domain | required online |

## Custom

| File | Change |
| --- | --- |
| `texts.go` | fixed words in Khmer, colors of the days |
| `web/invite.html` `web/invite.css` | envelope, designs `silk` `photo` `line` `party`, printed card |
| `cards.go` | first card of the designer, titles of the columns for the import |
| `plans.go` | limits for free invitations and tests, reminders, payment for premium |
| `tables.go` | ceremonies and tables |
| `studio.go` | premium customers |
| `web/guests.js` | sending the links, picture for chats |
| `web/app.css` | pages of the host |
| `shop.go` | products and prices of the print shop |
| `invite.go` | events and guests; a new field with a `db` tag becomes a column |

## Commands

| Command | Does |
| --- | --- |
| `make run` | starts everything |
| `make dev` | like `make run`, and starts again after every change, also in the modules |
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
| `POST` | `/i/:code/seen` | the guest has opened the envelope |
| `GET` | `/i/:code/event.ics` `/i/:code/preview.png` | calendar file and picture of one guest |
| `GET` `POST` | `/try` | test without an account |
| `GET` `POST` | `/events/:id/tables` | tables |
| `POST` | `/events/:id/premium` | payment page for premium |
| `GET` | `/khqr/admin` | payments, for the permission `payments` / `manage` |
| `GET` `POST` | `/studio` | premium customers and their login links |
| `GET` | `/e/:id/preview.png` | simple picture for chats |
| `GET` | `/events/:id/guests.csv` `/events/:id/card` | table, card for the printer |
| `GET` `POST` | `/door/:secret` `/in/:code` | entrance: search or scan, save people and gift |
| `GET` | `/print` `/print/order` `/print/admin` | print shop |

## Test, normal and premium

| | Test without an account | Normal | Premium |
| --- | --- | --- | --- |
| People | 1 | 5 on all invitations of the account together | 2000 guests for each invitation |
| Ends | after 24 hours, an account keeps it | never | never |
| Link without a name `/e/:id`, QR on printed cards | only for the host | only for the host | for everybody |
| Uploads | none | 30 files | 200 files |
| Map link | none | Google Maps, Apple Maps, OpenStreetMap | any `https://` |
| Starts | `/try` | makes an account | pays by KHQR, or you add the email on `/studio` and send the login link, it works once in 7 days |
| Design | card designer, free parts and templates | card designer, free parts and templates | also premium parts and templates, and you can design it |
| Guests | by hand | by hand or from a file | also by you |
| Links | the host sends the link | the host sends them one by one | the same |

- You are a designer with the role `root`, or give another role the permission `invites` / `manage` on `/admin/roles`.
- An old premium template: open the shelf in the card designer and choose "Everybody".

| Against automatic use | Limit |
| --- | --- |
| Test | the browser solves a small task, one task gives one test |
| Tests of one network | 3 a day |
| Tests of the whole app | `TRY_PER_DAY` |
| Free people of one network | 60 a day |
| New links of one account | 20 in 30 days, deleted ones count too |
| Links | 26 random letters and numbers, wrong ones block the visitor after 300 errors |

## Ceremonies, tables, reminders

```text
# Morning | ពេលព្រឹក | Home of the bride | 2027-01-30
07:30 | Procession | ពិធីហែជំនូន
# Evening | ពេលល្ងាច
17:00 | Dinner | ពិសាភោជនាហារ
```

- Two or more headings with `#` in the program are ceremonies. Choose them when you add guests, or later with "Ceremonies".
- A guest sees only the own ceremonies, with their time and place, also in the calendar file. No choice = all.
- Tables: write the numbers, or press "Give everybody a table". Guests who said yes and helpers at the entrance see the table.
- Seen: the guest has tapped the envelope. A chat that only loads the picture does not count.
- Remind: one day after the link, the guest list shows who has not answered. 7 days before the event the host gets one email.

| State of a link | Guests see | Data |
| --- | --- | --- |
| open | the invitation | kept |
| closed: one guest, all, or some days after the event | "This invitation is closed" | kept |
| deleted | not found | deleted |

## Limits

- Chats keep a picture they have shown already. After closing, uploaded pictures can still be opened by a person who has their exact address.
- The picture for chats is drawn when the host opens the guest list after a change.
- Copy of the backups in another place: set `BACKUP_S3_*` and `BACKUP_PASSWORD` in `.env`. Read a copy: `openssl enc -d -aes-256-cbc -pbkdf2 -pass env:BACKUP_PASSWORD -in x.sql.gz.enc -out x.sql.gz`.
- Without the other modules next to this folder: `sed -i '/=> \.\.\//d' go.mod && go mod tidy`, then Go downloads the released versions.
- The Khmer texts need a check by a Khmer speaker before real use.
- Dates are in the normal calendar, not the Khmer lunar calendar.
- Gifts are written down, the app does not see payments to the KHQR.
- Who has the link of a guest can answer for this guest.
- Music: only files you are allowed to use.
- 20 invitations for each account.
- A person with many email addresses can make many free accounts. `HUMAN_CHECK` makes that slow, not impossible.
- A guest answers once for all own ceremonies. One table for each guest.
- "End premium" does not send money back. An invitation keeps the guests it has.
- Videos: MP4 or WebM up to 20 MB, no `.mov`.
- Fonts of others: [THIRD_PARTY.md](THIRD_PARTY.md). MinIO has the license AGPL-3.0; it runs as its own program and is not changed.

## License

| Use | Allowed |
| --- | --- |
| Learning, testing, private projects, schools, charities | yes: [PolyForm Noncommercial 1.0.0](LICENSE) |
| Selling it, or using it for a business | only with a paid license: open an issue at <https://github.com/SORNISITH/invite-app/issues> |

- The modules from `github.com/SORNISITH` in `go.mod` keep their own license.
- The fonts keep their own license: [THIRD_PARTY.md](THIRD_PARTY.md).
