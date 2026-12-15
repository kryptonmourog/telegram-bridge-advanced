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
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"

	"go.mau.fi/mautrix-telegram/pkg/connector/ids"
	"go.mau.fi/mautrix-telegram/pkg/gotd/bin"
	"go.mau.fi/mautrix-telegram/pkg/gotd/telegram"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
)

func TestUpdateChannelRoomCreation(t *testing.T) {
	tc := &TelegramClient{main: &TelegramConnector{}, metadata: &UserLoginMetadata{}}
	key := networkid.PortalKey{ID: ids.MakePortalID(ids.PeerTypeChannel, 42)}
	future := time.Now().Add(time.Hour).Truncate(time.Second)
	tc.notifyDefaults.set(notifyBroadcasts, future)
	tc.notifyDefaults.set(notifyChats, future.Add(time.Hour))
	for _, test := range []struct {
		name      string
		broadcast bool
		explicit  bool
		want      time.Time
	}{
		{"канал", true, false, future},
		{"супергруппа", false, false, future.Add(time.Hour)},
		{"явно включены", true, true, time.Unix(0, 0)},
		{"явно выключены", false, true, future.Add(2 * time.Hour)},
	} {
		t.Run(test.name, func(t *testing.T) {
			channel := &tg.Channel{ID: 42, Broadcast: test.broadcast, Megagroup: !test.broadcast, Title: test.name, Photo: &tg.ChatPhotoEmpty{}}
			evt := tc.channelUpdateResync(key, channel, nil)
			portal := &bridgev2.Portal{Portal: &database.Portal{PortalKey: key}}
			require.True(t, evt.ShouldCreatePortal())
			info, err := evt.GetChatInfo(t.Context(), portal)
			require.NoError(t, err)
			// Если передать Members из кратких сведений, bridgev2 пропустит GetChatInfo.
			require.Nil(t, info, "при вступлении нужны полные сведения с настройками уведомлений")

			full := &tg.ChannelFull{ID: 42}
			if test.explicit {
				full.NotifySettings.SetMuteUntil(int(test.want.Unix()))
			}
			info, _, err = tc.fullChatInfoForPortal(t.Context(), portal, &tg.MessagesChatFull{
				FullChat: full, Chats: []tg.ChatClass{channel},
			})
			require.NoError(t, err)
			require.NotNil(t, info.UserLocal)
			require.Equal(t, &test.want, info.UserLocal.MutedUntil)

			portal.MXID = "!existing:example.com"
			info, err = evt.GetChatInfo(t.Context(), portal)
			require.NoError(t, err)
			require.Equal(t, channel.Title, *info.Name)
			require.Nil(t, info.UserLocal, "обновление названия не должно менять уведомления")
		})
	}
}

func TestNotifyDefaultsPartialFetch(t *testing.T) {
	tc := &TelegramClient{main: &TelegramConnector{}, metadata: &UserLoginMetadata{}}
	want := time.Now().Add(time.Hour).Truncate(time.Second)
	calls := 0
	// Перехватываем запросы до отправки, без сети и сессии Telegram.
	tc.client = telegram.NewClient(1, "", telegram.Options{
		Middlewares: []telegram.Middleware{telegram.MiddlewareFunc(func(tg.Invoker) telegram.InvokeFunc {
			return func(_ context.Context, in bin.Encoder, out bin.Decoder) error {
				calls++
				switch in.(*tg.AccountGetNotifySettingsRequest).Peer.(type) {
				case *tg.InputNotifyChats:
					return errors.New("настройки групп недоступны")
				case *tg.InputNotifyBroadcasts:
					out.(*tg.PeerNotifySettings).SetMuteUntil(int(want.Unix()))
				default:
					t.Fatalf("лишний запрос %T", in)
				}
				return nil
			}
		})},
	})
	tc.fetchNotifyDefault(t.Context(), notifyChats, true)
	require.Nil(t, tc.effectiveMute(tg.PeerNotifySettings{}, notifyChats))
	key := networkid.PortalKey{ID: ids.MakePortalID(ids.PeerTypeChannel, 42)}
	portal := &bridgev2.Portal{Portal: &database.Portal{PortalKey: key}}
	response := &tg.MessagesChatFull{
		FullChat: &tg.ChannelFull{ID: 42},
		Chats:    []tg.ChatClass{&tg.Channel{ID: 42, Broadcast: true, Photo: &tg.ChatPhotoEmpty{}}},
	}
	for range 2 {
		info, _, err := tc.fullChatInfoForPortal(t.Context(), portal, response)
		require.NoError(t, err)
		require.Equal(t, &want, info.UserLocal.MutedUntil)
	}
	require.Equal(t, 2, calls)
}

func TestIsKnownTooLargeGroup(t *testing.T) {
	// max_member_count 1000, like the config of the home bridge.
	tc := &TelegramClient{main: &TelegramConnector{Config: TelegramConfig{MaxMemberCount: 1000}}}
	const channelID int64 = 1778220880

	assert.False(t, tc.isKnownTooLargeGroup(channelID), "nothing is known before the first fetch")

	tc.channelUpdateResync(networkid.PortalKey{}, &tg.Channel{ID: channelID, Megagroup: true, ParticipantsCount: 1131}, nil)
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
