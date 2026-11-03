# Phase 4: Facebook and the classifier

The tracker reads public Facebook groups and keeps only real kost and kontrakan offers.

## What it does

- Reads the newest posts of each group in `facebook.groups` through an Apify scraper.
- Sends every post with text to an LLM, 5 posts per request.
- The LLM marks each post **offer**, **seeker**, or **other**. Seeker and other posts are dropped.
- The LLM reads kost or kontrakan. The Opener uses this word.
- The LLM reads the monthly price in rupiah, such as `1,3jt` → `1300000`, the area, and the owner's number when a post has several.
- An offer with a WhatsApp number goes to the Inbox. An offer without one becomes a Link-only Listing.

## Rules

- Only public groups work.
- Each run reads `posts_per_group` posts per group and never goes further back.
- Apartments, hotels, guest houses, and hourly or nightly rooms count as other.
- A post that does not say kost or kontrakan counts as kost.
- A yearly price counts as one twelfth a month, and a six-month price as one sixth. A daily or weekly price counts as unknown.
- When the LLM fails, the post goes to the Inbox marked `[unclassified]` with its raw text. The next run reads it again.

## Use

Set `SCRAPER_TOKEN` and `LLM_API_KEY` in `.env`. Settings: `facebook` and `llm` in `config.json`. Any OpenAI-compatible endpoint works for `llm`, also a local Ollama.
