# curation-on-demand

## Goal
A Curation runs only when the operator asks for it, from the dashboard or Telegram, and only for the Sources whose Source switch is on, so `make run` alone spends nothing on Apify or the classifier.

## Non-goals
- No scheduler: nothing curates on its own while the tracker runs.
- No Mamikos Source.
- No Telegram control beyond the Source switches and Curate now; approving, skipping, and the Budget stay on the dashboard.
- No change to how one Curation reads a Source: limits, `max_age`, and the last fetch stay as they are.

## Acceptance criteria
- AC-1: Facebook, Threads, and Maps each have a Source switch, off until the operator turns it on, and the switch keeps its state across restarts.
- AC-2: A Source that cannot run shows as unavailable with the missing setting, and refuses to switch on.
- AC-3: `make run` starts WhatsApp, Telegram, and the dashboard without fetching from any Source or calling the classifier.
- AC-4: Curate now on the dashboard and `/curate` on Telegram start one Curation of the switched-on Sources, after reading unclassified posts again; the reply names the Sources, and Telegram gets one summary line per Source when the Curation ends.
- AC-5: Curate now while a Curation runs is refused with the time it started, and Curate now with every switch off is refused with how to turn one on; neither fetches anything.
- AC-6: A switch changed while a Curation runs applies to the next Curation.
- AC-7: `/curation` lists each Source's switch and the last Curation, and `/curation <source> on|off` changes one; the dashboard Curation page shows the same switches, Curate now, and the status, and updates live when Telegram changes them.
- AC-8: The `--limit` flag and `make run LIMIT=` are gone; limits come from `config.json`.
- AC-9: The Curation page reads well at 1280px and 390px wide; judged by `rubric`.

## Verification
- `make test`
- `rubric` for AC-9 on the Curation page at 1280px and 390px wide.
- Demo: `make run` and read the log: no `curation` line. Then `/curation facebook on` and `/curate` on Telegram, watch the dashboard Curation page change, and read the `Curation done` message.
