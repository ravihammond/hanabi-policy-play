package main

import (
	"context"

	"github.com/gabstv/melody"
)

// websocketDisconnect detaches the socket while keeping the seat available.
func websocketDisconnect(ms *melody.Session) {
	// A newer tab may already own this seat. Look up the socket under the
	// same lock used when replacing it, so the old tab cannot remove the new one.
	sessions.ConnectMutex.Lock()
	defer sessions.ConnectMutex.Unlock()
	s := getSessionFromMelodySession(ms)
	if s == nil {
		return
	}

	detachPlayer(NewSessionContext(s), s)
	notifyAllUserLeft(s)
}

// detachPlayer releases just the player's assigned table, preserving its deal.
func detachPlayer(ctx context.Context, s *Session) {
	// The policy's placeholder never attends through a browser.
	sessions.Delete(s.UserID)
	if tableID := s.TableID(); tableID != 0 && !s.FakeUser {
		commandTableUnattend(ctx, s, &CommandData{TableID: tableID})
	}
}
