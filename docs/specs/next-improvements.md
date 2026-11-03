# next-improvements: draft

## Destination
A settled spec for three improvements: auto-approval by rules set from Telegram, a marker and filter for how each Contact was reached, and a limit that splits evenly across groups and keywords.

## Decisions so far
- [Auto-approval safety]: an auto-approved Contact goes through the Queue, so the send window, the daily cap, the gaps, and the one-Opener rule still apply.
- [Approval by default]: the Inbox checklist stays the way to start; auto-approval is off until the operator turns it on.
- [Marker source]: the marker reads `contact.reached_by`, which already holds `tracker` or `you`; auto-approval adds a third value.
- [Split formula]: a Source's limit splits evenly across its groups or keywords, the remainder going to the first ones; 30 across 4 groups is 8 + 8 + 7 + 7.

## Open decisions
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
- How the dashboard filter for "auto", "by you", and "you approved" looks on Conversations.
- How Telegram reports Contacts that auto-approval queued.

## Out of scope
- Sending without the Queue's pacing: every Opener keeps the 1 to 3 minute gaps and the daily cap.
- Google Maps going live: it needs only `GOOGLE_PLACES_API_KEY`, not a design change.
