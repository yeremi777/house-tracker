# Phase 1: WhatsApp core

The tracker sends each owner one opening message from your own WhatsApp number and tells you when they reply.

## What it does

- Links your number as a WhatsApp device, the same way WhatsApp Web does.
- Sends the Opener `halo selamat <pagi|siang|sore|malam>, saya mau bertanya soal <kost|kontrakan>?`. The greeting follows the WIB hour at the moment of sending.
- Shows "typing..." for a few seconds before each Opener.
- Records every message with a Contact, including the ones you send from your phone.
- Saves shared locations and Google Maps links from replies.
- Sends a Telegram alert for each reply, and a reminder every 30 minutes while an owner waits on you.
- Sends one summary for the replies that came while the tracker was off.

## Rules

- One Opener per number, ever. A number you already chat with never gets one.
- At most 20 Openers a day, 1 to 3 minutes apart, from 08:00 to 20:00 WIB.
- The tracker never marks a message as read, so your phone still shows replies as unread.
- When WhatsApp logs the device out, the tracker sends an alert and stops.

## Use

```sh
./tracker pair 08xxxxxxxxxx   # once; enter the code on your phone
./tracker run
```

Settings: `send` and `remind` in `config.json`. Why it uses your personal number: [ADR 0001](../adr/0001-personal-number-linked-device.md).
