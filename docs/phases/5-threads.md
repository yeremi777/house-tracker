# Phase 5: Threads

The tracker searches Threads by keyword, because Threads has no groups.

## What it does

- Runs one search per keyword in `threads.keywords`, newest posts first.
- Classifies the posts the same way as Facebook (Phase 4).
- Most Threads posts ask for a DM and give no number. Those offers become Link-only Listings.

## Rules

- The scraper can return more posts than `posts_per_keyword`, and bills each post it returns.
- A post that two keywords find is read once.
- An empty keyword list turns Threads off.

## Use

List keywords in `config.json`, such as `["kost jakarta selatan", "kost jakarta"]`. Threads uses the same `SCRAPER_TOKEN` and `LLM_API_KEY` as Facebook.
