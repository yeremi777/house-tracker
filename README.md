# House Tracker

House Tracker finds kost and kontrakan for rent in Jakarta, sends each owner one WhatsApp opening message from your own number, and alerts you on Telegram whenever an owner replies, so no reply goes unanswered.

You run it on your laptop. It collects listings from Facebook groups and Threads, lets you approve which owners to message, sends the openers at a human pace, and keeps every listing's post link so you can follow up by hand when there is no WhatsApp number.

## How it works

```
 Facebook groups ─┐                                  ┌─> Inbox: in budget / price unknown ──> you approve ──> Queue
 Threads search ──┼─> Curation ─> LLM classifier ────┤                                                          │
 Google Maps ─────┤   (new posts    (offer, seeker,  └─> Inbox: no WhatsApp number ──> you open the post link   │
 manual entry ────┘    only)         price, area)                                                               v
                                                                         WhatsApp (your number) <── Opener, 08:00-20:00 WIB
                                                                                 │
                                                       owner replies ────────────┴──> Telegram alert + live dashboard
```

1. **Curation.** Every `tracker run` reads the newest posts from each Source and skips posts it has already seen.
2. **Classification.** An LLM reads each post with text. It keeps rental offers, drops seekers and spam, and reads house type, monthly price (`1,3jt` → `1300000`), area, and the owner's number. Apartments, hotels, and hourly rooms are dropped.
3. **Inbox.** The dashboard lists the offers against your budget. Offers with a WhatsApp number wait for your approval. Offers without one show their post link, for you to follow up yourself.
4. **Opener.** Approved owners receive one message, `halo selamat <pagi|siang|sore|malam>, saya mau bertanya soal <kost|kontrakan>?`, with the greeting set by the WIB hour and the house type set by the post.
5. **Replies.** Every reply sends a Telegram alert. A reminder repeats every 30 minutes while an owner waits on you. Replies that arrive while the tracker is off come as one summary when it starts.
6. **Telegram commands.** `/waiting`, `/chats`, and `/inbox` answer from Telegram while the tracker runs.

## Phases

| Phase | In one line |
|---|---|
| [1. WhatsApp core](docs/phases/1-whatsapp-core.md) | Sends one Opener per owner from your number and alerts you on every reply. |
| [2. Inbox and dashboard](docs/phases/2-inbox-and-dashboard.md) | A local page to approve owners by budget and follow conversations. |
| [3. Curation](docs/phases/3-curation.md) | Reads only new posts each run, up to a limit per Source. |
| [4. Facebook and the classifier](docs/phases/4-facebook-and-classifier.md) | Reads public groups and keeps real kost and kontrakan offers. |
| [5. Threads](docs/phases/5-threads.md) | Searches Threads by keyword. |
| [6. Google Maps](docs/phases/6-google-maps.md) | Searches Google Places by area; off until a key is set. |
| [7. Telegram commands](docs/phases/7-telegram-commands.md) | `/waiting`, `/chats`, `/inbox`, `/dashboard` from Telegram. |

## Setup

Requirements: Go 1.26, a WhatsApp account, a Telegram bot, an [Apify](https://apify.com) account, and an [OpenRouter](https://openrouter.ai) key. The Apify free plan and OpenRouter free models cover normal use.

```sh
cp .env.example .env           # fill in the keys
go build -o tracker ./cmd/tracker
set -a; . ./.env; set +a
./tracker pair 08xxxxxxxxxx    # your own number; enter the code under Linked devices > Link with phone number
./tracker run                  # curate, then send and watch; Ctrl+C stops it
```

To queue a number you found yourself, use the dashboard's **Add listing** page, or `./tracker send <number> <kost|kontrakan>`.

`tracker pair` returns after WhatsApp sends your chat history, so the tracker never opens a chat you already have.

### Environment

| Variable | For |
|---|---|
| `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` | Alerts |
| `SCRAPER_TOKEN` | Facebook and Threads |
| `LLM_API_KEY` | The classifier (any OpenAI-compatible provider) |
| `GOOGLE_PLACES_API_KEY` | Google Maps |

A Source without its key is off, and `tracker run` logs why.

### `config.json`

| Section | Sets |
|---|---|
| `send`, `remind` | Daily cap, gap between Openers, send window, reminder interval |
| `dashboard` | Address (loopback only) and default budget |
| `curation.limits` | New posts read per run for each Source; `--limit fb=10,threads=10` overrides it |
| `facebook` | Public group URLs and posts per group |
| `threads` | Search keywords and posts per keyword |
| `maps` | Areas and house types to search |
| `llm` | Base URL and model of the classifier |

## Cost

| Source | Per run | Free allowance |
|---|---|---|
| Facebook, 3 groups × 10 posts | about $0.17 | Apify free plan: $5 a month |
| Threads, 2 keywords | about $0.19 (the actor returns 12 to 15 posts per keyword) | same Apify credit |
| Classifier | 1 request per 10 posts with text | OpenRouter free models: 50 requests a day |
| Google Maps | up to 5 calls | 1,000 calls a month |

With Facebook and Threads on, the free Apify credit covers about 13 runs a month, so a run every two days fits.

## Project layout

| Path | Owns |
|---|---|
| `cmd/tracker` | The `pair` and `run` commands, settings, and wiring |
| `internal/tracker` | Contacts, Listings, the Inbox, the Queue, Curation, and the sending and alert rules |
| `internal/whatsapp` | The WhatsApp linked device (whatsmeow) |
| `internal/social` | Facebook groups and Threads search |
| `internal/places` | Google Places search |
| `internal/llm` | Post classification through an OpenAI-compatible endpoint |
| `internal/telegram` | Telegram alerts and command polling |
| `internal/commands` | The answers to `/waiting`, `/chats`, `/inbox`, `/dashboard`, and `/help` |
| `internal/dashboard` | The local web dashboard |

Data lives in one SQLite file, `tracker.db`.

## Further reading

- [`docs/specs/house-tracker.md`](docs/specs/house-tracker.md): goal, non-goals, and the acceptance criteria of each phase
- [`docs/adr/0001-personal-number-linked-device.md`](docs/adr/0001-personal-number-linked-device.md): why the tracker uses your personal number
- [`CONTEXT.md`](CONTEXT.md): the words this project uses, such as Listing, Contact, and Opener
