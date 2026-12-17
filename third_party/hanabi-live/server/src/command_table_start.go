package main

import (
	"time"
)

// tableStart deals the validated layout when both players are present.
func tableStart(t *Table, humanID int) {
	// The launcher has already resolved the deck and the order of the seats.
	t.Options.NumPlayers = len(t.Players)
	g := NewGame(t)
	g.InitDeck()
	g.Seed = t.ExtraOptions.ResearchGameSeed
	for order, card := range g.Deck {
		card.Order = order
	}

	// Build the normal game hands in seat order. Each player receives a
	// complete hand before the next player draws.
	for seat, player := range t.Players {
		gp := &GamePlayer{
			Name: player.Name, Index: seat, Game: g,
			Notes:             make([]string, g.GetNotesSize()),
			CharacterMetadata: -1,
		}
		gp.InitTime(t.Options)
		g.Players = append(g.Players, gp)
		// Only the browser needs a snapshot before it can receive updates.
		player.Present = player.UserID != humanID
	}
	handSize := g.GetHandSize()
	for _, player := range g.Players {
		player.Hand = make([]*Card, 0, handSize)
		for i := 0; i < handSize; i++ {
			player.DrawCard()
		}
	}

	// Notify the browser only after every card has its permanent order.
	t.Running = true
	g.DatetimeStarted = time.Now()
	for _, player := range t.Players {
		player.Session.NotifyTableStart(t)
	}
}
