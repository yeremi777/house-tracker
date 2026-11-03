# House Tracker

House Tracker finds kost and kontrakan for rent in Jakarta. It sends each approved Contact one WhatsApp Opener from your own number. It alerts you on Telegram when the owner replies.

It runs on your laptop. It collects Listings from Facebook groups, Threads, and Google Maps. You approve which Contacts get an Opener. Every Listing keeps its post link, so you can follow up by hand when a post gives no WhatsApp number.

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

1. Curation reads new posts from each Source.
2. For Facebook and Threads, an LLM keeps the rental offers and reads their house type, price, and area. Google Maps places are Listings already.
3. The Inbox shows the offers against your Budget. You approve Contacts, or follow up Link-only Listings through their post link.
4. The tracker sends each approved Contact one Opener.
5. A reply sends a Telegram alert. Telegram commands show the state when you are away from the dashboard.

## Phases

| Phase | In one line |
|---|---|
| [1. WhatsApp core](docs/phases/1-whatsapp-core.md) | Sends one Opener per Contact from your number and alerts you on every reply. |
| [2. Inbox and dashboard](docs/phases/2-inbox-and-dashboard.md) | A local page to approve Contacts by Budget and follow conversations. |
| [3. Curation](docs/phases/3-curation.md) | Reads each post once, newest first, up to a limit per Source. |
| [4. Facebook and the classifier](docs/phases/4-facebook-and-classifier.md) | Reads public groups and keeps real kost and kontrakan offers. |
| [5. Threads](docs/phases/5-threads.md) | Searches Threads by keyword. |
| [6. Telegram commands](docs/phases/6-telegram-commands.md) | `/waiting`, `/chats`, `/inbox`, `/dashboard`, and `/help` from Telegram. |
| [7. Google Maps](docs/phases/7-google-maps.md) | Searches Google Places by area. Off until a key is set. |

## Setup

Requirements: Go 1.26, a WhatsApp account, a Telegram bot, an [Apify](https://apify.com) account, and an [OpenRouter](https://openrouter.ai) key. The full guide, with daily use and fixes for common errors, is [docs/running.md](docs/running.md).

```sh
make setup                     # creates .env; fill in the keys
make pair NUMBER=08xxxxxxxxxx  # your own number; enter the code under Linked devices > Link with phone number
make run                       # curate, then send and watch; Ctrl+C stops it
```

`make` lists every command.

`tracker pair` records your existing chats, so the tracker skips those numbers.

To add a number you found yourself, use the dashboard's **Add listing** page. The Listing then waits in the Inbox for approval. `./tracker send <number> <kost|kontrakan>` queues a number directly, after `make build`.

### Environment

| Variable | For |
|---|---|
| `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` | Alerts and commands. Required: `tracker run` stops without them. |
| `SCRAPER_TOKEN` | Facebook and Threads (an Apify token) |
| `LLM_API_KEY` | The classifier (any OpenAI-compatible provider). Facebook and Threads need it too. |
| `GOOGLE_PLACES_API_KEY` | Google Maps. Leave it empty to keep Maps off. |

A Source without its keys is off, and `tracker run` logs why.

### `config.json`

| Section | Sets |
|---|---|
| `database` | The SQLite file |
| `send`, `remind` | Daily cap, gap between Openers, typing pause, send window, Queue poll interval, reminder interval and window |
| `dashboard` | Address (loopback only) and default Budget |
| `curation.limits` | New posts read per run for each Source |
| `facebook` | Public group URLs and posts per group |
| `threads` | Search keywords and posts per keyword |
| `maps` | Areas and house types to search |
| `llm` | Base URL and model of the classifier |

## Cost

| Source | Per run | Free allowance |
|---|---|---|
| Facebook, 3 groups × 10 posts | about $0.17 | Apify free plan: $5 a month |
| Threads, 2 keywords | about $0.20 (12 to 15 posts per keyword) | the same Apify credit |
| Classifier | 1 request per 5 posts with text | OpenRouter free models: 50 requests a day |
| Google Maps | one call per page of up to 20 places | 1,000 calls a month |

Facebook and Threads together cost about $0.37 a run. The free Apify credit covers about 13 runs a month, so a run every two days fits.

## Project layout

| Path | Owns |
|---|---|
| `cmd/tracker` | The `pair`, `send`, and `run` commands, the settings, and the wiring |
| `internal/tracker` | Contacts, Listings, the Inbox, the Queue, Curation, and the rules for Openers and alerts |
| `internal/whatsapp` | The WhatsApp linked device (whatsmeow) |
| `internal/social` | Facebook groups and Threads search |
| `internal/places` | Google Places search |
| `internal/llm` | Post classification through an OpenAI-compatible endpoint |
| `internal/telegram` | Telegram alerts and command polling |
| `internal/commands` | The answers to the Telegram commands |
| `internal/dashboard` | The local web dashboard |

Data lives in one SQLite file, `tracker.db`.

## Further reading

- [`ARCHITECTURE.md`](ARCHITECTURE.md): modules, seams, and the rules that always hold
- [`docs/specs/house-tracker.md`](docs/specs/house-tracker.md): goal, non-goals, and the acceptance criteria of each phase
- [`docs/adr/0001-personal-number-linked-device.md`](docs/adr/0001-personal-number-linked-device.md): why the tracker uses your personal number
- [`CONTEXT.md`](CONTEXT.md): the words this project uses, such as Listing, Contact, and Opener
