# Phase 5: Threads

Searches Threads by keyword, because Threads has no groups.

## What it does

- Runs one search per keyword in `threads.keywords`, newest posts first.
- Classifies the posts the same way as Facebook (Phase 4).
- Most Threads posts ask for a DM instead of giving a number. Those offers become link-only listings, which you follow up through the post link.

## Rules

- Each keyword costs about $0.10 to $0.19 per run. The scraper returns 12 to 15 posts per keyword even when asked for fewer, and bills each one.
- A post found by two keywords is read once.

## Use

List keywords in `config.json`, for example `["kost jakarta selatan", "kost jakarta"]`. An empty list turns Threads off. It uses the same `SCRAPER_TOKEN` and `LLM_API_KEY` as Facebook.
