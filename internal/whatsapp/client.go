package whatsapp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"

	"github.com/yeremi777/house-tracker/internal/tracker"
)

// Client is the operator's WhatsApp account linked as a companion device.
type Client struct {
	cli *whatsmeow.Client
}

// Open loads the linked-device session stored in db.
func Open(ctx context.Context, db *sql.DB) (*Client, error) {
	container := sqlstore.NewWithDB(db, "sqlite", waLog.Stdout("store", "WARN", true))
	if err := container.Upgrade(ctx); err != nil {
		return nil, fmt.Errorf("prepare whatsapp session store: %w", err)
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		return nil, fmt.Errorf("load whatsapp session: %w", err)
	}
	return &Client{cli: whatsmeow.NewClient(device, quietClose{waLog.Stdout("whatsapp", "WARN", true)})}, nil
}

// quietClose drops the warning whatsmeow logs when WhatsApp's server drops the connection instead of answering its close frame,
// which it does on every disconnect.
type quietClose struct{ waLog.Logger }

func (q quietClose) Warnf(msg string, args ...any) {
	if strings.HasPrefix(msg, "Error sending close to websocket") {
		return
	}
	q.Logger.Warnf(msg, args...)
}

func (q quietClose) Sub(module string) waLog.Logger { return quietClose{q.Logger.Sub(module)} }

// Pair links this device by pairing code and returns once the existing chats are recorded.
func (c *Client) Pair(ctx context.Context, phone tracker.Phone, tr *tracker.Tracker, show func(code string)) error {
	if c.cli.Store.ID != nil {
		return errors.New("already linked; to pair again, log this device out in WhatsApp > Linked devices, run `tracker run` once so it clears the session, then pair")
	}
	qr, err := c.cli.GetQRChannel(ctx)
	if err != nil {
		return err
	}
	loggedIn := make(chan struct{}, 1)
	chunks := make(chan waHistorySync.HistorySync_HistorySyncType, 64)
	c.cli.AddEventHandler(func(evt any) {
		switch e := evt.(type) {
		case *events.Connected:
			select {
			case loggedIn <- struct{}{}:
			default:
			}
		case *events.HistorySync:
			c.recordHistory(ctx, tr, e)
			select {
			case chunks <- e.Data.GetSyncType():
			default:
			}
		}
	})
	if err := c.cli.Connect(); err != nil {
		return fmt.Errorf("connect to whatsapp: %w", err)
	}
	defer c.cli.Disconnect()
	// PairPhone needs the login socket, which is ready at the first QR item.
	if first := <-qr; first.Event != whatsmeow.QRChannelEventCode {
		return fmt.Errorf("pairing stopped before it started: %s", first.Event)
	}
	code, err := c.cli.PairPhone(ctx, strings.TrimPrefix(phone.String(), "+"), true, whatsmeow.PairClientChrome, "Chrome (Linux)")
	if err != nil {
		return fmt.Errorf("request pairing code: %w", err)
	}
	show(code)
	for item := range qr {
		switch item.Event {
		case whatsmeow.QRChannelSuccess.Event:
			// WhatsApp keeps a new device only after its first login.
			select {
			case <-loggedIn:
			case <-time.After(time.Minute):
				return errors.New("paired, but the first login did not finish within a minute; remove the device in WhatsApp > Linked devices and pair again")
			case <-ctx.Done():
				return ctx.Err()
			}
			// Openers wait on this, so none reaches a chat whose history has not landed.
			if err := awaitHistory(ctx, chunks, 10*time.Second, 3*time.Minute); err != nil {
				return fmt.Errorf("linked, but %w; remove the device in WhatsApp > Linked devices and pair again", err)
			}
			return nil
		case whatsmeow.QRChannelEventCode:
		default:
			return fmt.Errorf("pairing failed: %s", item.Event)
		}
	}
	return errors.New("pairing failed: connection closed")
}

// Run feeds account events to the tracker until ctx or the session ends, calling ready after the first login.
func (c *Client) Run(ctx context.Context, tr *tracker.Tracker, r *tracker.Runner, ready func()) error {
	if c.cli.Store.ID == nil {
		return errors.New("not linked; run `tracker pair <your number>` first")
	}
	var readyOnce sync.Once
	fatal := make(chan error, 1)
	stop := func(err error) {
		select {
		case fatal <- err:
		default:
		}
	}
	c.cli.AddEventHandler(func(evt any) {
		switch e := evt.(type) {
		case *events.Connected:
			readyOnce.Do(ready)
		case *events.Message:
			m, ok, err := toMessage(ctx, e, c.cli.Store.LIDs)
			if err != nil {
				log.Printf("skip message %s: %v", e.Info.ID, err)
				return
			}
			if ok {
				if err := r.Receive(ctx, m); err != nil {
					log.Printf("record message %s: %v", m.ID, err)
				}
			}
		case *events.HistorySync:
			c.recordHistory(ctx, tr, e)
		case *events.OfflineSyncCompleted:
			if err := r.CatchUpDone(ctx); err != nil {
				log.Printf("tell the operator about missed replies: %v", err)
			}
		case *events.LoggedOut:
			stop(r.LoggedOut(ctx))
		case *events.StreamReplaced:
			stop(errors.New("another process connected with this session; run only one `tracker run` at a time"))
		case *events.TemporaryBan:
			stop(fmt.Errorf("whatsapp temporarily banned this account: %s", e))
		case *events.ClientOutdated:
			stop(errors.New("whatsapp rejected this client version; update whatsmeow"))
		}
	})
	if err := c.cli.Connect(); err != nil {
		return fmt.Errorf("connect to whatsapp: %w", err)
	}
	select {
	case <-ctx.Done():
		c.cli.Disconnect()
		log.Print("disconnected from whatsapp")
		return nil
	case err := <-fatal:
		c.cli.Disconnect()
		return err
	}
}

func (c *Client) recordHistory(ctx context.Context, tr *tracker.Tracker, e *events.HistorySync) {
	chats, unresolved := knownChats(ctx, e.Data, c.cli.Store.LIDs)
	log.Printf("history %s chunk %d: %d chats, %d recorded as existing, %d by lid with no known phone number",
		e.Data.GetSyncType(), e.Data.GetChunkOrder(), len(e.Data.GetConversations()), len(chats), unresolved)
	if err := tr.RecordKnownChats(ctx, chats); err != nil {
		log.Printf("record chat history: %v", err)
	}
}

func jid(p tracker.Phone) types.JID {
	return types.NewJID(strings.TrimPrefix(p.String(), "+"), types.DefaultUserServer)
}

func (c *Client) IsOnWhatsApp(ctx context.Context, p tracker.Phone) (bool, error) {
	resp, err := c.cli.IsOnWhatsApp(ctx, []string{p.String()})
	if err != nil {
		return false, err
	}
	return len(resp) == 1 && resp[0].IsIn, nil
}

// Typing goes online only for the Opener, since an online linked device mutes phone notifications.
func (c *Client) Typing(ctx context.Context, p tracker.Phone) error {
	if err := c.cli.SendPresence(ctx, types.PresenceAvailable); err != nil {
		return fmt.Errorf("go online: %w", err)
	}
	return c.cli.SendChatPresence(ctx, jid(p), types.ChatPresenceComposing, types.ChatPresenceMediaText)
}

func (c *Client) SendText(ctx context.Context, p tracker.Phone, text string) (string, time.Time, error) {
	resp, err := c.cli.SendMessage(ctx, jid(p), &waE2E.Message{Conversation: proto.String(text)})
	if offlineErr := c.cli.SendPresence(ctx, types.PresenceUnavailable); offlineErr != nil {
		log.Printf("go offline after opener: %v", offlineErr)
	}
	if err != nil {
		return "", time.Time{}, err
	}
	return resp.ID, resp.Timestamp, nil
}
