package main

import (
	"context"
	"time"

	"github.com/gabstv/melody"
)

type WebsocketConnectData struct {
	Settings        Settings
	FriendsList     []string
	PlayingAtTables []uint64
}

// newWebsocketConnectData supplies defaults for the temporary human account.
func newWebsocketConnectData() *WebsocketConnectData {
	// The browser expects arrays even before a user has attended a table.
	return &WebsocketConnectData{
		Settings:        defaultSettings,
		FriendsList:     []string{},
		PlayingAtTables: []uint64{},
	}
}

// websocketConnect attaches a verified guest to the seat reserved by the launcher.
func websocketConnect(ms *melody.Session) {
	sessionID, userID, username, ok := websocketGetKeyValues(ms)
	if !ok {
		return
	}

	// Serialize reconnects so only the most recent browser can act.
	s := NewSession()
	s.ms = ms
	s.SessionID = sessionID
	s.UserID = userID
	s.Username = username
	ctx := NewSessionContext(s)
	sessions.ConnectMutex.Lock()
	defer sessions.ConnectMutex.Unlock()
	if previous, ok := sessions.Get(userID); ok {
		if previous.ms != nil {
			previous.Error("This game was opened in another tab.")
			_ = previous.ms.Close()
		}
		websocketDisconnectRemoveFromMap(previous)
		if !researchKeepsTableSeatOnSessionReplacement(s, previous) {
			websocketDisconnectRemoveFromGames(ctx, previous)
		}
	}

	// Send the browser its settings first. The existing seat handler starts
	// the game or reconnects the guest without a second lobby join.
	websocketConnectWelcomeMessage(s, newWebsocketConnectData())
	sessions.Set(userID, s)
	researchHandleGuestConnected(s)
	websocketConnectUserList(s)
	websocketConnectTableList(ctx, s)
	notifyAllUser(s)
}

// websocketConnectWelcomeMessage preserves the fields expected by Hanabi Live.
func websocketConnectWelcomeMessage(s *Session, data *WebsocketConnectData) {
	// Send an initial message that contains information about who they are and
	// the current state of the server
	type WelcomeMessage struct {
		UserID        int      `json:"userID"`
		Username      string   `json:"username"`
		TotalGames    int      `json:"totalGames"`
		Muted         bool     `json:"muted"`
		FirstTimeUser bool     `json:"firstTimeUser"`
		Settings      Settings `json:"settings"`
		Friends       []string `json:"friends"`

		PlayingAtTables       []uint64 `json:"playingAtTables"`
		DisconSpectatingTable uint64   `json:"disconSpectatingTable"`
		DisconShadowingSeat   int      `json:"disconShadowingSeat"`

		RandomTableName      string    `json:"randomTableName"`
		ShuttingDown         bool      `json:"shuttingDown"`
		DatetimeShutdownInit time.Time `json:"datetimeShutdownInit"`
		MaintenanceMode      bool      `json:"maintenanceMode"`
	}
	s.Emit("welcome", &WelcomeMessage{
		UserID:          s.UserID,
		Username:        s.Username,
		Settings:        data.Settings,
		Friends:         data.FriendsList,
		PlayingAtTables: data.PlayingAtTables,
	})
}

// websocketConnectUserList sends a "userList" message
// (this is much more performant than sending an individual "user" message for every user)
func websocketConnectUserList(s *Session) {
	sessionList := sessions.GetList()
	userMessageList := make([]*UserMessage, 0)
	for _, s2 := range sessionList {
		userMessageList = append(userMessageList, makeUserMessage(s2))
	}
	s.Emit("userList", userMessageList)
}

// websocketConnectTableList sends a "tableList" message
// (this is much more performant than sending an individual "table" message for every table)
func websocketConnectTableList(ctx context.Context, s *Session) {
	tableList := tables.GetList(true)
	tableMessageList := make([]*TableMessage, 0)
	for _, t := range tableList {
		t.Lock(ctx)
		if t.Visible {
			tableMessageList = append(tableMessageList, makeTableMessage(s, t))
		}
		t.Unlock(ctx)
	}

	s.Emit("tableList", tableMessageList)
}
