# Running House Tracker

## First-time setup

1. **Telegram bot.** In Telegram, message @BotFather, send `/newbot`, and copy the token. Send your new bot any message. Get your chat id from @userinfobot.
2. **Apify.** Sign up at console.apify.com. Copy the token from Settings > API & Integrations. The free plan needs no card.
3. **OpenRouter.** Create a key at openrouter.ai/keys. Under Settings > Privacy, allow the providers of free models.
4. **Keys.** Run `make setup`, then fill in `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID`, `SCRAPER_TOKEN`, and `LLM_API_KEY` in `.env`. Leave `GOOGLE_PLACES_API_KEY` empty; [Phase 7](phases/7-google-maps.md) says how to get one.
5. **Settings.** In `config.json`, check `facebook.groups`, `threads.keywords`, and `dashboard.budget`.
6. **Link WhatsApp.**
   ```sh
   make pair NUMBER=08xxxxxxxxxx
   ```
   On your phone, open WhatsApp > Linked devices > Link a device > Link with phone number instead, and enter the code. Wait for `Linked.`. It takes up to a few minutes, because the tracker records your existing chats first.

## Settings

`.env` holds the keys:

| Variable | For |
|---|---|
| `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID` | Alerts and commands. Required: the tracker stops without them. |
| `SCRAPER_TOKEN` | Facebook and Threads (an Apify token) |
| `LLM_API_KEY` | The classifier (any OpenAI-compatible provider). Facebook and Threads need it too. |
| `GOOGLE_PLACES_API_KEY` | Google Maps. Leave it empty to keep Maps off. |

A Source without its keys shows as unavailable on the Curation page and in `/curation`, with what it lacks.

`config.json` holds the rest:

| Section | Sets |
|---|---|
| `database` | The SQLite file |
| `send` | Daily cap, gap between Openers, typing pause, send window, Queue poll interval |
| `dashboard` | Addresses (loopback or private IPs, such as `127.0.0.1` and the VPN IP) and default Budget. An address that is down at start, such as the VPN IP while the VPN is off, opens once it comes up; at least one must be up at start. |
| `curation.limits` | New posts read per Curation for each Source |
| `curation.max_age` | The oldest post a Curation reads, such as `72h`; Facebook also fetches only posts newer than each group's last fetch |
| `facebook` | Public group URLs and posts per group |
| `threads` | Search keywords and posts per keyword |
| `maps` | Areas and house types to search |
| `llm` | Base URL and model of the classifier |

## Each run

1. Start the tracker. `make run` builds it, loads `.env`, and keeps the Mac awake, because a sleeping laptop sends nothing and misses alerts.
   ```sh
   make run
   ```
2. Read the log until `connected to whatsapp` shows. Nothing is fetched yet: a Curation runs only when you ask for it.
3. Curate when you want new Listings. On the dashboard's **Curation** page, turn Sources on and press **Curate now**. On Telegram, `/curation` shows each Source switch with buttons such as **Facebook: turn on** and **Curate now**. A `Curation done` message follows with one line per Source, such as `• facebook: 30 fetched, 8 new, 2 listings, 1 link-only, 4 older than 72h`.
4. Open `http://127.0.0.1:8080` on the laptop, or `http://10.10.0.39:8080` from any other device on the same VPN.
   - **Inbox**: tick the numbers to message and press **Queue selected**. For the Link-only Listings under No WhatsApp number, open the post link, follow up yourself, and press **Done**.
   - **Conversations**: replies and the post link of each Contact.
   - **Add listing**: a number you found yourself goes to the Inbox. `./tracker send <number> <kost|kontrakan>` queues it directly, after `make build`.
5. Away from the laptop, send `/waiting`, `/chats`, or `/inbox` to your bot. Under `/inbox`, **Queue** asks first, then queues the number. `/add` adds a number you found yourself, step by step.
6. Stop with Ctrl+C. The Queue keeps its Contacts until the next run.

Only a Curation spends Apify credit, and only for the Sources switched on. To read fewer posts per Curation, lower `curation.limits` in `config.json`.

## When something goes wrong

| Log line or alert | Meaning | Fix |
|---|---|---|
| `telegram bot token is required`, or `/curation` shows `facebook: unavailable (SCRAPER_TOKEN is not set)` | A key is missing in `.env` | Fill it in, then `make run` again |
| `not linked; run tracker pair <your number> first` | WhatsApp is not linked | Run `make pair NUMBER=08xxxxxxxxxx` |
| `whatsapp session logged out`, and a Telegram alert | The device was removed on your phone | Run `make pair NUMBER=08xxxxxxxxxx` again |
| `already linked; to pair again, ...` | An old link is still stored | Log the device out on your phone, run `make run` once, then pair |
| `another process connected with this session` | Two trackers run at once | Stop the other one |
| `classifier failed, N posts wait unclassified` in `Curation done` | The free model is busy or rate-limited | Nothing is lost: the next Curation reads them again. If it keeps failing, set another free model in `llm.model` |
| `stopped early: ... apify 402 ...` in `Curation done` | The monthly Apify credit is used up | Wait for the monthly reset, or lower `curation.limits` |
| `send opener: ...` | One Opener failed to send | The Contact stays in the Queue and is tried again |
