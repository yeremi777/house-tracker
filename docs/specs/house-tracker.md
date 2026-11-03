# house-tracker

## Goal
A Go service, started by hand on the operator's laptop, that curates kost and kontrakan Listings in Jakarta from Google Maps, public Facebook groups, and Threads, sends one approved Opener per Contact from the operator's own WhatsApp number, and alerts the operator on Telegram whenever a Contact is Waiting on you.

## Non-goals
- No WhatsApp Business Cloud API (see `docs/adr/0001-personal-number-linked-device.md`).
- No Mamikos Source.
- No message from the service other than the Opener: no follow-ups, no auto-replies, no read receipts.
- No Opener without the operator's approval in the Inbox.
- No scheduler or background daemon: nothing runs while the operator has not started the service.
- No dashboard reachable beyond the laptop and its VPN, and no dashboard login.
- No second language in the codebase; Go only.
- No paid LLM required; the default configuration runs on a free tier.

## Phases
1. **WhatsApp core**: `tracker pair`, `tracker send <phone> <kost|kontrakan>`, and `tracker run` link the account, send a rate-limited Opener, record every message in SQLite, and alert on Telegram; ends when AC-1 to AC-12, AC-38, and AC-39 pass and the demo works against a second phone.
2. **Inbox and dashboard**: a manual Source, the Inbox with Budget filter, the persistent Queue, and live conversation views; ends when AC-13 to AC-18 pass.
3. **Curation**: Source items, skip-seen, per-Source limits with the depth ceiling, and repeated posts read once; ends when AC-19 to AC-21, AC-23, and AC-37 pass.
4. **Extraction and Facebook**: regex phones, batched LLM classification, link-only Listings, and the Apify Facebook Source; ends when AC-24 to AC-30, AC-32, and AC-33 pass.
5. **Threads**: the Apify Threads Source, built against an actor whose output a test run with the operator's token confirmed; ends when AC-31 passes.
6. **Telegram commands**: the bot answers the operator's commands while the tracker runs; ends when AC-34 to AC-36 pass.
7. **Google Maps**: the Places Source, on only when `GOOGLE_PLACES_API_KEY` is set; ends when AC-22 passes against a live Text Search.

## Acceptance criteria

### WhatsApp core
- AC-1: The Opener text is exactly `halo selamat <pagi|siang|sore|malam>, saya mau bertanya soal <kost|kontrakan>?`, with `pagi` before 11:00, `siang` from 11:00, `sore` from 15:00, and `malam` from 18:00 Asia/Jakarta, chosen at send time.
- AC-2: Indonesian numbers written as `08…`, `628…`, `+62 8…`, or with spaces, dots, or dashes normalize to one E.164 form (`+628…`); anything else is rejected with an error.
- AC-3: A Contact that already received an Opener, or already has chat history with the account, never receives another one; the attempt is reported, not silent.
- AC-4: A number that is not on WhatsApp is marked `not_on_wa` and receives nothing.
- AC-5: Openers go out only between 08:00 and 20:00 Asia/Jakarta, at most the configured daily cap (default 20), with a random gap inside the configured range (default 60–180 s), each preceded by a typing indicator.
- AC-6: Every incoming and outgoing message of a Contact, including those the operator sends from the phone, is stored with its WhatsApp message id; a repeated delivery of the same id stores nothing new.
- AC-7: A Contact is Waiting on you exactly when its latest stored message is incoming.
- AC-8: A WhatsApp location message, or a reply containing a `maps.app.goo.gl`, `goo.gl/maps`, or `google.com/maps` link, stores a location for that Contact.
- AC-9: The service never marks a message as read.
- AC-10: An incoming message from a Contact sends one Telegram message with the Contact's name, the reply text, and a `wa.me` link; replies delivered while the service was off send one summary message on start instead.
- AC-11: While a Contact stays Waiting on you, a Telegram reminder repeats every configured interval (default 30 min), only between 08:00 and 21:00 Asia/Jakarta.
- AC-12: A logout or lost WhatsApp session sends a Telegram alert and exits with a non-zero status.
- AC-38: A message in either direction with a number that has a Listing and is not a Contact makes it a Contact with status `sent` and `reached_by` `you`, with no Opener; its replies are alerted like any Contact's, and a number with no Listing stays a known chat.
- AC-39: After each Curation, every known chat whose number has a Listing becomes a Contact reached by you, and a Listing added by hand for a known chat makes it one at once; the conversation list and `/chats` mark these Contacts "by you".

### Inbox and dashboard
- AC-13: The dashboard listens on a loopback or private IP only, such as the VPN IP; never on all interfaces or a public IP.
- AC-14: The manual Source creates a Contact and Listing from a phone number, house type, optional price, and note.
- AC-15: The Inbox lists Contacts not yet queued, with Listings at or under the Budget first, unknown-price Listings in their own section, and over-Budget Listings hidden; a price range counts as its lower end.
- AC-16: Changing the Budget changes which Contacts the Inbox shows without a new Curation.
- AC-17: Approved Contacts stay in the Queue across a restart and are sent under AC-5 after it.
- AC-18: The conversation view updates over Server-Sent Events when a message arrives, without a page reload.

### Curation
- AC-19: `tracker run` starts a Curation over every enabled Source before connecting the Queue, taking up to the per-Source limit given by `--limit` (for example `facebook=30,threads=30,maps=20`).
- AC-20: Every fetched Source item is stored once by `(source, external_id)` with its outcome (`listing`, `seeker`, `other`, `no_phone`, `unclassified`); a seen Source item is skipped on every later Curation.
- AC-21: A Curation takes unseen Source items newest first and keeps fetching older ones until it reaches the per-Source limit of unseen items or the depth ceiling (default 5 × limit fetched), whichever comes first.
- AC-23: One phone number found on several Sources is one Contact with several Listings; a Listing with the same number, house type, and price as an open Listing is not added again.
- AC-37: A post whose text matches a post already read, ignoring case, spacing, punctuation, emoji, and links, is recorded as seen without going to the LLM and without a new Listing, in any Source, and does not count toward the limit.

### Extraction and social Sources
- AC-24: A post with no text is stored as `no_phone` and never sent to the LLM; a post with text and no phone number is classified like any other post.
- AC-25: Posts with text go to the LLM in batches of at most 5, through an OpenAI-compatible `/chat/completions` endpoint whose base URL, key, and model are configuration.
- AC-26: The LLM result labels each post `offer`, `seeker`, or `other`, and gives house type, monthly price in rupiah (`1.3jt` → `1300000`), area, and, when a post has several numbers, which one is the owner's; apartments, hotels, guest houses, and rooms rented by the hour or night are `other`; a post that does not say kost or kontrakan is read as kost.
- AC-27: A Seeker post or `other` post never reaches the Inbox.
- AC-28: An LLM response that is not valid JSON for the schema, or an HTTP 429 or other error, marks the affected posts `unclassified` and shows them in the Inbox with their raw text; each run first sends the unclassified Listings to the LLM again.
- AC-29: A daily or weekly price is stored as unknown price; a yearly price counts as one twelfth a month, and a six-month price as one sixth.
- AC-32: An offer post with no WhatsApp number becomes a link-only Listing, shown in the Inbox section "No WhatsApp number" with its post link under the same Budget rules, until the operator marks it done.
- AC-33: Every Listing with a post link shows that link in the Inbox and on its Contact's conversation page.
- AC-30: The Apify Facebook Source reads the newest posts of each configured public group in one actor run per Curation, keyed by Facebook post id, and never pages past them, so each run costs at most the configured posts per group.

### Threads
- AC-31: The Apify Threads Source reads posts for the configured keywords, keyed by Threads post id.

### Telegram commands
- AC-34: While `tracker run` runs, the Telegram bot answers `/waiting`, `/chats`, `/inbox`, `/dashboard`, and `/help` from the configured chat only, ignores every other chat, and sets these commands as its menu.
- AC-35: `/waiting` lists the Contacts Waiting on you with a `wa.me` link each; `/chats` lists the latest Contacts with their state; `/inbox` gives the count of each Inbox section and the in-budget and link-only Listings with their post links.
- AC-36: `/dashboard` lists each dashboard address on its own line with who can open it, the local machine or other devices over the VPN; any other text gets the command list.

### Google Maps
- AC-22: The Places Source turns a Text Search for each configured area and house type into Listings with the place's phone number and Maps link, keyed by `place_id`.

## Verification
go build ./...
go vet ./...
go test ./...
! grep -rn "MarkRead" --include=*.go .
Demo: `tracker pair`, then `tracker send <second-phone> kost`, reply from the second phone with text and a shared location, and watch the Telegram alert, the stored messages, and the stored location; stop the service, reply again, start it, and watch the single summary alert.
