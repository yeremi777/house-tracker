# Phase 7: Telegram commands

Check the tracker from Telegram when you are away from the dashboard.

## Commands

| Command | Answer |
|---|---|
| `/waiting` | Owners waiting for your reply, with a WhatsApp link for each |
| `/chats` | Your latest Contacts and their state |
| `/inbox` | How many listings wait in each Inbox section, the cheapest in budget, and the ones without WhatsApp, with post links |
| `/dashboard` | The dashboard link |
| `/help` | The command list |

## Rules

- The bot answers only the chat in `TELEGRAM_CHAT_ID`, and ignores every other chat.
- It answers only while `./tracker run` runs.
- The dashboard link opens only on the laptop that runs the tracker, such as in Telegram Desktop there. On your phone, use the commands.
- The command menu shows in Telegram's `/` menu after the first run.
