# Phase 6: Telegram commands

The Telegram bot shows the tracker's state when you are away from the dashboard.

## What it does

| Command | Answer |
|---|---|
| `/waiting` | The Contacts Waiting on you, with a WhatsApp link for each |
| `/chats` | Your latest Contacts and their state |
| `/inbox` | The count in each Inbox section, and up to 5 in-budget and 5 Link-only Listings with their post links |
| `/dashboard` | The dashboard links, for the local machine and for the VPN |
| `/help` | The command list |

## Rules

- The bot answers only the chat in `TELEGRAM_CHAT_ID`, and ignores every other chat.
- It answers only while `make run` runs. Commands sent in the last 24 hours while it was off get their answers at the next start.
- `/inbox` uses the Budget in `config.json`.
- The dashboard link opens only on the laptop that runs the tracker. On your phone, use the commands.

## Use

Send `/help` to the bot while `make run` runs. The commands also show in Telegram's `/` menu after the first run.
