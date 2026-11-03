# Phase 6: Google Maps

Finds kost and kontrakan that are on Google Maps with a phone number.

## What it does

- Runs one Google Places text search per area and house type, such as "kost di Tebet, Jakarta".
- Keeps the places with an Indonesian mobile number, with their name, address, and Maps link.
- Goes one page deeper each run, up to 60 places per search.

## Rules

- Off until `GOOGLE_PLACES_API_KEY` is set.
- Google gives 1,000 free calls a month for searches with phone numbers. A run makes up to 5 calls.
- Maps has no prices, so its listings show under **Price unknown**.

## Use

Settings: `maps.areas` and `maps.house_types` in `config.json`. Setup: Google Cloud console > APIs & Services, enable **Places API (New)**, and create a key restricted to it.
