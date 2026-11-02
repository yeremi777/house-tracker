# Personal WhatsApp number as a linked device

The Opener must come from the operator's own number so the operator continues each chat on their phone, and the WhatsApp Business Cloud API cannot do that: it sends from a separate business number and opens chats only with Meta-approved templates. The service therefore connects as a linked device on the operator's personal account through whatsmeow, an unofficial client that breaks WhatsApp's terms of service.

## Considered options

- **WhatsApp Business Cloud API**: rejected; separate business number, template-only Openers, per-conversation fees, and replies land outside the operator's own chats.
- **wa.me links sent by hand**: rejected; every Opener becomes a manual tap, which defeats the Queue.

## Consequences

The account can be banned for spam-like patterns. The daily cap, random gaps between sends, the 08:00-20:00 WIB send window, the approval step before the Queue, and the one-Opener-per-Contact rule exist to keep that risk low; loosening any of them raises it.
