package whatsapp

import (
	"context"
	"fmt"
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

type pnResolver interface {
	GetPNForLID(ctx context.Context, lid types.JID) (types.JID, error)
}

// toMessage reads a one-to-one message with an Indonesian number; anything else is skipped.
func toMessage(ctx context.Context, evt *events.Message, lids pnResolver) (tracker.Message, bool, error) {
	info := evt.Info
	if info.IsGroup || (info.Chat.Server != types.DefaultUserServer && info.Chat.Server != types.HiddenUserServer) {
		return tracker.Message{}, false, nil
	}
	msg := evt.Message
	if msg.GetReactionMessage() != nil || msg.GetProtocolMessage() != nil || msg.GetEditedMessage() != nil {
		return tracker.Message{}, false, nil
	}
	peer, err := peerPhone(ctx, info.MessageSource, lids)
	if err != nil {
		return tracker.Message{}, false, err
	}
	phone, err := tracker.ParsePhone(peer.User)
	if err != nil {
		return tracker.Message{}, false, nil
	}
	m := tracker.Message{
		ID:        info.ID,
		Phone:     phone,
		Direction: tracker.Incoming,
		PushName:  info.PushName,
		At:        info.Timestamp,
	}
	if info.IsFromMe {
		m.Direction = tracker.Outgoing
	}
	m.Text, m.Location = content(msg)
	return m, true, nil
}

// peerPhone finds the phone-number JID of the other side of a one-to-one chat, which WhatsApp may address by LID.
func peerPhone(ctx context.Context, src types.MessageSource, lids pnResolver) (types.JID, error) {
	chat := src.Chat.ToNonAD()
	if chat.Server == types.DefaultUserServer {
		return chat, nil
	}
	alt := src.SenderAlt
	if src.IsFromMe {
		alt = src.RecipientAlt
	}
	if alt.Server == types.DefaultUserServer {
		return alt.ToNonAD(), nil
	}
	pn, err := lids.GetPNForLID(ctx, chat)
	if err != nil {
		return types.JID{}, fmt.Errorf("resolve phone of %s: %w", chat, err)
	}
	if pn.IsEmpty() {
		return types.JID{}, fmt.Errorf("resolve phone of %s: no phone number known", chat)
	}
	return pn.ToNonAD(), nil
}

func content(msg *waE2E.Message) (string, *tracker.Coordinates) {
	switch {
	case msg.GetConversation() != "":
		return msg.GetConversation(), nil
	case msg.GetExtendedTextMessage() != nil:
		return msg.GetExtendedTextMessage().GetText(), nil
	case msg.GetLocationMessage() != nil:
		loc := msg.GetLocationMessage()
		return strings.TrimSpace(loc.GetName() + " " + loc.GetAddress()),
			&tracker.Coordinates{Lat: loc.GetDegreesLatitude(), Lng: loc.GetDegreesLongitude()}
	case msg.GetLiveLocationMessage() != nil:
		loc := msg.GetLiveLocationMessage()
		return "[live location]", &tracker.Coordinates{Lat: loc.GetDegreesLatitude(), Lng: loc.GetDegreesLongitude()}
	case msg.GetImageMessage() != nil:
		return labelled("[image]", msg.GetImageMessage().GetCaption()), nil
	case msg.GetVideoMessage() != nil:
		return labelled("[video]", msg.GetVideoMessage().GetCaption()), nil
	case msg.GetAudioMessage() != nil:
		return "[voice note]", nil
	case msg.GetDocumentMessage() != nil:
		return labelled("[document]", msg.GetDocumentMessage().GetFileName()), nil
	case msg.GetStickerMessage() != nil:
		return "[sticker]", nil
	case msg.GetContactMessage() != nil:
		return labelled("[contact]", msg.GetContactMessage().GetDisplayName()), nil
	}
	return "[unsupported message]", nil
}

func labelled(label, detail string) string {
	return strings.TrimSpace(label + " " + detail)
}

// knownChats lists the Indonesian numbers that have a one-to-one chat in a history sync,
// and counts the chats addressed by a LID whose phone number neither the chunk nor the store knows.
func knownChats(ctx context.Context, hs *waHistorySync.HistorySync, lids pnResolver) ([]tracker.Phone, int) {
	pnByLID := map[string]string{}
	for _, m := range hs.GetPhoneNumberToLidMappings() {
		pnByLID[m.GetLidJID()] = m.GetPnJID()
	}
	var (
		phones     []tracker.Phone
		unresolved int
	)
	for _, conv := range hs.GetConversations() {
		jid, err := types.ParseJID(conv.GetID())
		if err != nil {
			continue
		}
		if jid.Server == types.HiddenUserServer {
			pn, ok := historyPhone(ctx, jid, conv.GetPnJID(), pnByLID, lids)
			if !ok {
				unresolved++
				continue
			}
			jid = pn
		}
		if jid.Server != types.DefaultUserServer {
			continue
		}
		if p, err := tracker.ParsePhone(jid.User); err == nil {
			phones = append(phones, p)
		}
	}
	return phones, unresolved
}

func historyPhone(ctx context.Context, lid types.JID, convPN string, pnByLID map[string]string, lids pnResolver) (types.JID, bool) {
	for _, raw := range []string{convPN, pnByLID[lid.String()]} {
		if pn, err := types.ParseJID(raw); raw != "" && err == nil && pn.Server == types.DefaultUserServer {
			return pn, true
		}
	}
	pn, err := lids.GetPNForLID(ctx, lid)
	return pn, err == nil && pn.Server == types.DefaultUserServer
}
