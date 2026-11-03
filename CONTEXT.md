# House Tracker

Finds kost and kontrakan for rent in Jakarta within a budget, opens a WhatsApp chat with each owner, and makes sure no owner reply goes unanswered.

## Language

**House type**:
The kind of rental asked about, either kost (a rented room) or kontrakan (a rented whole house).
_Avoid_: property type, category

**Listing**:
One advertised rental found on a Source, with its house type, price, and area when known.
_Avoid_: post, ad, property

**Link-only Listing**:
A Listing whose post gives no WhatsApp number, followed up by hand through its post link.
_Avoid_: lead, manual listing, dm listing

**Contact**:
One owner's WhatsApp number, which receives at most one Opener.
_Avoid_: lead, owner, landlord, target

**Source**:
A place Listings come from: a Facebook group, a Threads keyword search, Google Maps, or manual entry.
_Avoid_: provider, platform, channel

**Source item**:
One post or place fetched from a Source, remembered by its Source's own id so it is never processed twice.
_Avoid_: visited post, seen post, raw listing

**Curation**:
One pass over the switched-on Sources, newest first, that takes up to a set number of new Source items from each; it runs only when the operator asks for it.
_Avoid_: search, scrape, crawl

**Source switch**:
Whether a Source takes part in the next Curation; every Source starts switched off.
_Avoid_: toggle, enabled flag, source setting

**Budget**:
The highest monthly rent in rupiah that a Listing may ask and still show in the Inbox.
_Avoid_: price filter, max price

**Seeker post**:
A post by someone looking for a rental, never a Listing.
_Avoid_: request post

**Inbox**:
The Contacts found by Curations that wait for the operator's approval.
_Avoid_: review queue, candidates

**Skipped number**:
A number the operator took out of the Inbox without approving it; it stays out, even when it posts again, until the operator undoes the skip.
_Avoid_: dismissed, rejected, blocked

**Checked**:
The done Link-only Listings and the Skipped numbers; the operator can undo each one.
_Avoid_: archive, history, done list

**Queue**:
The approved Contacts waiting for their Opener to be sent.
_Avoid_: outbox, blast list

**Opener**:
The single first message to a Contact: "halo selamat <pagi|siang|sore|malam>, saya mau bertanya soal <kost|kontrakan>?".
_Avoid_: blast, greeting, template

**Waiting on you**:
The state of a Contact whose latest message came from the owner.
_Avoid_: unread, pending, needs reply

## Relationships

- A **Contact** has one or more **Listings**; each **Listing** with a WhatsApp number has exactly one **Contact**
- A **Link-only Listing** has no **Contact** and never receives an **Opener**; the operator marks it done after following up
- A **Curation** takes **Source items** from every **Source**; a **Source item** becomes at most one **Listing**
- A **Seeker post** is a **Source item** that never becomes a **Listing**
- The **Budget** decides which **Contacts** the **Inbox** shows; it never decides what a **Curation** keeps
- A **Contact** moves from the **Inbox** to the **Queue** only by the operator's approval
- A **Contact** receives at most one **Opener**, ever
- A **Contact** starts from the operator's approval, which sends an **Opener**, or from a message between the operator and a number that has a **Listing**, which sends none
- A chat with a number that has no **Listing** is kept, and it joins the **Contact**'s conversation once the number gets a **Listing**
- A **Contact** is **Waiting on you** from the owner's message until the operator's next message

## Example dialogue

> **Dev:** "One owner posts two kost in a Facebook group, and the same number is on Google Maps. How many **Openers**?"
> **Operator:** "One. That's one **Contact** with three **Listings**."
>
> **Dev:** "A post says 'cari kost Tebet 1.2jt, WA 0812...'. Is that a **Listing**?"
> **Operator:** "No, it's a **Seeker post**. It never reaches the **Inbox**."
>
> **Dev:** "Last **Curation** found a kost at 1.25jt while the **Budget** was 1.2jt. Today the **Budget** is 1.3jt. Does it show?"
> **Operator:** "Yes. The **Source item** is already seen, but its **Listing** was kept, and the **Inbox** now shows it."

## Flagged ambiguities

- "lead" meant both a found post and the number to message. Resolved: the post is a **Listing**, the number is a **Contact**.
- "no phone" meant both a post to drop and an offer to follow up by hand. Resolved: an offer without a number is a **Link-only Listing**; only posts without text are dropped.
- "search" meant both one Curation and the Budget filter. Resolved: **Curation** collects, the **Budget** filters the **Inbox**.
- "blast" suggested sending many messages without approval. Resolved: every **Opener** goes to an approved **Contact** in the **Queue**, under a rate limit.
