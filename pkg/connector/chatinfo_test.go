// mautrix-telegram - A Matrix-Telegram puppeting bridge.
// Copyright (C) 2026 kryptonmourog
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package connector

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestIsKnownTooLargeGroup(t *testing.T) {
	// max_member_count 1000, like the config of the home bridge.
	tc := &TelegramClient{main: &TelegramConnector{Config: TelegramConfig{MaxMemberCount: 1000}}}
	const channelID int64 = 1778220880

	assert.False(t, tc.isKnownTooLargeGroup(channelID), "nothing is known before the first fetch")

	tc.channelMemberCounts.Store(channelID, channelMemberCount{count: 1131, fetchedAt: time.Now()})
	assert.True(t, tc.isKnownTooLargeGroup(channelID), "a fresh count over the limit skips the chat")

	tc.channelMemberCounts.Store(channelID, channelMemberCount{count: 1000, fetchedAt: time.Now()})
	assert.False(t, tc.isKnownTooLargeGroup(channelID), "the limit itself is bridgeable")

	tc.channelMemberCounts.Store(channelID, channelMemberCount{count: 1131, fetchedAt: time.Now().Add(-2 * time.Hour)})
	assert.False(t, tc.isKnownTooLargeGroup(channelID), "an old count is fetched again")

	tc.channelMemberCounts.Store(channelID, channelMemberCount{count: 1131, fetchedAt: time.Now()})
	assert.False(t, tc.isKnownTooLargeGroup(channelID+1), "other channels are not affected")

	tc.main.Config.MaxMemberCount = -1
	assert.False(t, tc.isKnownTooLargeGroup(channelID), "without a limit every group is bridged")
}
