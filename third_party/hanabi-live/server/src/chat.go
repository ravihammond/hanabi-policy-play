package main

import "time"

const MaxChatLength = 300
const ChatLimit = 1000

type ChatMessage struct {
	Msg       string    `json:"msg"`
	Who       string    `json:"who"`
	Discord   bool      `json:"discord"`
	Server    bool      `json:"server"`
	Datetime  time.Time `json:"datetime"`
	Room      string    `json:"room"`
	Recipient string    `json:"recipient"`
}

// announce sends a table event to connected players and keeps it for reconnects.
func (t *Table) announce(message string) {
	// Only the server posts status messages in a local game.
	now := time.Now()
	t.Chat = append(t.Chat, &TableChatMessage{
		Username: "Server", Msg: message, Datetime: now, Server: true,
	})
	t.NotifyChat(&ChatMessage{
		Who: "Server", Msg: message, Datetime: now, Server: true, Room: t.GetRoomName(),
	})
}

type ChatListMessage struct {
	List   []*ChatMessage `json:"list"`
	Unread int            `json:"unread"`
}

// chatSendPastFromTable restores recent status messages on reconnect.
func chatSendPastFromTable(s *Session, t *Table) {
	chatList := make([]*ChatMessage, 0)
	i := 0
	if len(t.Chat) > ChatLimit {
		i = len(t.Chat) - ChatLimit
	}
	for ; i < len(t.Chat); i++ {
		// We have to convert the *GameChatMessage to a *ChatMessage
		gcm := t.Chat[i]
		cm := &ChatMessage{
			Msg:       gcm.Msg,
			Who:       gcm.Username,
			Discord:   false,
			Server:    gcm.Server,
			Datetime:  gcm.Datetime,
			Room:      t.GetRoomName(),
			Recipient: "",
		}
		chatList = append(chatList, cm)
	}
	s.Emit("chatList", &ChatListMessage{
		List:   chatList,
		Unread: len(t.Chat) - t.ChatRead[s.UserID],
	})
}
