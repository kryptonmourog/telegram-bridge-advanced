package connector

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/event"

	"go.mau.fi/mautrix-telegram/pkg/connector/ids"
	"go.mau.fi/mautrix-telegram/pkg/gotd/bin"
	"go.mau.fi/mautrix-telegram/pkg/gotd/telegram"
	"go.mau.fi/mautrix-telegram/pkg/gotd/tg"
)

func TestLayer234TL(t *testing.T) {
	topic := &tg.ForumTopicDeleted{ID: 8}
	msg := &tg.MessageEmpty{ID: 92}
	for _, topics := range [][]tg.ForumTopicClass{nil, {}, {topic}} {
		full := &tg.MessagesDialogs{Topics: topics, Messages: []tg.MessageClass{msg}}
		paged := &tg.MessagesDialogsSlice{Topics: topics, Count: 1, Messages: []tg.MessageClass{msg}}
		peer := &tg.MessagesPeerDialogs{Topics: topics, Messages: []tg.MessageClass{msg}}
		checkTLRoundTrip(t, full, &tg.MessagesDialogs{})
		checkTLRoundTrip(t, paged, &tg.MessagesDialogsSlice{})
		checkTLRoundTrip(t, peer, &tg.MessagesPeerDialogs{})

		checkTLRoundTrip(t, &tg.UpdatesDifferenceSlice{Topics: topics, NewMessages: []tg.MessageClass{msg}}, &tg.UpdatesDifferenceSlice{})
		checkTLRoundTrip(t, &tg.UpdatesDifference{Topics: topics, NewMessages: []tg.MessageClass{msg}}, &tg.UpdatesDifference{})
		checkTLRoundTrip(t, &tg.UpdatesChannelDifference{Topics: topics, NewMessages: []tg.MessageClass{msg}}, &tg.UpdatesChannelDifference{})
		checkTLRoundTrip(t, &tg.UpdatesChannelDifferenceTooLong{
			Topics: topics, Messages: []tg.MessageClass{msg}, Dialog: &tg.Dialog{Peer: &tg.PeerChannel{ChannelID: 42}},
		}, &tg.UpdatesChannelDifferenceTooLong{})
	}
	req := &tg.MessagesGetForumTopicsRequest{
		Peer: &tg.InputPeerChannel{ChannelID: 42}, OffsetTopic: 8, OffsetID: 92, OffsetDate: 123, Limit: 100,
	}
	withoutFilter := &tg.MessagesGetForumTopicsRequest{}
	checkTLRoundTrip(t, req, withoutFilter)
	_, hasFilter := withoutFilter.GetClosed()
	require.False(t, hasFilter)
	req.SetClosed(false)
	decoded := &tg.MessagesGetForumTopicsRequest{}
	checkTLRoundTrip(t, req, decoded)
	closed, hasClosed := decoded.GetClosed()
	require.True(t, hasClosed)
	require.False(t, closed)

	update := &tg.UpdateChannelTooLong{ChannelID: 42}
	checkTLRoundTrip(t, update, &tg.UpdateChannelTooLong{})
	update.SetLastMsgID(92)
	update.SetLastMsgDate(123)
	decodedUpdate := &tg.UpdateChannelTooLong{}
	checkTLRoundTrip(t, update, decodedUpdate)
	_, hasPts := decodedUpdate.GetPts()
	require.False(t, hasPts)
	lastID, hasLastID := decodedUpdate.GetLastMsgID()
	lastDate, hasLastDate := decodedUpdate.GetLastMsgDate()
	require.True(t, hasLastID)
	require.True(t, hasLastDate)
	require.Equal(t, 92, lastID)
	require.Equal(t, 123, lastDate)
}

func checkTLRoundTrip[T interface {
	bin.Encoder
	bin.Decoder
}](t *testing.T, original, decoded T) {
	t.Helper()
	var wire bin.Buffer
	require.NoError(t, original.Encode(&wire))
	require.NoError(t, decoded.Decode(&wire))
	require.Empty(t, wire.Buf)
	var encodedAgain bin.Buffer
	require.NoError(t, decoded.Encode(&encodedAgain))
	var originalWire bin.Buffer
	require.NoError(t, original.Encode(&originalWire))
	require.Equal(t, originalWire.Buf, encodedAgain.Buf)
}

func TestWidgetPlaceholder(t *testing.T) {
	widget := &tg.MessageMediaWidget{Width: 100, Height: 20, Payload: []byte{0, 0xff}}
	decoded := &tg.MessageMediaWidget{}
	checkTLRoundTrip(t, widget, decoded)
	require.Equal(t, widget.Payload, decoded.Payload)
	tc := &TelegramClient{
		main: &TelegramConnector{}, metadata: &UserLoginMetadata{}, client: &telegram.Client{},
	}
	tc.folderSpaces = &folderSpaceManager{tc: tc}
	meta := &PortalMetadata{Settings: &RoomSettings{}}
	portal := &bridgev2.Portal{Portal: &database.Portal{
		PortalKey: networkid.PortalKey{ID: ids.MakePortalID(ids.PeerTypeChannel, 42)},
		Metadata:  meta,
	}}
	msg := &tg.Message{ID: 92, PeerID: &tg.PeerChannel{ChannelID: 42}, Message: "Widget caption"}
	msg.SetMedia(decoded)
	markup := &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{
		{Text: "Continue", Type: &tg.InlineButtonTypeCallback{Data: []byte{0, 0xff}}},
	}}}}
	msg.SetReplyMarkup(markup)
	for _, lang := range []string{"en", "ru"} {
		tc.main.Config.FolderSpaces.DefaultLanguage = lang
		converted, err := tc.convertToMatrix(t.Context(), portal, nil, msg)
		require.NoError(t, err)
		require.Len(t, converted.Parts, 1)
		part := converted.Parts[0]
		require.Equal(t, event.MsgNotice, part.Content.MsgType)
		require.Contains(t, part.Content.Body, mediaFailureText(lang, "unsupported"))
		require.Contains(t, part.Content.Body, "Widget caption")
		require.Contains(t, part.Content.Body, "1. Continue")
		require.Contains(t, part.Content.FormattedBody, "https://t.me/c/42/92")
		require.Equal(t, []byte{0, 0xff}, part.DBMetadata.(*MessageMetadata).Buttons.Buttons[0].Data)
	}

	meta.Settings.NoButtons = true
	converted, err := tc.convertToMatrix(t.Context(), portal, nil, msg)
	require.NoError(t, err)
	require.Len(t, converted.Parts, 1)
	require.NotContains(t, converted.Parts[0].Content.Body, "Continue")
	require.Nil(t, converted.Parts[0].DBMetadata.(*MessageMetadata).Buttons)

	widgetHash := converted.Parts[0].DBMetadata.(*MessageMetadata).ContentHash
	decoded.Payload = []byte("different widget, same placeholder")
	updated, err := tc.convertToMatrix(t.Context(), portal, nil, msg)
	require.NoError(t, err)
	require.Equal(t, widgetHash, updated.Parts[0].DBMetadata.(*MessageMetadata).ContentHash)

	plain := &tg.Message{ID: msg.ID, PeerID: msg.PeerID, Message: msg.Message}
	updated, err = tc.convertToMatrix(t.Context(), portal, nil, plain)
	require.NoError(t, err)
	require.NotEqual(t, widgetHash, updated.Parts[0].DBMetadata.(*MessageMetadata).ContentHash)
}

func TestCommunityFullMute(t *testing.T) {
	tc := &TelegramClient{main: &TelegramConnector{}, metadata: &UserLoginMetadata{}}
	tc.main.Config.BridgeCommunities = true
	full := &tg.CommunityFull{ID: 42}
	community := &tg.Community{ID: 42, Photo: &tg.ChatPhotoEmpty{}}
	response := &tg.MessagesChatFull{
		FullChat: full,
		Chats:    []tg.ChatClass{community},
	}
	key := ids.MakePortalID(ids.PeerTypeChannel, 42)
	portal := &bridgev2.Portal{Portal: &database.Portal{PortalKey: networkid.PortalKey{ID: key}}}
	evt := tc.channelUpdateResync(portal.PortalKey, nil, community)
	chatInfo, err := evt.GetChatInfo(t.Context(), portal)
	require.NoError(t, err)
	require.Nil(t, chatInfo)
	chatInfo, _, err = tc.fullChatInfoForPortal(t.Context(), portal, response)
	require.NoError(t, err)
	require.Nil(t, chatInfo.UserLocal)

	full.SetNotifySettings(tg.PeerNotifySettings{})
	chatInfo, _, err = tc.wrapFullChatInfo(t.Context(), key, response)
	require.NoError(t, err)
	require.NotNil(t, chatInfo.UserLocal)
	require.Nil(t, chatInfo.UserLocal.MutedUntil)

	defaultUntil := time.Unix(1950000000, 0)
	tc.notifyDefaults.set(notifyChats, defaultUntil)
	chatInfo, _, err = tc.fullChatInfoForPortal(t.Context(), portal, response)
	require.NoError(t, err)
	require.Equal(t, defaultUntil, *chatInfo.UserLocal.MutedUntil)

	var explicit tg.PeerNotifySettings
	explicit.SetMuteUntil(1960000000)
	full.SetNotifySettings(explicit)
	chatInfo, _, err = tc.wrapFullChatInfo(t.Context(), key, response)
	require.NoError(t, err)
	require.Equal(t, time.Unix(1960000000, 0), *chatInfo.UserLocal.MutedUntil)
}

func TestCallWithoutDiscardReason(t *testing.T) {
	tc := &TelegramClient{main: &TelegramConnector{}, metadata: &UserLoginMetadata{}}
	tc.folderSpaces = &folderSpaceManager{tc: tc}
	tc.main.Config.FolderSpaces.DefaultLanguage = "ru"
	call := &tg.MessageService{ID: 92, PeerID: &tg.PeerChannel{ChannelID: 42},
		Action: &tg.MessageActionPhoneCall{Video: true, Duration: 65}}
	converted, err := tc.convertServiceToMatrix(t.Context(), nil, nil, call)
	require.NoError(t, err)
	require.Equal(t, "Видеозвонок завершён (1 мин 5 с)", converted.Parts[0].Content.Body)

	call.Action = &tg.MessageActionGroupCallScheduled{ScheduleDate: 1920000000}
	converted, err = tc.convertServiceToMatrix(t.Context(), nil, nil, call)
	require.NoError(t, err)
	require.Contains(t, converted.Parts[0].Content.Body, "Видеочат запланирован")
	require.Equal(t, event.BeeperActionMessageType("call_scheduled"), converted.Parts[0].Content.BeeperActionMessage.Type)
	require.Equal(t, bridgev2.EventSender{}, tc.getEventSender(call, true))
}

func TestForumTopicRecoveryChecksParentSize(t *testing.T) {
	tc := &TelegramClient{main: &TelegramConnector{}, metadata: &UserLoginMetadata{}}
	tc.main.Config.MaxMemberCount = 100
	tc.channelMemberCounts.Store(int64(42), channelMemberCount{count: 101, fetchedAt: time.Now()})
	channel := &tg.Channel{ID: 42, Forum: true, Megagroup: true, Photo: &tg.ChatPhotoEmpty{}}
	topic := &tg.ForumTopic{ID: 8}
	info, err := tc.wrapForumTopicInfo(t.Context(), ids.MakeTopicPortalID(42, topic.ID), channel.AsInputPeer(), channel, topic)
	require.ErrorContains(t, err, "too many participants (101)")
	require.Nil(t, info)
	require.Zero(t, channel.ParticipantsCount)
}

func TestForumTopicPagination(t *testing.T) {
	for _, byCreateDate := range []bool{false, true} {
		calls := 0
		list := telegram.MiddlewareFunc(func(tg.Invoker) telegram.InvokeFunc {
			return func(_ context.Context, input bin.Encoder, output bin.Decoder) error {
				req := input.(*tg.MessagesGetForumTopicsRequest)
				_, filtered := req.GetClosed()
				require.False(t, filtered)
				page := output.(*tg.MessagesForumTopics)
				page.Count, page.OrderByCreateDate = 3, byCreateDate
				calls++
				switch calls {
				case 1:
					require.Zero(t, req.OffsetTopic)
					page.Topics = []tg.ForumTopicClass{&tg.ForumTopic{ID: 8, Date: 100, TopMessage: 92}}
					page.Messages = []tg.MessageClass{&tg.Message{ID: 92, Date: 120}}
				case 2:
					require.Equal(t, 8, req.OffsetTopic)
					require.Equal(t, 92, req.OffsetID)
					if byCreateDate {
						require.Equal(t, 100, req.OffsetDate)
					} else {
						require.Equal(t, 120, req.OffsetDate)
					}
					page.Topics = []tg.ForumTopicClass{&tg.ForumTopic{ID: 8}, &tg.ForumTopic{ID: 4, Closed: true}}
				case 3:
					require.Equal(t, 4, req.OffsetTopic)
					page.Topics = []tg.ForumTopicClass{&tg.ForumTopic{ID: 4, Closed: true}}
				default:
					t.Fatal("repeated topic page")
				}
				return nil
			}
		})
		tc := &TelegramClient{client: telegram.NewClient(telegram.TestAppID, telegram.TestAppHash, telegram.Options{
			Middlewares: []telegram.Middleware{list},
		})}
		topics, err := tc.listForumTopics(t.Context(), &tg.Channel{ID: 42, Forum: true})
		require.NoError(t, err)
		require.Equal(t, 3, calls)
		require.Len(t, topics, 2)
		require.Equal(t, 8, topics[0].ID)
		require.True(t, topics[1].Closed)
	}
}

func TestChannelReactionsAndButtonPermissions(t *testing.T) {
	tc := &TelegramClient{main: &TelegramConnector{}, metadata: &UserLoginMetadata{}}
	channel := &tg.Channel{ID: 42, Broadcast: true, Photo: &tg.ChatPhotoEmpty{}}
	full := &tg.ChannelFull{ID: 42}
	full.NotifySettings.SetMuteUntil(1950000000)
	response := &tg.MessagesChatFull{FullChat: full, Chats: []tg.ChatClass{channel}}
	meta := &PortalMetadata{AllowedReactions: []string{"👍"}}
	portal := &bridgev2.Portal{Portal: &database.Portal{
		PortalKey: networkid.PortalKey{ID: ids.MakePortalID(ids.PeerTypeChannel, 42)},
		Metadata:  meta,
	}}
	ctx := t.Context()
	info, _, err := tc.wrapFullChatInfo(ctx, portal.ID, response)
	require.NoError(t, err)
	info.ExtraUpdates(ctx, portal)
	require.Equal(t, []string{}, meta.AllowedReactions)
	require.Equal(t, event.CapLevelRejected, tc.GetCapabilities(ctx, portal).Reaction)
	require.Equal(t, time.Unix(1950000000, 0), *info.UserLocal.MutedUntil)
	// Номерные реакции в Matrix нужны для кнопок, даже когда Telegram запрещает реакции на пост.
	require.Equal(t, *anyonePowerLevel, info.Members.PowerLevels.Events[event.EventReaction])
	require.Equal(t, *postMessagesPowerLevel, *info.Members.PowerLevels.EventsDefault)

	full.SetAvailableReactions(&tg.ChatReactionsAll{})
	info, _, err = tc.wrapFullChatInfo(ctx, portal.ID, response)
	require.NoError(t, err)
	info.ExtraUpdates(ctx, portal)
	require.Nil(t, meta.AllowedReactions)
}
