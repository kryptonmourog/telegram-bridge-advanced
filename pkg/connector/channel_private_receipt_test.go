//go:build cgo

package connector

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.mau.fi/util/dbutil"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/appservice"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
	"maunium.net/go/mautrix/bridgev2/commands"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/matrix"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/simplevent"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// Запросы отметок проходят через ASIntent и HTTP-клиент mautrix до подменённого транспорта.
type receiptServer struct {
	bridgev2.MatrixConnector
	t      *testing.T
	user   bridgev2.MatrixAPI
	paths  []string
	bodies []map[string]string
	refuse bool
}

func (s *receiptServer) Init(*bridgev2.Bridge) {}
func (s *receiptServer) GetCapabilities() *bridgev2.MatrixCapabilities {
	return &bridgev2.MatrixCapabilities{}
}
func (s *receiptServer) BotIntent() bridgev2.MatrixAPI                   { return receiptSender{} }
func (s *receiptServer) GhostIntent(networkid.UserID) bridgev2.MatrixAPI { return receiptSender{} }
func (s *receiptServer) NewUserIntent(context.Context, id.UserID, string) (bridgev2.MatrixAPI, string, error) {
	return s.user, "", nil
}
func (s *receiptServer) ParseGhostMXID(id.UserID) (networkid.UserID, bool) { return "", false }

type receiptSender struct{ bridgev2.MatrixAPI }

func (receiptSender) GetMXID() id.UserID   { return "@bot:example.org" }
func (receiptSender) IsDoublePuppet() bool { return false }
func (receiptSender) SendMessage(_ context.Context, _ id.RoomID, _ event.Type, _ *event.Content, extra *bridgev2.MatrixSendExtra) (*mautrix.RespSendEvent, error) {
	return &mautrix.RespSendEvent{EventID: id.EventID("$" + string(extra.MessageMeta.ID))}, nil
}

func (s *receiptServer) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	require.Equal(s.t, http.MethodPost, req.Method)
	var content map[string]string
	require.NoError(s.t, json.NewDecoder(req.Body).Decode(&content))
	s.paths = append(s.paths, req.URL.Path)
	s.bodies = append(s.bodies, content)
	status, body := 200, "{}"
	if s.refuse {
		status, body = 403, `{"errcode":"M_FORBIDDEN","error":"denied"}`
	}
	return &http.Response{StatusCode: status, Request: req, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

type receiptLogin struct {
	*TelegramClient
	received []id.EventID
}

func (l *receiptLogin) IsLoggedIn() bool { return true }
func (l *receiptLogin) HandleMatrixReadReceipt(_ context.Context, receipt *bridgev2.MatrixReadReceipt) error {
	l.received = append(l.received, receipt.EventID)
	return nil
}

func TestChannelPrivateReceipts(t *testing.T) {
	ctx := t.Context()
	const user = id.UserID("@test:example.org")
	const room = id.RoomID("!channel:example.org")
	const path = "/_matrix/client/v3/rooms/!channel:example.org/"
	srv := &receiptServer{t: t}
	client, err := mautrix.NewClient("https://example.org", user, "")
	require.NoError(t, err)
	client.Client.Transport = srv
	as := appservice.Create()
	as.Registration = &appservice.Registration{SenderLocalpart: "bot"}
	as.HomeserverDomain = "example.org"
	as.DoublePuppetValue = "test"
	require.NoError(t, as.SetHomeserverURL("https://example.org"))
	dp := as.NewDoublePuppetIntent(user, client)
	srv.user = (&matrix.Connector{Bot: dp, Config: &bridgeconfig.Config{}}).BotIntent()

	raw, err := dbutil.NewWithDialect("file::memory:?_foreign_keys=on", "sqlite3")
	require.NoError(t, err)
	raw.RawDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.RawDB.Close() })
	network := &TelegramConnector{}
	br := bridgev2.NewBridge("test", raw, zerolog.Nop(), &bridgeconfig.BridgeConfig{}, srv, network, commands.NewProcessor)
	br.BackgroundCtx = ctx
	require.NoError(t, br.DB.Upgrade(ctx))
	require.NoError(t, br.DB.User.Insert(ctx, &database.User{MXID: user}))
	require.NoError(t, br.DB.UserLogin.Insert(ctx, &database.UserLogin{ID: "10", UserMXID: user, Metadata: &UserLoginMetadata{}}))
	login, err := br.GetExistingUserLoginByID(ctx, "10")
	require.NoError(t, err)
	require.NotNil(t, login)
	t.Cleanup(login.BridgeState.Destroy)
	src := &receiptLogin{TelegramClient: login.Client.(*TelegramClient)}
	login.Client = src
	portal, err := br.GetPortalByKey(ctx, networkid.PortalKey{ID: "channel:42", Receiver: login.ID})
	require.NoError(t, err)
	portal.MXID, portal.Metadata = room, &PortalMetadata{}
	require.NoError(t, portal.Save(ctx))
	require.True(t, network.UsePrivateReceipts(portal))

	post := func(mid networkid.MessageID, ts time.Time) *bridgev2.BackfillMessage {
		return &bridgev2.BackfillMessage{ID: mid, Timestamp: ts, ConvertedMessage: &bridgev2.ConvertedMessage{
			Parts: []*bridgev2.ConvertedMessagePart{{Type: event.EventMessage, Content: &event.MessageEventContent{Body: string(mid)}}},
		}}
	}
	ts := time.Unix(1700000000, 0)
	first, next := post("42.1", ts), post("42.2", ts.Add(time.Minute))
	comment := post("comment", ts.Add(2*time.Minute))
	comment.ThreadRoot = &first.ID
	require.NoError(t, portal.Internal().SendLegacyBackfill(ctx, login, []*bridgev2.BackfillMessage{first, comment}, true))
	require.NoError(t, portal.Internal().SendLegacyBackfill(ctx, login, []*bridgev2.BackfillMessage{next}, false))
	require.Equal(t, []string{path + "read_markers"}, srv.paths)
	private := func(target string) map[string]string {
		return map[string]string{"m.read.private": target, "m.fully_read": target}
	}
	require.Equal(t, private("$42.1"), srv.bodies[0])
	src.markOwnMessageRead(ctx, portal, first.ID)
	require.Len(t, srv.bodies, 2)
	require.Equal(t, private("$42.1"), srv.bodies[1])

	remote := &simplevent.Receipt{EventMeta: simplevent.EventMeta{
		Type: bridgev2.RemoteEventReadReceipt, PortalKey: portal.PortalKey, Sender: bridgev2.EventSender{IsFromMe: true},
	}, LastTarget: next.ID}
	checkLastRead := func(expected time.Time) {
		t.Helper()
		up, err := br.DB.UserPortal.Get(ctx, login.UserLogin, portal.PortalKey)
		require.NoError(t, err)
		require.NotNil(t, up)
		require.True(t, expected.Equal(up.LastRead))
	}
	srv.refuse = true
	result := portal.Internal().HandleRemoteReadReceipt(ctx, login, remote)
	require.ErrorIs(t, result.Error, mautrix.MForbidden)
	checkLastRead(first.Timestamp)
	srv.refuse = false
	remote.LastTarget, remote.ThreadRoot = comment.ID, first.ID
	require.True(t, portal.Internal().HandleRemoteReadReceipt(ctx, login, remote).Success)
	checkLastRead(first.Timestamp)
	remote.LastTarget, remote.ThreadRoot = next.ID, ""
	require.True(t, portal.Internal().HandleRemoteReadReceipt(ctx, login, remote).Success)
	checkLastRead(next.Timestamp)
	require.Equal(t, []string{path + "read_markers", path + "read_markers", path + "read_markers", path + "receipt/m.read.private/$comment", path + "read_markers"}, srv.paths)
	require.Equal(t, []map[string]string{private("$42.1"), private("$42.1"), private("$42.2"), {"thread_id": "$42.1"}, private("$42.2")}, srv.bodies)

	// Только публичное чтение должно дойти до обработчика Telegram.
	for _, typ := range []event.ReceiptType{event.ReceiptTypeReadPrivate, event.ReceiptTypeRead} {
		evt := &event.Event{Type: event.EphemeralEventReceipt, RoomID: room, Content: event.Content{Parsed: &event.ReceiptEventContent{
			"$42.2": {typ: {user: {Timestamp: next.Timestamp}}},
		}}}
		require.True(t, portal.Internal().HandleMatrixReceipts(ctx, evt).Success)
		if typ == event.ReceiptTypeReadPrivate {
			require.Empty(t, src.received)
		}
	}
	require.Equal(t, []id.EventID{"$42.2"}, src.received)
}
