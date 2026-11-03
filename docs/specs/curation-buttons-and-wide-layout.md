# curation-buttons-and-wide-layout

## Goal
The operator changes Source switches and starts a Curation from Telegram by pressing buttons, and the dashboard uses the full width beside its sidebar, with the brand linking to the Inbox.

## Non-goals
- No buttons on Telegram replies other than `/curation`.
- No change to what a Source switch or a Curation does.
- No change to the pages' content, only to how they lay it out.

## Acceptance criteria

### Telegram buttons
- AC-1: `/curation` replies with one button per available Source naming its target state, such as `Facebook: turn on`, and a `Curate now` button; an unavailable Source gets no button.
- AC-2: Pressing a switch button sets that Source to the state the button names and rewrites the same message to show the switches and buttons as they now are; pressing a button whose target already holds still rewrites the message without an error.
- AC-3: Pressing `Curate now` rewrites the message with the same text `/curate` gives, above the switches and buttons, whether the Curation started or was refused.
- AC-4: A button press from any chat other than the configured one is ignored.
- AC-5: Typed `/curation <source> on|off` and `/curate` work as before.

### Dashboard
- AC-6: The brand "House Tracker" on every page links to the Inbox.
- AC-7: Card lists on the Inbox, Checked, Conversations, and Curation pages fill the width beside the sidebar in as many columns as fit, one on a phone; a conversation's messages and the Add listing form stay one column.
- AC-8: Post text longer than four lines is cut to four lines with a Show more control that reveals the rest.
- AC-9: The pages read well at 2000px, 1280px, and 390px wide; judged by `rubric`.

## Verification
- `make test`
- `rubric` for AC-7 to AC-9 on the Inbox, Checked, and Curation pages at 2000px, 1280px, and 390px wide.
- Demo: `make run`, send `/curation`, press `Facebook: turn on` and `Curate now`, and watch the same message change; open the dashboard on a wide screen.
