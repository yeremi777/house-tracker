# Phase 2: Inbox and dashboard

A local web page where you choose which owners get an Opener.

## What it does

- **Inbox**: listings that wait for your approval, in three sections:
  - **In budget**: the cheapest listing of each number is at or under your budget.
  - **Price unknown**: the post gives no monthly price.
  - **No WhatsApp number**: follow these up yourself through the post link, then press **Done**.
- **Queue selected** moves the checked numbers to the Queue. The tracker sends their Openers under the Phase 1 rules.
- **Add listing**: a form for a number you found yourself, such as on a "terima kost" sign.
- **Conversations**: every Contact, with the ones waiting on you first. Each page shows the listings with their post links, the messages, and the locations, and updates live.

## Rules

- The dashboard listens on `127.0.0.1` only. It opens on the laptop that runs the tracker, nowhere else.
- Changing the budget on the page changes the Inbox at once. Nothing is fetched again.
- Approved numbers stay in the Queue when the tracker stops and are sent after the next start.

## Use

Open `http://127.0.0.1:8080` while `./tracker run` runs. Settings: `dashboard` in `config.json` (address and default budget).
