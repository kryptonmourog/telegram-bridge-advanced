package main

import (
	"testing"

	"github.com/stretchr/testify/require"
	"maunium.net/go/mautrix/bridgev2/matrix/mxmain"
)

func TestForkVersion(t *testing.T) {
	for _, tc := range []struct{ base, tag, want string }{
		{"26.12", "v0.2612.0-adv.4", "v0.2612.0-adv.4"},
		{"26.12.1", "v0.2612.1-adv.10", "v0.2612.1-adv.10"},
		{"26.12", "v0.2612.0", "v26.12"},
		{"26.12", "v0.2611.0-adv.3", "v26.12+dev.12345678"},
		{"26.12", "v0.2612.0-adv.0", "v26.12+dev.12345678"},
		{"26.12", "", "v26.12+dev.12345678"},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			bridge := &mxmain.BridgeMain{Name: "mautrix-telegram", Version: tc.base, SemCalVer: true}
			applyForkVersion(bridge, tc.tag)
			bridge.InitVersion(tc.tag, "1234567890", "")
			require.Equal(t, tc.want, bridge.Version)
		})
	}
}
