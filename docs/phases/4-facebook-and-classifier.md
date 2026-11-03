# Phase 4: Facebook and the classifier

Reads public Facebook groups and keeps only real kost and kontrakan offers.

## What it does

- Reads the newest posts of each group in `facebook.groups`, through an Apify scraper.
- Sends every post with text to an LLM, 10 posts per request. The LLM decides:
  - **offer**, **seeker**, or **other**. Seekers and other posts are dropped.
  - kost or kontrakan. The Opener uses this word. When the post does not say, it is kost.
  - the monthly price in rupiah (`1,3jt` → `1300000`). A daily, weekly, or yearly price counts as unknown.
  - the area, and which number belongs to the owner when a post has several.
- Apartments, hotels, guest houses, and hourly or nightly rooms count as **other**.
- An offer with a WhatsApp number goes to the Inbox for approval. An offer without one becomes a link-only listing in **No WhatsApp number**.
- When the LLM fails or answers badly, the post goes to the Inbox marked `[unclassified]` with its raw text, so nothing is lost.

## Rules

- Only public groups work.
- Each run reads `posts_per_group` posts per group and never pages further back. A run costs about $0.17 for 3 groups × 10 posts.

## Use

Set `SCRAPER_TOKEN` and `LLM_API_KEY` in `.env`. Settings: `facebook` and `llm` in `config.json`. Any OpenAI-compatible endpoint works for `llm`, including a local Ollama.
