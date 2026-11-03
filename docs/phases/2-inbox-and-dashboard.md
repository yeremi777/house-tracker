# Phase 2: Inbox and dashboard

A local web page where you choose which Contacts get an Opener.

## What it does

- **Inbox**: the numbers and Listings that wait for your approval, in three sections.
  - **In budget**: the number has a Listing at or under the Budget.
  - **Price unknown**: the number has no Listing in the Budget and at least one without a price.
  - **No WhatsApp number**: Link-only Listings. Follow them up through the post link, then press **Done**.
- **Queue selected** moves the checked numbers to the Queue.
- **Add listing** adds a number you found yourself, such as on a "terima kost" sign or from a DM, to the Inbox. A number you already chat with skips the Inbox and becomes a Contact marked **by you** at once.
- **Conversations** lists every Contact, with the ones Waiting on you first. A **by you** tag marks the ones you chatted by hand. Each page shows the Listings with their post links, the messages, and the locations. It updates live.

## Rules

- A number whose every Listing costs more than the Budget does not show.
- Set a Budget on the page and press **Filter** to see the Inbox at that Budget. Nothing is fetched again.
- The Queue keeps its Contacts when the tracker stops. They get their Openers after the next start.
- The dashboard listens on a loopback or private address only, such as `127.0.0.1` or the VPN IP. It opens on the laptop that runs the tracker, or over its VPN.

## Use

Open `http://127.0.0.1:8080` on the laptop, or `http://10.10.0.39:8080` over the VPN, while `make run` runs. Settings: `dashboard` in `config.json` (addresses and default Budget).
