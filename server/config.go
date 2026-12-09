/*
	Copyright (C) 2021-2024  The YNOproject Developers

	This program is free software: you can redistribute it and/or modify
	it under the terms of the GNU Affero General Public License as published by
	the Free Software Foundation, either version 3 of the License, or
	(at your option) any later version.

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
	GNU Affero General Public License for more details.

	You should have received a copy of the GNU Affero General Public License
	along with this program.  If not, see <http://www.gnu.org/licenses/>.
*/

package server

import (
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v2"
)

type Config struct {
	gameName string
	gamePath string

	dbUser, dbPass, dbAddr, dbName string

	spRooms         []int
	badSounds       map[string]bool
	pictures        map[string]bool
	picturePrefixes []string
	pictureLimit    int
	pictureIds      map[string]map[int]bool
	battleAnimIds   map[int]bool

	chatWebhook       string
	screenshotWebhook string

	moderation struct {
		botToken  string
		guildId   string
		channelId string
		modRoleId string
	}

	ipc struct {
		deadline time.Duration
	}

	logging struct {
		maxSize    int
		maxBackups int
		maxAge     int
	}

	vapidKeys struct {
		private string
		public  string
	}
}

type ConfigFile struct {
	GameName string `yaml:"game_name"`
	GamePath string `yaml:"game_path"`

	DbUser string `yaml:"db_user"`
	DbPass string `yaml:"db_pass"`
	DbAddr string `yaml:"db_addr"`
	DbName string `yaml:"db_name"`

	SpRooms         string            `yaml:"sp_rooms"`
	BadSounds       string            `yaml:"bad_sounds"`
	PictureNames    string            `yaml:"picture_names"`
	PicturePrefixes string            `yaml:"picture_prefixes"`
	PictureLimit    int               `yaml:"picture_limit"`
	PictureIds      map[string]string `yaml:"picture_ids"`
	BattleAnimIds   string            `yaml:"battle_anim_ids"`

	ChatWebhook       string `yaml:"chat_webhook"`
	ScreenshotWebhook string `yaml:"screenshot_webhook"`

	Moderation *struct {
		BotToken  string `yaml:"bot_token"`
		ChannelID string `yaml:"channel_id"`
		GuildID   string `yaml:"guild_id"`
		ModRoleID string `yaml:"mod_role_id"`
	} `yaml:"moderation"`

	Ipc *struct {
		DeadlineMs int `yaml:"deadline_ms"`
	} `yaml:"ipc"`

	VapidKeys struct {
		Private string `yaml:"private"`
		Public  string `yaml:"public"`
	} `yaml:"vapid_keys"`

	Logging struct {
		MaxSize    int `yaml:"max_size"`
		MaxBackups int `yaml:"max_backups"`
		MaxAge     int `yaml:"max_age"`
	} `yaml:"logging"`
}

func parseConfigFile(filename string) *Config {
	f, err := os.Open(filename)
	if err != nil {
		panic(err)
	}

	defer f.Close()

	var configFile ConfigFile
	err = yaml.NewDecoder(f).Decode(&configFile)
	if err != nil {
		panic(err)
	}

	var config Config

	config.gameName = configFile.GameName
	config.gamePath = configFile.GamePath

	config.dbUser = configFile.DbUser
	config.dbPass = configFile.DbPass
	config.dbAddr = configFile.DbAddr
	config.dbName = configFile.DbName

	if configFile.SpRooms != "" {
		for str := range strings.SplitSeq(configFile.SpRooms, ",") {
			num, err := strconv.Atoi(str)
			if err != nil {
				continue
			}

			config.spRooms = append(config.spRooms, num)
		}
	}

	config.badSounds = make(map[string]bool)
	if configFile.BadSounds != "" {
		for name := range strings.SplitSeq(configFile.BadSounds, ",") {
			config.badSounds[name] = true
		}
	}

	config.pictures = make(map[string]bool)
	if configFile.PictureNames != "" {
		for name := range strings.SplitSeq(configFile.PictureNames, ",") {
			config.pictures[name] = true
		}
	}

	if configFile.PicturePrefixes != "" {
		config.picturePrefixes = strings.Split(strings.ToLower(configFile.PicturePrefixes), ",")
	}

	config.pictureLimit = maxPictures
	if limit := configFile.PictureLimit; limit > 0 && limit < maxPictures {
		config.pictureLimit = limit
	}

	config.pictureIds = make(map[string]map[int]bool)
	for entry, idList := range configFile.PictureIds {
		if !config.pictures[entry] {
			entry = strings.ToLower(entry)
		}

		ids := make(map[int]bool)
		for idStr := range strings.SplitSeq(idList, ",") {
			id, errconv := strconv.Atoi(idStr)
			if errconv != nil {
				continue
			}

			ids[id] = true
		}
		config.pictureIds[entry] = ids
	}

	config.battleAnimIds = make(map[int]bool)
	if configFile.BattleAnimIds != "" {
		for id := range strings.SplitSeq(configFile.BattleAnimIds, ",") {
			idInt, errconv := strconv.Atoi(id)
			if errconv != nil {
				continue
			}

			config.battleAnimIds[idInt] = true
		}
	}

	config.chatWebhook = configFile.ChatWebhook
	config.screenshotWebhook = configFile.ScreenshotWebhook

	if mod := configFile.Moderation; mod != nil {
		config.moderation.botToken = mod.BotToken
		config.moderation.channelId = mod.ChannelID
		config.moderation.modRoleId = mod.ModRoleID
		config.moderation.guildId = mod.GuildID
	}

	if ipc := configFile.Ipc; ipc != nil {
		config.ipc.deadline = time.Duration(ipc.DeadlineMs) * time.Millisecond
	} else {
		config.ipc.deadline = 100 * time.Millisecond
	}

	if configFile.Logging.MaxSize != 0 {
		config.logging.maxSize = configFile.Logging.MaxSize
	} else {
		config.logging.maxSize = 50 // MB
	}
	if configFile.Logging.MaxBackups != 0 {
		config.logging.maxBackups = configFile.Logging.MaxBackups
	} else {
		config.logging.maxBackups = 6
	}
	if configFile.Logging.MaxAge != 0 {
		config.logging.maxAge = configFile.Logging.MaxAge
	} else {
		config.logging.maxAge = 28 // Days
	}

	config.vapidKeys.private = configFile.VapidKeys.Private
	config.vapidKeys.public = configFile.VapidKeys.Public

	return &config
}

func syncedPictureEntry(name string) (string, bool) {
	if config.pictures[name] {
		return name, true
	}

	nameLower := strings.ToLower(name)
	for _, prefix := range config.picturePrefixes {
		if strings.HasPrefix(nameLower, prefix) {
			return prefix, true
		}
	}

	return "", false
}

func isPictureIdUsed(name string, id int) bool {
	entry, _ := syncedPictureEntry(name)
	ids, listed := config.pictureIds[entry]
	return !listed || ids[id]
}
