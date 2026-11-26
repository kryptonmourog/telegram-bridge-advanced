package connector

import (
	"testing"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

func TestChannelPostReceipt(t *testing.T) {
	key := networkid.PortalKey{ID: "channel:123"}
	portal := &bridgev2.Portal{Portal: &database.Portal{PortalKey: key}}
	post := &database.Message{Room: key, ID: "123.5"}
	for _, tc := range []struct {
		name   string
		change func(*bridgev2.MatrixReadReceipt)
		want   bool
	}{
		{"main timeline", func(r *bridgev2.MatrixReadReceipt) { r.Receipt.ThreadID = "main" }, true},
		{"implicit", func(r *bridgev2.MatrixReadReceipt) { r.Implicit = true }, false},
		{"unknown event", func(r *bridgev2.MatrixReadReceipt) { r.ExactMessage = nil }, false},
		{"thread receipt", func(r *bridgev2.MatrixReadReceipt) { r.Receipt.ThreadID = "$root" }, false},
		{"thread message", func(r *bridgev2.MatrixReadReceipt) { r.ExactMessage.ThreadRoot = "123.4" }, false},
		{"other portal", func(r *bridgev2.MatrixReadReceipt) { r.ExactMessage.Room.ID = "channel:456" }, false},
		{"other channel", func(r *bridgev2.MatrixReadReceipt) { r.ExactMessage.ID = "456.5" }, false},
		{"zero ID", func(r *bridgev2.MatrixReadReceipt) { r.ExactMessage.ID = "123.0" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message := *post
			receipt := &bridgev2.MatrixReadReceipt{Portal: portal, ExactMessage: &message}
			tc.change(receipt)
			if got := isChannelPostReceipt(receipt, 123); got != tc.want {
				t.Fatalf("isChannelPostReceipt = %t, want %t", got, tc.want)
			}
		})
	}
}
