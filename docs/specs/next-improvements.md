# next-improvements: draft

## Destination
A settled spec for four improvements: tracking landlords the operator chats by hand, auto-approval by rules set from Telegram, a marker and filter for how each Contact was reached, and a limit that splits evenly across groups and keywords.

## Decisions so far
- [Manual chats]: a message the operator sends from the phone to a number that has a Listing makes that number a Contact marked "by you", with no Opener; it leaves the Inbox, and its replies get Telegram alerts, reminders, and a Conversations page like any Contact.
- [Manual chats, other numbers]: a message with a number that has no Listing stays a known chat and stays untracked.
- [Auto-approval safety]: an auto-approved Contact goes through the Queue, so the send window, the daily cap, the gaps, and the one-Opener rule still apply.
- [Approval by default]: the Inbox checklist stays the way to start; auto-approval is off until the operator turns it on.
- [Split formula]: a Source's limit splits evenly across its groups or keywords, the remainder going to the first ones; 30 across 4 groups is 8 + 8 + 7 + 7.

## Open decisions
### Manual chats: existing known chats · Mode: HITL
Should the change also move the numbers already in known chats that have a Listing into Contacts marked "by you"?

### Manual chats: contact state · Mode: HITL
The `contact` table needs a "by you" state next to `queued` and `sent`, which takes a one-time migration with a backup. Is a new state right, or should a manual chat count as `sent`?

### Auto-approval: rules · Mode: HITL
Which Listings qualify: in Budget, in one of the areas, read by the LLM, and with a WhatsApp number? Should a Listing with an unknown price ever qualify?

### Auto-approval: area match · Mode: HITL
The LLM writes areas freely, such as "Tebet Barat" or "dekat stasiun Tebet". When does a Listing count as in the area "Tebet": the configured name inside the area text, or a list of names per area?

### Auto-approval: Telegram commands · Mode: HITL
Which commands set the rules and switch auto-approval: for example `/budget 1300000`, `/areas tebet, kalibata`, `/auto on`, `/auto off`. Do the settings persist across runs?

### Auto-approval: daily cap and undo · Mode: HITL
Does auto-approval get its own daily cap below the 20 Openers a day, and can the operator take an auto-approved Contact back out of the Queue from Telegram before its Opener goes out?

### Split: what a limit counts · Mode: HITL
Facebook bills every fetched post, and the limit counts new posts. Does the split set the posts fetched per group, the new posts taken per group, or both?

## Not yet specified
- How the dashboard shows the marker and filter for "auto", "by you", and "you approved" on Conversations.
- How Telegram reports Contacts that auto-approval queued.

## Out of scope
- Sending without the Queue's pacing: every Opener keeps the 1 to 3 minute gaps and the daily cap.
- Google Maps going live: it needs only `GOOGLE_PLACES_API_KEY`, not a design change.
