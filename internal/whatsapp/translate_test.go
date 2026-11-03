package whatsapp

import (
	"context"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

type fakeLIDs map[types.JID]types.JID

func (f fakeLIDs) GetPNForLID(_ context.Context, lid types.JID) (types.JID, error) {
	return f[lid], nil
}

var (
	ownerPN  = types.NewJID("6281234567890", types.DefaultUserServer)
	ownerLID = types.NewJID("123456789012345", types.HiddenUserServer)
	sentAt   = time.Date(2026, time.November, 3, 9, 10, 0, 0, time.UTC)
)

func event(chat types.JID, fromMe bool, msg *waE2E.Message) *events.Message {
	return &events.Message{
		Info: types.MessageInfo{
			MessageSource: types.MessageSource{Chat: chat, Sender: chat, IsFromMe: fromMe},
			ID:            "3EB0ABC",
			PushName:      "Bu Sari",
			Timestamp:     sentAt,
		},
		Message: msg,
	}
}

func text(s string) *waE2E.Message {
	return &waE2E.Message{Conversation: proto.String(s)}
}

func mustTranslate(t *testing.T, evt *events.Message, lids fakeLIDs) tracker.Message {
	t.Helper()
	m, ok, err := toMessage(context.Background(), evt, lids)
	if err != nil || !ok {
		t.Fatalf("toMessage: ok=%v err=%v", ok, err)
	}
	return m
}

func TestToMessageReadsAnIncomingTextByPhoneNumber(t *testing.T) {
	m := mustTranslate(t, event(ownerPN, false, text("iya masih ada")), nil)

	if m.ID != "3EB0ABC" || m.Phone.String() != "+6281234567890" || m.Direction != tracker.Incoming ||
		m.Text != "iya masih ada" || m.PushName != "Bu Sari" || !m.At.Equal(sentAt) {
		t.Errorf("message = %+v", m)
	}
}

func TestToMessageResolvesLIDChats(t *testing.T) {
	fromPhone := event(ownerLID, true, &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("besok bisa bu")}})
	fromPhone.Info.RecipientAlt = ownerPN
	if m := mustTranslate(t, fromPhone, nil); m.Phone.String() != "+6281234567890" || m.Direction != tracker.Outgoing || m.Text != "besok bisa bu" {
		t.Errorf("own message from phone = %+v", m)
	}

	incoming := event(ownerLID, false, text("oke"))
	if m := mustTranslate(t, incoming, fakeLIDs{ownerLID: ownerPN}); m.Phone.String() != "+6281234567890" {
		t.Errorf("incoming lid message phone = %s, want +6281234567890", m.Phone)
	}

	if _, _, err := toMessage(context.Background(), incoming, fakeLIDs{}); err == nil {
		t.Error("unresolvable lid: toMessage succeeded, want error")
	}
}

func TestToMessageSkipsWhatIsNotAOneToOneIndonesianMessage(t *testing.T) {
	for name, evt := range map[string]*events.Message{
		"group": func() *events.Message {
			e := event(types.NewJID("1203630", types.GroupServer), false, text("hi"))
			e.Info.IsGroup = true
			return e
		}(),
		"status":    event(types.StatusBroadcastJID, false, text("story")),
		"reaction":  event(ownerPN, false, &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Text: proto.String("👍")}}),
		"revoke":    event(ownerPN, false, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{}}),
		"singapore": event(types.NewJID("6591234567", types.DefaultUserServer), false, text("hello")),
	} {
		if m, ok, err := toMessage(context.Background(), evt, nil); ok || err != nil {
			t.Errorf("%s: toMessage = %+v, %v, %v; want skipped", name, m, ok, err)
		}
	}
}

func TestToMessageDescribesNonTextContent(t *testing.T) {
	pin := mustTranslate(t, event(ownerPN, false, &waE2E.Message{LocationMessage: &waE2E.LocationMessage{
		DegreesLatitude: proto.Float64(-6.2297), DegreesLongitude: proto.Float64(106.8295), Name: proto.String("Kost Melati"),
	}}), nil)
	if pin.Location == nil || *pin.Location != (tracker.Coordinates{Lat: -6.2297, Lng: 106.8295}) || pin.Text != "Kost Melati" {
		t.Errorf("location message = %+v", pin)
	}

	for want, msg := range map[string]*waE2E.Message{
		"[image] kamar mandi dalam": {ImageMessage: &waE2E.ImageMessage{Caption: proto.String("kamar mandi dalam")}},
		"[voice note]":              {AudioMessage: &waE2E.AudioMessage{}},
		"[document] denah.pdf":      {DocumentMessage: &waE2E.DocumentMessage{FileName: proto.String("denah.pdf")}},
		"[unsupported message]":     {PollCreationMessage: &waE2E.PollCreationMessage{}},
	} {
		if got := mustTranslate(t, event(ownerPN, false, msg), nil).Text; got != want {
			t.Errorf("text = %q, want %q", got, want)
		}
	}
}

func TestKnownChatsReadsOneToOneChatsFromHistory(t *testing.T) {
	hs := &waHistorySync.HistorySync{Conversations: []*waHistorySync.Conversation{
		{ID: proto.String("6281111111111@s.whatsapp.net")},
		{ID: proto.String("555@lid"), PnJID: proto.String("6282222222222@s.whatsapp.net")},
		{ID: proto.String("1203630@g.us")},
		{ID: proto.String("6591234567@s.whatsapp.net")},
	}}

	got, unresolved := knownChats(context.Background(), hs, fakeLIDs{})

	if len(got) != 2 || got[0].String() != "+6281111111111" || got[1].String() != "+6282222222222" || unresolved != 0 {
		t.Errorf("known chats = %v, %d unresolved; want +6281111111111 and +6282222222222, 0 unresolved", got, unresolved)
	}
}

func TestKnownChatsResolvesLIDOnlyChats(t *testing.T) {
	hs := &waHistorySync.HistorySync{
		Conversations: []*waHistorySync.Conversation{
			{ID: proto.String("111@lid")},
			{ID: proto.String("222@lid")},
			{ID: proto.String("333@lid")},
		},
		PhoneNumberToLidMappings: []*waHistorySync.PhoneNumberToLIDMapping{
			{PnJID: proto.String("6281111111111@s.whatsapp.net"), LidJID: proto.String("111@lid")},
		},
	}
	stored := fakeLIDs{types.NewJID("222", types.HiddenUserServer): types.NewJID("6282222222222", types.DefaultUserServer)}

	got, unresolved := knownChats(context.Background(), hs, stored)

	if len(got) != 2 || got[0].String() != "+6281111111111" || got[1].String() != "+6282222222222" {
		t.Errorf("known chats = %v, want +6281111111111 from the chunk and +6282222222222 from the store", got)
	}
	if unresolved != 1 {
		t.Errorf("unresolved = %d, want 1", unresolved)
	}
}
