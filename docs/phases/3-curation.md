# Phase 3: Curation

How each run collects new posts from the Sources.

## What it does

- Each `./tracker run` starts with a Curation of every Source that is on, in the order Facebook, Threads, Google Maps.
- It takes the newest posts first.
- It remembers every post it has read, by the Source's own post id, and never reads a post twice. So a paid post is never paid for again.
- The same number found on two Sources is one entry in the Inbox, with both listings.

## Rules

- `curation.limits` in `config.json` sets how many new posts each Source reads per run. A run stops reading a Source when it reaches its limit in new posts, or after it has fetched five times the limit.
- `--limit` overrides it for one run: `./tracker run --limit fb=10,threads=10`.
- A Source without its key or settings is off, and the run log says why.
