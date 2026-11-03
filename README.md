# House Tracker

House Tracker finds kost and kontrakan for rent in Jakarta. It sends each approved Contact one WhatsApp Opener from your own number, and alerts you on Telegram when the owner replies. It runs on your laptop.

## Features

- Collects rental posts from public Facebook groups, Threads keyword searches, and Google Maps.
- An LLM keeps the real kost and kontrakan offers, drops seekers and spam, and reads the house type, monthly price, and area.
- A local dashboard shows the Listings against your Budget. You approve which Contacts get an Opener.
- Sends the Opener `halo selamat <pagi|siang|sore|malam>, saya mau bertanya soal <kost|kontrakan>?` from your own WhatsApp, at most 20 a day, from 08:00 to 20:00 WIB.
- Alerts you on Telegram on every reply while it runs; `/waiting` shows who is Waiting on you.
- Answers `/waiting`, `/chats`, `/inbox`, `/curation`, `/add`, and `/dashboard` on Telegram when you are away from the dashboard: `/inbox` has a Queue button per number, `/curation` has buttons to switch Sources and to Curate now, and `/add` adds a listing step by step.
- Keeps the post link of every Listing. A post with no WhatsApp number becomes a Link-only Listing that you follow up by hand.

## How it works

```
 Facebook groups ─┐
 Threads search ──┴─> Curation ─> LLM classifier ─┐
 Google Maps ───────> Curation ───────────────────┼─> Inbox ─> you approve ─> Queue ─> Opener on WhatsApp
 Add listing (dashboard) ─────────────────────────┘    │                                 (08:00-20:00 WIB)
                                                       │                                       │
                                no WhatsApp number ────┘                                 owner replies
                                you open the post link                                         │
                                                                         Telegram alert + live dashboard
```

## Quick start

Requirements: Go 1.26, a WhatsApp account, a Telegram bot, an [Apify](https://apify.com) account, and an [OpenRouter](https://openrouter.ai) key.

```sh
make setup                     # creates .env; fill in the keys
make pair NUMBER=08xxxxxxxxxx  # your own number; enter the code under Linked devices > Link a device > Link with phone number instead
make run                       # send and watch; /curation on Telegram curates; Ctrl+C stops it
```

Open `http://127.0.0.1:8080` on the laptop, or `http://10.10.0.39:8080` from any other device on the same VPN, while it runs. `make` lists every command.

## Cost

| Source | Per run | Free allowance |
|---|---|---|
| Facebook, 3 groups × 10 posts | about $0.17 | Apify free plan: $5 a month |
| Threads, 2 keywords | about $0.20 | the same Apify credit |
| Classifier | 1 request per 5 posts | OpenRouter free models: 50 requests a day |
| Google Maps | one call per page of up to 20 places | 1,000 calls a month |

The free Apify credit covers about 13 runs a month, so a run every two to three days fits.

## Docs

- [Running guide](docs/running.md): setup, settings, daily use, and fixes for common errors
- [Phases](docs/phases/): what each part of the tracker does, one page each
- [Architecture](ARCHITECTURE.md): modules, seams, and the rules that always hold
- [Glossary](CONTEXT.md): the words this project uses, such as Listing, Contact, and Opener
