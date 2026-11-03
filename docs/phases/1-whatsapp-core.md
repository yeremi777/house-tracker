# Phase 1: WhatsApp core

The tracker sends each Contact one Opener from your own WhatsApp number and tells you when they reply.

## What it does

- Links your number as a WhatsApp device, the same way WhatsApp Web does.
- Sends the Opener `halo selamat <pagi|siang|sore|malam>, saya mau bertanya soal <kost|kontrakan>?`. The greeting follows the WIB hour at the moment of sending.
- Shows "typing..." for a few seconds before each Opener.
- Records every message with a Contact, also the ones you send from your phone.
- Tracks a landlord you chat by hand: when a number with a Listing exchanges a message with you, it becomes a Contact marked "by you", with no Opener. Messages from before it had a Listing join its conversation.
- Saves shared locations and Google Maps links from replies.
- Sends a Telegram alert for each reply.
- Sends one line asking you to check `/waiting` when owners replied while the tracker was off and still wait on you.

## Rules

- One Opener per number, ever. A number you already chat with never gets one.
- A chat with a number that has no Listing, such as a friend, is never tracked.
- At most 20 Openers a day, 1 to 3 minutes apart, from 08:00 to 20:00 WIB.
- The tracker never marks a message as read, so your phone still shows replies as unread.
- When WhatsApp logs the device out, the tracker sends an alert and stops.

## Use

```sh
make pair NUMBER=08xxxxxxxxxx   # once; enter the code on your phone
make run
```

Settings: `send` in `config.json`. Why the tracker uses your personal number: [ADR 0001](../adr/0001-personal-number-linked-device.md).
