// mautrix-telegram - A Matrix-Telegram puppeting bridge.
// Copyright (C) 2025 Sumner Evans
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
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"text/template"

	up "go.mau.fi/util/configupgrade"
	"gopkg.in/yaml.v3"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
	"maunium.net/go/mautrix/id"

	"go.mau.fi/mautrix-telegram/pkg/connector/media"
)

var _ bridgev2.ConfigValidatingNetwork = (*TelegramConnector)(nil)

type MemberListConfig struct {
	MaxInitialSync        int  `yaml:"max_initial_sync"`
	SyncBroadcastChannels bool `yaml:"sync_broadcast_channels"`
	SkipDeleted           bool `yaml:"skip_deleted"`
}

func (c MemberListConfig) NormalizedMaxInitialSync() int {
	if c.MaxInitialSync < 0 {
		return 10_000
	}
	return c.MaxInitialSync
}

type DeviceInfo struct {
	DeviceModel    string `yaml:"device_model"`
	SystemVersion  string `yaml:"system_version"`
	AppVersion     string `yaml:"app_version"`
	SystemLangCode string `yaml:"system_lang_code"`
	LangCode       string `yaml:"lang_code"`
}

type ProxyConfig struct {
	Type     string `yaml:"type"`
	Address  string `yaml:"address"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

type TelegramConfig struct {
	APIID   int    `yaml:"api_id"`
	APIHash string `yaml:"api_hash"`

	DeviceInfo      DeviceInfo                  `yaml:"device_info"`
	AnimatedSticker media.AnimatedStickerConfig `yaml:"animated_sticker"`
	MemberList      MemberListConfig            `yaml:"member_list"`

	Ping struct {
		IntervalSeconds int `yaml:"interval_seconds"`
		TimeoutSeconds  int `yaml:"timeout_seconds"`
	} `yaml:"ping"`

	ProxyConfig ProxyConfig `yaml:"proxy"`
	ProxyDCs    []int       `yaml:"proxy_dcs"`

	Sync struct {
		UpdateLimit      int  `yaml:"update_limit"`
		CreateLimit      int  `yaml:"create_limit"`
		LoginLimit       int  `yaml:"login_sync_limit"`
		DirectChats      bool `yaml:"direct_chats"`
		TopicUpdateLimit int  `yaml:"topic_update_limit"`
		TopicCreateLimit int  `yaml:"topic_create_limit"`
	} `yaml:"sync"`

	Takeout struct {
		DialogSync       bool `yaml:"dialog_sync"`
		ForwardBackfill  bool `yaml:"forward_backfill"`
		BackwardBackfill bool `yaml:"backward_backfill"`
	} `yaml:"takeout"`

	ContactAvatars                       bool                `yaml:"contact_avatars"`
	ContactNames                         bool                `yaml:"contact_names"`
	MaxMemberCount                       int                 `yaml:"max_member_count"`
	MaxTelegramDelete                    int                 `yaml:"max_telegram_delete"`
	FolderSpaces                         FolderSpacesConfig  `yaml:"folder_spaces"`
	AlwaysCustomEmojiReaction            bool                `yaml:"always_custom_emoji_reaction"`
	SavedMessagesAvatar                  id.ContentURIString `yaml:"saved_message_avatar"`
	AlwaysTombstoneOnSupergroupMigration bool                `yaml:"always_tombstone_on_supergroup_migration"`
	ImageAsFilePixels                    int                 `yaml:"image_as_file_pixels"`
	DisableViewOnce                      bool                `yaml:"disable_view_once"`
	VideoURLPreviewAsFile                bool                `yaml:"video_url_preview_as_file"`
	MatrixRequestTimeout                 string              `yaml:"matrix_request_timeout"`
	DirectMediaScope                     string              `yaml:"direct_media_scope"`
	BackfillSplitMediaMB                 int64               `yaml:"backfill_split_media_mb"`
	MaxInitialMessagesOverride           map[string]int      `yaml:"max_initial_messages_override"`
	PersonalChannels                     bool                `yaml:"personal_channels"`
	EncryptedDirectMedia                 string              `yaml:"encrypted_direct_media"`
	CommentPoll                          CommentPollConfig   `yaml:"comment_poll"`
	SkipMedia                            []SkipMediaRule     `yaml:"skip_media"`
	BridgeCommunities                    bool                `yaml:"bridge_communities"`
	ExtEvPolls                           bool                `yaml:"extev_polls"`
	DisplaynameTemplate                  string              `yaml:"displayname_template"`
	displaynameTemplate                  *template.Template  `yaml:"-"`
}

// CommentPollConfig sets how comments are fetched from discussion groups that send no updates (ones the
// user isn't a member of).
type CommentPollConfig struct {
	OnReadSeconds     int `yaml:"on_read_seconds"`
	BackgroundMinutes int `yaml:"background_minutes"`
	BackgroundHours   int `yaml:"background_hours"`
}

const (
	EncryptedDirectMediaOff   = "off"
	EncryptedDirectMediaLarge = "large"
	EncryptedDirectMediaAll   = "all"
)

const (
	DirectMediaScopeAll      = "all"
	DirectMediaScopeChannels = "channels"
	DirectMediaScopeOff      = "off"
)

func (c TelegramConfig) GetDirectMediaScope() string {
	if c.DirectMediaScope == "" {
		return DirectMediaScopeChannels
	}
	return c.DirectMediaScope
}

// SkipMediaRule matches files that aren't bridged, see skip_media in the example config.
type SkipMediaRule struct {
	Portal    string `yaml:"portal"`
	Message   string `yaml:"message"`
	MinSizeMB int64  `yaml:"min_size_mb"`
}

// ShouldSkipMedia reports whether a file of the message must not be bridged.
func (c TelegramConfig) ShouldSkipMedia(portalID, messageID string, size int64) bool {
	for _, rule := range c.SkipMedia {
		if rule.Portal == "" || rule.Portal != portalID {
			continue
		}
		if rule.Message != "" && rule.Message != messageID {
			continue
		}
		if rule.MinSizeMB > 0 && size < rule.MinSizeMB*1024*1024 {
			continue
		}
		return true
	}
	return false
}

func (c TelegramConfig) ShouldBridge(participantCount int) bool {
	return c.MaxMemberCount < 0 || participantCount <= c.MaxMemberCount
}

func (c TelegramConfig) ShouldBridgeDeletion(deletedMessageCount int) bool {
	return c.MaxTelegramDelete < 0 || deletedMessageCount <= c.MaxTelegramDelete
}

type DisplaynameParams struct {
	FullName  string
	FirstName string
	LastName  string
	Username  string
	UserID    int64
	Deleted   bool
}

func (c *TelegramConfig) FormatDisplayname(firstName, lastName, username string, deleted bool, userID int64) string {
	var buf strings.Builder
	err := c.displaynameTemplate.Execute(&buf, DisplaynameParams{
		FullName:  strings.TrimSpace(firstName + " " + lastName),
		FirstName: firstName,
		LastName:  lastName,
		Username:  username,
		UserID:    userID,
		Deleted:   deleted,
	})
	if err != nil {
		panic(fmt.Errorf("displayname template is broken: %w", err))
	}
	return buf.String()
}

type umConfig TelegramConfig

func (c *TelegramConfig) UnmarshalYAML(node *yaml.Node) error {
	err := node.Decode((*umConfig)(c))
	if err != nil {
		return err
	}
	return c.PostProcess()
}

func (c *TelegramConfig) PostProcess() error {
	var err error
	c.displaynameTemplate, err = template.New("displayname").Parse(c.DisplaynameTemplate)
	return err
}

//go:embed example-config.yaml
var ExampleConfig string

func upgradeConfig(helper up.Helper) {
	bridgeconfig.CopyToOtherLocation(helper, up.Int, []string{"app_id"}, []string{"api_id"})
	bridgeconfig.CopyToOtherLocation(helper, up.Str, []string{"app_hash"}, []string{"api_hash"})
	helper.Copy(up.Int, "api_id")
	helper.Copy(up.Str, "api_hash")
	helper.Copy(up.Str|up.Null, "device_info", "device_model")
	helper.Copy(up.Str|up.Null, "device_info", "system_version")
	helper.Copy(up.Str|up.Null, "device_info", "app_version")
	helper.Copy(up.Str|up.Null, "device_info", "system_lang_code")
	helper.Copy(up.Str|up.Null, "device_info", "lang_code")
	helper.Copy(up.Str, "animated_sticker", "target")
	helper.Copy(up.Bool, "animated_sticker", "convert_from_webm")
	helper.Copy(up.Int, "animated_sticker", "args", "width")
	helper.Copy(up.Int, "animated_sticker", "args", "height")
	helper.Copy(up.Int, "animated_sticker", "args", "fps")
	helper.Copy(up.Int, "member_list", "max_initial_sync")
	helper.Copy(up.Bool, "member_list", "sync_broadcast_channels")
	helper.Copy(up.Bool, "member_list", "skip_deleted")
	helper.Copy(up.Int, "ping", "interval_seconds")
	helper.Copy(up.Int, "ping", "timeout_seconds")
	helper.Copy(up.Str, "proxy", "type")
	helper.Copy(up.Str|up.Null, "proxy", "address")
	helper.Copy(up.Str|up.Null, "proxy", "username")
	helper.Copy(up.Str|up.Null, "proxy", "password")
	helper.Copy(up.List, "proxy_dcs")
	helper.Copy(up.Int, "sync", "update_limit")
	helper.Copy(up.Int, "sync", "create_limit")
	helper.Copy(up.Int, "sync", "login_sync_limit")
	helper.Copy(up.Bool, "sync", "direct_chats")
	helper.Copy(up.Int, "sync", "topic_update_limit")
	helper.Copy(up.Int, "sync", "topic_create_limit")
	helper.Copy(up.Bool, "takeout", "dialog_sync")
	helper.Copy(up.Bool, "takeout", "forward_backfill")
	helper.Copy(up.Bool, "takeout", "backward_backfill")
	helper.Copy(up.Bool, "contact_avatars")
	helper.Copy(up.Bool, "contact_names")
	helper.Copy(up.Int, "max_member_count")
	helper.Copy(up.Int, "max_telegram_delete")
	helper.Copy(up.Bool, "folder_spaces", "enabled")
	helper.Copy(up.Str, "folder_spaces", "default_language")
	helper.Copy(up.Bool, "folder_spaces", "prioritize_personal_folders")
	helper.Copy(up.Bool, "always_custom_emoji_reaction")
	helper.Copy(up.Str, "saved_message_avatar")
	helper.Copy(up.Bool, "always_tombstone_on_supergroup_migration")
	helper.Copy(up.Int, "image_as_file_pixels")
	helper.Copy(up.Bool, "disable_view_once")
	helper.Copy(up.Bool, "video_url_preview_as_file")
	helper.Copy(up.Str|up.Null, "matrix_request_timeout")
	helper.Copy(up.Str, "direct_media_scope")
	helper.Copy(up.Int, "backfill_split_media_mb")
	helper.Copy(up.Map, "max_initial_messages_override")
	helper.Copy(up.Bool, "personal_channels")
	helper.Copy(up.Str, "encrypted_direct_media")
	helper.Copy(up.Int, "comment_poll", "on_read_seconds")
	helper.Copy(up.Int, "comment_poll", "background_minutes")
	helper.Copy(up.Int, "comment_poll", "background_hours")
	helper.Copy(up.List, "skip_media")
	helper.Copy(up.Bool, "bridge_communities")
	helper.Copy(up.Bool, "extev_polls")
	helper.Copy(up.Str, "displayname_template")
}

func (tc *TelegramConnector) GetConfig() (example string, data any, upgrader up.Upgrader) {
	return ExampleConfig, &tc.Config, &up.StructUpgrader{
		SimpleUpgrader: up.SimpleUpgrader(upgradeConfig),
		Blocks: [][]string{
			{"device_info"},
			{"animated_sticker"},
			{"member_list"},
			{"ping"},
			{"proxy"},
			{"sync"},
			{"takeout"},
			{"max_member_count"},
			{"folder_spaces"},
		},
		Base: ExampleConfig,
	}
}

func (tc *TelegramConnector) ValidateConfig() error {
	if tc.Config.APIID == 0 {
		return fmt.Errorf("api_id is required")
	}
	if tc.Config.APIHash == "" || tc.Config.APIHash == "tjyd5yge35lbodk1xwzw2jstp90k55qz" {
		return fmt.Errorf("api_hash is required")
	}
	if !slices.Contains([]string{"disable", "gif", "png", "webp", "webm"}, tc.Config.AnimatedSticker.Target) {
		return fmt.Errorf("unsupported animated sticker target: %s", tc.Config.AnimatedSticker.Target)
	}
	if !slices.Contains([]string{DirectMediaScopeAll, DirectMediaScopeChannels, DirectMediaScopeOff}, tc.Config.GetDirectMediaScope()) {
		return fmt.Errorf("unsupported direct media scope: %s", tc.Config.DirectMediaScope)
	}
	return nil
}
