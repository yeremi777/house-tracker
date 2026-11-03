# Running House Tracker

## First-time setup

1. **Telegram bot.** In Telegram, message @BotFather, send `/newbot`, and copy the token. Send your new bot any message. Get your chat id from @userinfobot.
2. **Apify.** Sign up at console.apify.com. Copy the token from Settings > API & Integrations. The free plan needs no card.
3. **OpenRouter.** Create a key at openrouter.ai/keys. Under Settings > Privacy, allow the providers of free models.
4. **Keys.** Copy `.env.example` to `.env` and fill in `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID`, `SCRAPER_TOKEN`, and `LLM_API_KEY`. Leave `GOOGLE_PLACES_API_KEY` empty.
5. **Settings.** In `config.json`, check `facebook.groups`, `threads.keywords`, and `dashboard.budget`.
6. **Build.**
   ```sh
   go build -o tracker ./cmd/tracker
   ```
7. **Link WhatsApp.**
   ```sh
   set -a; . ./.env; set +a
   ./tracker pair 08xxxxxxxxxx
   ```
   On your phone, open WhatsApp > Linked devices > Link a device > Link with phone number instead, and enter the code. Wait for `Linked.`. It takes up to a few minutes, because the tracker records your existing chats first.

## Each run

1. Start the tracker. `caffeinate -i` keeps the Mac awake, because a sleeping laptop sends nothing and misses alerts.
   ```sh
   set -a; . ./.env; set +a
   caffeinate -i ./tracker run
   ```
2. Read the log. Each Source logs one line, such as `curation fb: 30 fetched, 8 new, 2 listings, 1 link-only, 0 unclassified`. Then `connected to whatsapp` shows.
3. Open `http://127.0.0.1:8080`.
   - **Inbox**: tick the numbers to message and press **Queue selected**. For the No WhatsApp number section, open the post link, follow up yourself, and press **Done**.
   - **Conversations**: replies and the post link of each Contact.
4. Away from the laptop, send `/waiting`, `/chats`, or `/inbox` to your bot.
5. Stop with Ctrl+C. The Queue keeps its Contacts until the next run.

A run every two days stays inside the free Apify credit. For a cheaper run, read fewer posts:

```sh
./tracker run --limit fb=10,threads=10
```

## When something goes wrong

| Log line or alert | Meaning | Fix |
|---|---|---|
| `telegram bot token is required` or `fb source off: SCRAPER_TOKEN is not set` | `.env` is not loaded | Run `set -a; . ./.env; set +a` in the same terminal |
| `not linked; run tracker pair <your number> first` | WhatsApp is not linked | Run `./tracker pair 08xxxxxxxxxx` |
| `whatsapp session logged out`, and a Telegram alert | The device was removed on your phone | Run `./tracker pair 08xxxxxxxxxx` again |
| `already linked; to pair again, ...` | An old link is still stored | Log the device out on your phone, run `./tracker run` once, then pair |
| `another process connected with this session` | Two trackers run at once | Stop the other one |
| `classifier failed, so its posts are unclassified in the inbox` | The free model is busy or rate-limited | Nothing is lost: the next run reads them again. If it keeps failing, set another free model in `llm.model` |
| `apify 402 ...` | The monthly Apify credit is used up | Wait for the monthly reset, or lower `--limit` |
| `send opener: ...` | One Opener failed to send | The Contact stays in the Queue and is tried again |
