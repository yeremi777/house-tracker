# checked-and-cheaper-runs

## Goal
The Inbox shows only numbers and posts the operator has not handled, everything handled is on a Checked page where it can be undone or deleted, and `make run` pays Apify only for posts that are new since the last fetch and at most `curation.max_age` old.

## Non-goals
- No change to the Opener, the Queue, sending, or the one-Opener rule.
- No deletion of a Contact, a message, a Source item, or a remembered post text.
- No automatic deletion.
- No change to the classifier, its provider, or its model.
- No change to an existing table; new state goes in new tables.
- No change to what a Threads search costs on Apify; its actor has no date filter.

## Acceptance criteria

### Checked
- AC-1: Skip on a numbered Inbox entry makes the number a Skipped number: it leaves the Inbox, and Listings that later Curations find for it stay out too.
- AC-2: Skip refuses a number that has no Listing, is already a Contact, or is a known chat.
- AC-3: Checked lists the Skipped numbers that are not Contacts, with their Listings, and the done Link-only Listings; a Listing added by hand puts its Skipped number back in the Inbox, and a Skipped number's posts are never sent to the classifier again.
- AC-4: Undo on a Skipped number puts the number with all its Listings back in the Inbox; Undo on a done Link-only Listing puts it back under No WhatsApp number.
- AC-5: Delete selected on Checked removes the selected done Link-only Listings and every Listing of the selected Skipped numbers; the skip stays, and their Source items stay seen, so no later Curation turns them into Listings or classifies them again; it refuses a number that is a Contact.
- AC-6: Telegram `/inbox` counts leave out Skipped numbers and done Link-only Listings.
- AC-13: The dashboard refuses a form post sent from another site.

### Cheaper runs
- AC-7: `curation.max_age` in `config.json` is a duration, `72h` by default; a missing, zero, or negative value refuses to start.
- AC-8: A Curation asks each Facebook group only for posts newer than the later of an hour before that group's last fetch and `max_age` ago; each group, the first included, keeps its last fetch under its URL.
- AC-9: A group's last fetch advances only when its posts were all taken or skipped as seen; a fetch that fails, returns only errors, or that the Source's limit cut short, leaves it where it was.
- AC-10: A post older than `max_age`, from any Source, never reaches the classifier and is not recorded as seen; a post without a readable date counts as new.

### Navigation
- AC-11: Every dashboard page links Inbox, Checked, Conversations, and Add listing, and marks the current page.
- AC-12: The links sit in a left sidebar on a wide screen and in a top bar on a phone-width screen, and the layout reads well on both; judged by `rubric`.

## Verification
- `make test`
- `rubric` for AC-12 on the dashboard pages at 1280px and 390px wide.
- Demo: `make run`, then open `http://127.0.0.1:8080` and `http://10.10.0.39:8080`: Skip a number, see it on Checked, Undo it, Delete a done Link-only Listing, and read the `curation facebook:` log line.
