package commands

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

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

// addForm is the listing the operator is adding through /add, one step at a time; id ties its buttons to this form.
type addForm struct {
	id      int
	step    addStep
	listing tracker.Listing
}

const formClosed = "That form is no longer open. Send /add to start again."

func (f *addForm) button(text, choice string) telegram.Button {
	return telegram.Button{Text: text, Data: fmt.Sprintf("add:%d:%s", f.id, choice)}
}

// prompt asks for the current step, after problem when the last answer could not be read.
func (f *addForm) prompt(problem string) telegram.Reply {
	var r telegram.Reply
	cancel := f.button("Cancel", "cancel")
	switch f.step {
	case stepNumber:
		r = telegram.Reply{Text: "Add listing, step 1 of 4: send the WhatsApp number, such as 081234567890.", Buttons: [][]telegram.Button{{cancel}}}
	case stepHouseType:
		r = telegram.Reply{Text: "Step 2 of 4: house type?", Buttons: [][]telegram.Button{{f.button("Kost", "kost"), f.button("Kontrakan", "kontrakan"), cancel}}}
	case stepPrice:
		r = telegram.Reply{Text: "Step 3 of 4: send the monthly price, such as 1,2jt.", Buttons: [][]telegram.Button{{f.button("No price", "no-price"), cancel}}}
	case stepNote:
		r = telegram.Reply{Text: "Step 4 of 4: send a note about the place.", Buttons: [][]telegram.Button{{f.button("No note", "no-note"), cancel}}}
	case stepConfirm:
		r = telegram.Reply{Text: "Add this to the Inbox?\n" + f.summary(), Buttons: [][]telegram.Button{{f.button("Add to Inbox", "save"), cancel}}}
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
func (c *Commands) fill(text string) telegram.Reply {
	f := c.form
	if text == "" {
		return f.prompt("Send the answer as text.")
	}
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
func (c *Commands) pressAdd(ctx context.Context, data string) telegram.Reply {
	f := c.form
	id, choice, _ := strings.Cut(data, ":")
	if f == nil || id != strconv.Itoa(f.id) {
		return telegram.Reply{Text: formClosed}
	}
	switch {
	case choice == "cancel":
		c.form = nil
		return telegram.Reply{Text: "Add listing cancelled."}
	case (choice == "kost" || choice == "kontrakan") && f.step == stepHouseType:
		return c.fill(choice)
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

// save adds the listing by hand and says where its number now stands.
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
	if i := slices.IndexFunc(contacts, func(s tracker.ContactSummary) bool { return s.Phone == l.Phone }); i >= 0 {
		if contacts[i].ReachedBy == tracker.ReachedByYou {
			return telegram.Reply{Text: l.Phone.String() + " already chats with you, so it is now a Contact reached by you, with no Opener."}
		}
		return telegram.Reply{Text: fmt.Sprintf("Added the listing to %s, which is already a Contact (%s).", l.Phone, contacts[i].Status)}
	}
	return telegram.Reply{Text: fmt.Sprintf("Added %s. Its price is over the Budget of Rp %s, so the Inbox hides it.", l.Phone, rupiah(c.budget))}
}
