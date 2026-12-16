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
	"time"
)

type ScreenshotOwner struct {
	Uuid       string `json:"uuid"`
	Name       string `json:"name"`
	Rank       int    `json:"rank"`
	Badge      string `json:"badge"`
	SystemName string `json:"systemName"`
}

type ScreenshotData struct {
	Id        string           `json:"id"`
	Owner     *ScreenshotOwner `json:"owner"`
	Game      string           `json:"game"`
	MapId     string           `json:"mapId"`
	MapX      int              `json:"mapX"`
	MapY      int              `json:"mapY"`
	Timestamp time.Time        `json:"timestamp"`
	Public    bool             `json:"public"`
	Spoiler   bool             `json:"spoiler"`
	LikeCount int              `json:"likeCount"`
	Liked     bool             `json:"liked"`
}

const (
	defaultPlayerScreenshotLimit = 10

	maxScreenshotFeedOffset = 10000
)

func initScreenshots() {
	// Use main server to process temp screenshot cleaning task for all games
	if isMainServer {
		logInitTask("screenshots")

		scheduler.Cron("0 * * * *").Do(deleteTempScreenshots)
	}
}

func getPlayerScreenshotLimit(uuid string) (screenshotLimit int) {
	err := db.QueryRow("SELECT screenshotLimit FROM accounts WHERE uuid = ?", uuid).Scan(&screenshotLimit)
	if err != nil {
		return defaultPlayerScreenshotLimit
	}

	return screenshotLimit
}

func getScreenshotInfo(uuid string, ownerUuid string, id string) (*ScreenshotData, error) {
	screenshot := &ScreenshotData{}
	owner := &ScreenshotOwner{}

	query := "SELECT ps.id, op.uuid, oa.user, op.rank, COALESCE(oa.badge, ''), opgd.systemName, ps.game, ps.mapId, ps.mapX, ps.mapY, ps.publicTimestamp, ps.public, ps.spoiler, (SELECT COUNT(*) FROM playerScreenshotLikes psl WHERE psl.screenshotId = ps.id) AS likeCount, CASE WHEN upsl.uuid IS NULL THEN 0 ELSE 1 END FROM playerScreenshots ps JOIN players op ON op.uuid = ps.uuid JOIN accounts oa ON oa.uuid = op.uuid JOIN playerGameData opgd ON opgd.uuid = op.uuid AND opgd.game = ps.game LEFT JOIN playerScreenshotLikes upsl ON upsl.screenshotId = ps.id AND upsl.uuid = ? WHERE ps.uuid = ? AND ps.id = ?"
	err := db.QueryRow(query, uuid, ownerUuid, id).Scan(&screenshot.Id, &owner.Uuid, &owner.Name, &owner.Rank, &owner.Badge, &owner.SystemName, &screenshot.Game, &screenshot.MapId, &screenshot.MapX, &screenshot.MapY, &screenshot.Timestamp, &screenshot.Public, &screenshot.Spoiler, &screenshot.LikeCount, &screenshot.Liked)
	if err != nil {
		return nil, err
	}

	if uuid != ownerUuid && !screenshot.Public {
		return nil, nil
	}

	screenshot.Owner = owner

	return screenshot, nil
}

func deleteTempScreenshots() error {
	results, err := db.Query("SELECT id, uuid FROM playerScreenshots WHERE temp = 1 AND timestamp < DATE_SUB(UTC_TIMESTAMP(), INTERVAL 1 DAY)")
	if err != nil {
		return err
	}

	defer results.Close()

	for results.Next() {
		var screenshotId string
		var uuid string
		err = results.Scan(&screenshotId, &uuid)
		if err != nil {
			continue
		}

		os.Remove("screenshots/temp/" + uuid + "/" + screenshotId + ".png")
	}

	_, err = db.Exec("DELETE FROM playerScreenshots WHERE temp = 1 AND timestamp < DATE_SUB(UTC_TIMESTAMP(), INTERVAL 1 DAY)")
	if err != nil {
		return err
	}

	return nil
}
