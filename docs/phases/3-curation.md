# Phase 3: Curation

Each run reads the newest posts from every Source and reads each post only once.

## What it does

- Starts every `make run` with a Curation of each Source that is on, in the order Facebook, Threads, Google Maps.
- Takes the newest posts first.
- Remembers each post by its Source's post id, so a post is never classified or listed twice.
- Shows a number found on two Sources as one Inbox entry with both Listings.
- Reads a post once even when it is copied into several groups or keywords: a copy with the same text, ignoring case, spacing, punctuation, emoji, and links, skips the LLM.
- Adds no second Listing when a post repeats the number, house type, and price of an open Listing, such as an edited repost.

## Rules

- Facebook and Threads fetch, and bill, their newest posts on every run. Posts already read are skipped after the fetch.
- A run stops reading a Source when it has its limit of new posts, or when it has fetched five times the limit. Copies do not count toward the limit.
- A Source without its key is off, and the run log says why.
- A Source with wrong settings, such as an empty area list, stops the run with an error.

## Use

`curation.limits` in `config.json` sets the new posts per run for each Source. `LIMIT` overrides it for one run:

```sh
make run LIMIT=facebook=10,threads=10
```
