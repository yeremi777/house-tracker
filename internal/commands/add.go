package commands

import (
	"context"
	"fmt"
	"slices"

	"github.com/yeremi777/house-tracker/internal/telegram"
	"github.com/yeremi777/house-tracker/internal/tracker"
)

type addStep int

const (
	stepNumber addStep = iota + 1
	stepHouseType
	stepPrice
	stepNote
	stepConfirm
)

// addForm is the listing the operator is adding through /add, one step at a time.
type addForm struct {
	step    addStep
	listing tracker.Listing
}

const formClosed = "That form is no longer open. Send /add to start again."

var cancelButton = telegram.Button{Text: "Cancel", Data: "add:cancel"}

// prompt asks for the current step, after problem when the last answer could not be read.
func (f *addForm) prompt(problem string) telegram.Reply {
	var r telegram.Reply
	switch f.step {
	case stepNumber:
		r = telegram.Reply{Text: "Add listing, step 1 of 4: send the WhatsApp number, such as 081234567890.", Buttons: [][]telegram.Button{{cancelButton}}}
	case stepHouseType:
		r = telegram.Reply{Text: "Step 2 of 4: house type?", Buttons: [][]telegram.Button{{{Text: "Kost", Data: "add:kost"}, {Text: "Kontrakan", Data: "add:kontrakan"}, cancelButton}}}
	case stepPrice:
		r = telegram.Reply{Text: "Step 3 of 4: send the monthly price, such as 1,2jt.", Buttons: [][]telegram.Button{{{Text: "No price", Data: "add:no-price"}, cancelButton}}}
	case stepNote:
		r = telegram.Reply{Text: "Step 4 of 4: send a note about the place.", Buttons: [][]telegram.Button{{{Text: "No note", Data: "add:no-note"}, cancelButton}}}
	case stepConfirm:
		r = telegram.Reply{Text: "Add this to the Inbox?\n" + f.summary(), Buttons: [][]telegram.Button{{{Text: "Add to Inbox", Data: "add:save"}, cancelButton}}}
	}
	if problem != "" {
		r.Text = problem + " " + r.Text
	}
	return r
}

func (f *addForm) summary() string {
	l := f.listing
	text := line(tracker.Listing{HouseType: l.HouseType, Price: l.Price}, l.Phone.String())
	if l.Note != "" {
		text += " · " + l.Note
	}
	return text
}

// fill reads a typed answer to the current step and moves on, or asks the same step again.
func (c *Commands) fill(ctx context.Context, text string) telegram.Reply {
	f := c.form
	switch f.step {
	case stepNumber:
		phone, err := tracker.ParsePhone(text)
		if err != nil {
			return f.prompt("That isn't an Indonesian mobile number.")
		}
		f.listing.Phone = phone
		f.step = stepHouseType
	case stepHouseType:
		houseType, err := tracker.ParseHouseType(text)
		if err != nil {
			return f.prompt("Tap Kost or Kontrakan.")
		}
		f.listing.HouseType = houseType
		f.step = stepPrice
	case stepPrice:
		price, err := tracker.ParsePrice(text)
		if err != nil {
			return f.prompt("That isn't a rupiah amount.")
		}
		f.listing.Price = price
		f.step = stepNote
	case stepNote:
		f.listing.Note = text
		f.step = stepConfirm
	case stepConfirm:
		return f.prompt("Tap Add to Inbox or Cancel.")
	}
	return f.prompt("")
}

// pressAdd answers a tap on a form button: a house type, No price, No note, Add to Inbox, or Cancel.
func (c *Commands) pressAdd(ctx context.Context, choice string) telegram.Reply {
	f := c.form
	if f == nil {
		return telegram.Reply{Text: formClosed}
	}
	switch {
	case choice == "cancel":
		c.form = nil
		return telegram.Reply{Text: "Add listing cancelled."}
	case (choice == "kost" || choice == "kontrakan") && f.step == stepHouseType:
		return c.fill(ctx, choice)
	case choice == "no-price" && f.step == stepPrice:
		f.step = stepNote
	case choice == "no-note" && f.step == stepNote:
		f.step = stepConfirm
	case choice == "save" && f.step == stepConfirm:
		c.form = nil
		return c.save(ctx, f.listing)
	default:
		return f.prompt("That button is out of date.")
	}
	return f.prompt("")
}

// save adds the listing as the dashboard form does and says where the number now stands.
func (c *Commands) save(ctx context.Context, l tracker.Listing) telegram.Reply {
	l.Source = "manual"
	if err := c.tracker.AddListing(ctx, l); err != nil {
		return telegram.Reply{Text: "Nothing was added: " + err.Error()}
	}
	in, err := c.tracker.Inbox(ctx, c.budget)
	if err != nil {
		return telegram.Reply{Text: fmt.Sprintf("Added %s, but reading the Inbox failed: %v", l.Phone, err)}
	}
	if inInbox(in, l.Phone) {
		return telegram.Reply{
			Text:    "Added " + l.Phone.String() + " to the Inbox.",
			Buttons: [][]telegram.Button{{{Text: "Queue " + l.Phone.String(), Data: "queue:" + l.Phone.String()}}},
		}
	}
	contacts, err := c.tracker.Contacts(ctx)
	if err != nil {
		return telegram.Reply{Text: fmt.Sprintf("Added %s, but reading the contacts failed: %v", l.Phone, err)}
	}
	if slices.ContainsFunc(contacts, func(s tracker.ContactSummary) bool { return s.Phone == l.Phone }) {
		return telegram.Reply{Text: l.Phone.String() + " already chats with you, so it is now a Contact reached by you, with no Opener."}
	}
	return telegram.Reply{Text: fmt.Sprintf("Added %s. Its price is over the Budget of Rp %s, so the Inbox hides it.", l.Phone, rupiah(c.budget))}
}
