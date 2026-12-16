// mautrix-telegram - A Matrix-Telegram puppeting bridge.
// Copyright (C) 2024 Sumner Evans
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

package main

import (
	"regexp"
	"strings"

	"maunium.net/go/mautrix/bridgev2/matrix/mxmain"

	"go.mau.fi/mautrix-telegram/pkg/connector"
)

// Information to find out exactly which commit the bridge was built from.
// These are filled at build time with the -X linker flag.
var (
	Tag       = "unknown"
	Commit    = "unknown"
	BuildTime = "unknown"
)

var c = &connector.TelegramConnector{}
var m = mxmain.BridgeMain{
	Name:        "mautrix-telegram",
	URL:         "https://github.com/mautrix/telegram",
	Description: "A Matrix-Telegram puppeting bridge.",
	Version:     "26.12",
	SemCalVer:   true,

	Connector: c,
}

var forkTag = regexp.MustCompile(`^v0\.([0-9]{2})([0-9]{2})\.(0|[1-9][0-9]*)-adv\.[1-9][0-9]*$`)

func applyForkVersion(br *mxmain.BridgeMain, tag string) {
	parts := forkTag.FindStringSubmatch(tag)
	if parts == nil {
		return
	}
	base := parts[1] + "." + parts[2] + "." + parts[3]
	if base != br.Version && base != br.Version+".0" {
		return
	}
	// progver сравнивает календарную версию без суффикса форка.
	// Для своего выпуска передаём полную версию в формате git-тега.
	br.SemCalVer = false
	br.Version = strings.TrimPrefix(tag, "v")
	br.URL = "https://github.com/kryptonmourog/telegram-bridge-advanced"
}

func main() {
	versionWithoutCommit := m.Version
	applyForkVersion(&m, Tag)
	m.PostInit = func() {
		if c.Config.DeviceInfo.AppVersion == "auto" {
			c.Config.DeviceInfo.AppVersion = versionWithoutCommit
		}
		if c.Config.DeviceInfo.SystemVersion == "auto" {
			c.Config.DeviceInfo.SystemVersion = ""
		}
		if c.Config.DeviceInfo.DeviceModel == "auto" || c.Config.DeviceInfo.DeviceModel == "" {
			c.Config.DeviceInfo.DeviceModel = "mautrix-telegram"
		}
	}
	m.InitVersion(Tag, Commit, BuildTime)
	m.Run()
}
