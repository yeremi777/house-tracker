package whatsapp

import (
	"errors"
	"fmt"
	"testing"

	waLog "go.mau.fi/whatsmeow/util/log"
)

type recorded struct{ lines *[]string }

func (r recorded) Warnf(msg string, args ...any) {
	*r.lines = append(*r.lines, "WARN "+fmt.Sprintf(msg, args...))
}
func (r recorded) Errorf(msg string, args ...any) {
	*r.lines = append(*r.lines, "ERROR "+fmt.Sprintf(msg, args...))
}
func (r recorded) Infof(string, ...any)    {}
func (r recorded) Debugf(string, ...any)   {}
func (r recorded) Sub(string) waLog.Logger { return r }

func TestTheLoggerDropsOnlyTheUnansweredCloseWarning(t *testing.T) {
	var lines []string
	socket := quietClose{recorded{&lines}}.Sub("Socket")

	socket.Warnf("Error sending close to websocket: %v", errors.New("failed to close WebSocket: failed to read frame header: EOF"))
	socket.Warnf("Websocket read failed: %v", errors.New("timeout"))
	socket.Errorf("Error sending close to websocket: %v", errors.New("boom"))

	want := []string{"WARN Websocket read failed: timeout", "ERROR Error sending close to websocket: boom"}
	if fmt.Sprint(lines) != fmt.Sprint(want) {
		t.Errorf("logged %q, want %q", lines, want)
	}
}
