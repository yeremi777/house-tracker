# Architecture

## What this is
House Tracker is a single-operator service that runs on the operator's laptop. It curates kost and kontrakan Listings in Jakarta from social media and maps. It sends each approved Contact one Opener from the operator's own WhatsApp number. It alerts the operator on Telegram while any Contact is Waiting on you.

## Modules
- **tracker**: owns Contacts, Listings, Link-only Listings, the Inbox, the Queue, Curation, and every rule about Openers, reminders, and alerts. It is the only module that writes the tracker's tables.
- **whatsapp**: the operator's account as a linked device; turns WhatsApp events into Messages and known chats.
- **social**: Facebook groups and Threads keyword searches as Sources of posts.
- **places**: Google Maps as a Source of Listings.
- **llm**: reads posts into Classifications through an OpenAI-compatible endpoint.
- **telegram**: delivers alerts to the operator's chat and reads commands from it.
- **commands**: answers the operator's chat commands from tracker state.
- **dashboard**: the local web page over the Inbox, the Queue, and conversations.
- **cmd/tracker**: settings, credentials, and wiring.

## Seams
- **Source**: pages through items with a cursor. A new place to find Listings is one paging adapter; Curation rules stay in tracker.
- **Classifier**: reads a batch of posts. Any model or provider fits behind it.
- **WhatsApp** and **Notifier**: the ports the Runner sends through, faked in tests.
- **Change feed**: tracker publishes the number of every changed Contact or Listing; the dashboard streams it to the browser.

## Invariants
- A Contact receives at most one Opener, ever, and a number with an existing chat receives none.
- A number becomes a Contact only through the operator: by approval, or by a message with a number that has a Listing. A chat with any other number is never tracked.
- An Opener goes only to a Contact the operator approved, inside the send window, under the daily cap and the gap.
- The tracker sends nothing but the Opener and never marks a message as read.
- A Source item is read once, keyed by its Source and its Source's own id.
- A classifier failure never drops a post; the post reaches the Inbox unclassified.
- The Budget filters the Inbox and never what a Curation keeps.
- The dashboard binds only a loopback or private address, such as the VPN IP, and the bot answers only the configured chat.
- No credential appears in an error or a log line.
