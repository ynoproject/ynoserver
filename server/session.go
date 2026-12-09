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
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/fasthttp/websocket"
)

var clients = NewSyncMap[string, *SessionClient]()

func initSession() {
	logInitTask("session")

	// we need a sender
	var sender SessionClient

	var lastSentPlayerCount int
	scheduler.Every(5).Seconds().Do(func() {
		count := clients.Len()

		if count != lastSentPlayerCount {
			sender.broadcast(buildMsg("pc", count))

			lastSentPlayerCount = count
		}
	})

	scheduler.Every(10).Seconds().Do(func() {
		sendPartyUpdate()
		sendFriendsUpdate()
	})

	scheduler.Cron("0 2,8,14,20 * * *").Do(func() {
		writeGamePlayerCount(clients.Len())
	})

	go func() {
		stop := make(chan os.Signal, 1)

		signal.Notify(stop, syscall.SIGTERM)

		<-stop

		systemMessage("**The server is restarting.**", "")

		if bot != nil {
			bot.Close()
		}

		time.Sleep(time.Second)

		os.Exit(0)
	}()
}

func handleSession(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, http.Header{"Sec-Websocket-Protocol": {r.Header.Get("Sec-Websocket-Protocol")}})
	if err != nil {
		writeErrLog("unknown", "0000", fmt.Sprintf("failed to upgrade connection: %s", err))
		return
	}

	joinSessionWs(conn, r)
}

func joinSessionWs(conn *websocket.Conn, r *http.Request) {
	c := &SessionClient{
		conn:          conn,
		ip:            getIp(r),
		outbox:        make(chan []byte, 8),
		onlineFriends: make(map[string]bool),
		blockedUsers:  make(map[string]bool),
	}

	c.ctx, c.cancel = context.WithCancel(context.Background())

	pd, err := getPlayerData(r)
	if err != nil {
		writeErrLog("unknown", "sess", "failed to get player data")
		return
	}

	c.uuid = pd.Uuid
	c.account = pd.Registered
	c.name = pd.Name
	c.rank = pd.Rank
	c.badge = pd.Badge
	c.banned = pd.Banned || isIpBanned(c.ip)
	c.muted = pd.Muted

	c.cacheParty() // don't log error because player is probably not in a party

	if client, ok := clients.LoadOK(c.uuid); ok {
		client.cancel()
	}

	// get medals after canceling existing client
	if c.account {
		c.medals = getPlayerMedals(c.uuid)
	}

	var sameIp int
	for _, client := range clients.GetClone() {
		if client.ip == getIp(r) {
			sameIp++
		}
	}
	if sameIp > 3 {
		writeErrLog(c.uuid, "sess", "too many connections from ip")
		return
	}

	if c.badge == "" {
		c.badge = "null"
	}

	c.sprite, c.spriteIndex, c.system = getPlayerGameData(c.uuid)

	if blockedPlayers, err := getBlockedPlayerData(c.uuid); err == nil {
		for _, player := range blockedPlayers {
			c.blockedUsers[player.Uuid] = true
		}
	}

	go c.msgWriter()

	// register client to the clients list;
	// assign session-specific ID in the same critical section to ensure
	// only one client gets the given ID
	clients.Mtx.Lock()

	ids := make([]int, 0, len(clients.Data))
	for _, client := range clients.Data {
		ids = append(ids, client.id)
	}

	for i := range 0xFFFF {
		if slices.Contains(ids, i) {
			continue
		}

		c.id = i
		break
	}

	clients.Data[c.uuid] = c

	clients.Mtx.Unlock()

	go c.msgReader()

	err = c.addOrUpdatePlayerGameData()
	if err != nil {
		writeErrLog(c.uuid, "sess", err.Error())
	}

	writeLog(c.uuid, "sess", "connect", 200)
}

func (c *SessionClient) broadcast(msg []byte) {
	for _, client := range clients.GetClone() {
		select {
		case client.outbox <- msg:
		default:
			client.cancel()
			writeErrLog(c.uuid, "sess", "send channel is full")
		}
	}
}

// leave targetUuid empty to broadcast to all clients
func systemMessage(msg string, targetUuid string) {
	pmsg := buildMsg("p", "0000000000000000", "YNO", "", 2, true, "null", [5]int{})
	gsaymsg := buildMsg("gsay", "0000000000000000", "0000", "0000", "0", 0, 0, msg, randString(12))
	if targetUuid == "" {
		var session *SessionClient
		session.broadcast(pmsg)
		session.broadcast(gsaymsg)
		return
	}

	if client, ok := clients.LoadOK(targetUuid); ok {
		client.outbox <- pmsg
		client.outbox <- gsaymsg
	}
}

func (c *SessionClient) processMsg(msg []byte) (err error) {
	if !utf8.Valid(msg) {
		return errors.New("invalid utf8")
	}

	defer func() {
		if panicErr, ok := recover().(error); ok {
			err = errors.Join(err, panicErr)
		}
	}()

	var updateGameActivity bool

	switch msgFields := strings.Split(string(msg), delim); msgFields[0] {
	case "i": // player info
		err = c.handleI()
	case "name": // nick set
		err = c.handleName(msgFields)
	case "ploc": // previous location
		err = c.handlePloc(msgFields)
	case "lcol": // location colors
		err = c.handleLcol(msgFields)
	case "say": // map say
		err = c.handleSay(msgFields)
		updateGameActivity = true
	case "gsay", "psay": // global say and party say
		err = c.handleGPSay(msgFields)
		updateGameActivity = true
	case "l": // enter location(s)
		err = c.handleL(msgFields)
		updateGameActivity = true
	case "nl": // next expedition location(s)
		err = c.handleNl(msgFields)
	case "lp": // location player counts
		err = c.handleLp()
	case "pf": // friend list update
		err = c.handlePf()
	case "pt": // party update
		err = c.handlePt()
		if err != nil {
			c.outbox <- buildMsg("pt", "null")
		}
	case "ep": // event period
		err = c.handleEp()
	case "e": // event list
		err = c.handleE()
	case "eexp": // update expedition points
		err = c.handleEexp()
	case "eec": // claim expedition
		err = c.handleEec(msgFields)
	case "psi": // player screenshot info
		err = c.handlePsi(c.uuid, msgFields)
	case "pr": // private mode
		err = c.handlePr(msgFields)
		updateGameActivity = true
	case "hl": // hide location
		err = c.handleHl(msgFields)
		updateGameActivity = true
	case "hunp": // hide unnamed players
		err = c.handleHunp(msgFields)
		updateGameActivity = true
	default:
		err = errors.New("unknown message type")
	}
	if err != nil {
		return
	}

	if updateGameActivity {
		err = c.updatePlayerGameActivity(true)
		if err != nil {
			writeErrLog(c.uuid, "sess", err.Error())
		}
	}

	writeLog(c.uuid, "sess", string(msg), 200)

	return
}
