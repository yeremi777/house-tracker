# chat-before-listing

## Goal
A chat the operator starts by hand before the number has a Listing keeps its messages, and they join the Contact's conversation once the Listing is added.

## Non-goals
- No request to WhatsApp for older history; chats from before this change stay as they are.
- No change to Contacts that exist already, to the Opener, or to the Queue.
- No migration of existing tables; the one new table is created at start.
- No Telegram alert for a message sent before the number had a Listing.

## Acceptance criteria
- AC-1: A one-to-one message with a number that has no Listing is stored, sent or received, once per message id, with its shared location and the sender's WhatsApp name; it shows in no conversation while the number has no Listing.
- AC-2: When the number becomes a Contact reached by you, through `AddListing` (Telegram `/add`, the dashboard form, `tracker send`) or through a message after a Curation found its Listing, its stored messages join its conversation in time order, with their locations.
- AC-3: A Contact made this way takes its name from the owner's WhatsApp name in the stored messages.
- AC-4: A Contact whose latest stored message came from the owner is Waiting on you right after the Listing is added, and no alert is sent for the stored messages.
- AC-5: A number that stays without a Listing never becomes a Contact, and Approve still refuses it as an existing chat.

## Verification
- `make test`
- Demo: on the live tracker, chat by hand with a number that has no Listing, then `/add` it on Telegram; its conversation on the dashboard shows the earlier messages and `/waiting` lists it when the owner spoke last.
