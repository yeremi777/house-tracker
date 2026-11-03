# Phase 7: Google Maps

The tracker finds kost and kontrakan on Google Maps that have a phone number.

## What it does

- Runs one Google Places text search per area and house type, such as "kost di Tebet, Jakarta".
- Reads page 1 of every area first, then page 2 of each, up to 60 places per search.
- Keeps the places with an Indonesian mobile number, with their name, address, and Maps link.

## Rules

- Off until `GOOGLE_PLACES_API_KEY` is set.
- A run stops when it has its limit of new places, or when it has fetched five times the limit.
- Maps gives no prices, so its Listings show under **Price unknown**.

## Use

Settings: `maps.areas` and `maps.house_types` in `config.json`. To get a key, open Google Cloud console > APIs & Services, enable **Places API (New)**, and create a key restricted to it.
