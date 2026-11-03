# telegram-queue-and-add

## Goal
From Telegram, the operator queues an Inbox number with a confirmed tap under `/inbox` and adds a Listing by hand through a step-by-step `/add` form, without opening the dashboard.

## Non-goals
- No Skip, Done, Undo, Delete, or Budget on Telegram; managing the lists stays on the dashboard.
- No change to the auto-approval draft in `docs/specs/next-improvements.md`.
- No change to how the Queue sends Openers: the send window, the daily cap, the gaps, and the one-Opener rule hold.

## Acceptance criteria

### Queue
- AC-1: `/inbox` lists up to five In budget and up to five Price unknown numbers, each with a `Queue <number>` button; posts without a WhatsApp number keep their post links and get no button.
- AC-2: Tapping `Queue <number>` asks first, with `Yes, queue <number>` and `Cancel`; Cancel shows the list again, and nothing is queued until Yes.
- AC-3: Yes moves the number from the Inbox to the Queue and rewrites the message with that and the list as it now is.
- AC-4: Yes for a number no longer in the Inbox, because it was queued, skipped, chatted with, or added over the Budget since, says why and queues nothing.

### Add listing
- AC-5: `/add` asks in four steps for the WhatsApp number, the house type by button, the monthly price or `No price`, and a note or `No note`, then shows the listing with `Add to Inbox` and `Cancel`.
- AC-6: An answer the step cannot read, such as a number that is not an Indonesian mobile or a price that is not a rupiah amount, says why and asks the same step again.
- AC-7: `Add to Inbox` adds the Listing by hand as the dashboard's Add listing form does and offers `Queue <number>` when the number is in the Inbox; a number already chatted with says it is a Contact reached by you, and one over the Budget says the Inbox hides it.
- AC-8: A command sent while the form is open ends the form and runs the command; `Cancel` ends the form; a form button tapped after the form ended says to send `/add` again.

## Verification
- `make test`
- Demo: `make run`, send `/inbox`, tap `Queue`, then `Cancel`; send `/add` and walk the four steps to `Add to Inbox`.
