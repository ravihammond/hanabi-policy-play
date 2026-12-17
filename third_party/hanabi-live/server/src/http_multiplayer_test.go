package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

// seatedGame gives the human roster index zero and a distinct ID to every bot.
func seatedGame(order ...int) ResearchCreatePayload {
	// Keep the same known deck while moving the players around the table.
	game := researchSingleGamePayload()
	game.RosterPlayers = make([]ResearchRosterPlayer, len(order))
	game.SeededInitialLayout.SeatOrder = order
	game.SeededInitialLayout.RosterPlayerToSeatID = make(map[string]string)
	for seat, index := range order {
		role := "bot"
		if index == 0 {
			role = "human"
		}
		id := strconv.Itoa(index)
		game.RosterPlayers[index] = ResearchRosterPlayer{
			RosterIndex: index, RosterPlayerID: "roster_player_" + id, Type: role,
		}
		game.SeededInitialLayout.RosterPlayerToSeatID[id] = "seat_" + strconv.Itoa(seat)
	}
	return game
}

// TestMultiplayerOpening checks the browser invitation, first actor and hand size.
func TestMultiplayerOpening(t *testing.T) {
	for _, test := range []struct {
		order []int
		cards int
	}{
		{[]int{1, 0}, 5},
		{[]int{2, 0, 1}, 5},
		{[]int{2, 3, 0, 1}, 4},
		{[]int{2, 4, 3, 1, 0}, 4},
	} {
		t.Run(strconv.Itoa(len(test.order)), func(t *testing.T) {
			// Every roster should reserve a single private browser seat.
			researchTestInit(t)
			router := researchTestRouter()
			created := createTestGame(t, router, seatedGame(test.order...))
			if len(created.JoinLinks) != 1 || created.JoinLinks["roster_player_0"] == "" {
				t.Fatalf("expected one invitation for the human, got %v", created.JoinLinks)
			}
			connectTestHuman(t, router, created)

			// The policy in physical seat zero can play any card in its opening hand.
			status := testGameStatus(t, router, created.GameID)
			if status["current_turn_roster_player_id"] != "roster_player_"+strconv.Itoa(test.order[0]) {
				t.Fatalf("unexpected opening player: %v", status["current_turn_roster_player_id"])
			}
			plays := 0
			for _, encoded := range status["legal_actions"].([]interface{}) {
				var move ResearchBotAction
				if err := json.Unmarshal([]byte(encoded.(string)), &move); err != nil {
					t.Fatal(err)
				}
				if move.Type == ActionTypePlay {
					plays++
				}
			}
			if plays != test.cards {
				t.Fatalf("got %d playable cards, want %d", plays, test.cards)
			}
		})
	}
}

// TestConsecutivePolicyTurns follows four bots and then the human at one table.
func TestConsecutivePolicyTurns(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	created := createTestGame(t, router, seatedGame(2, 4, 3, 1, 0))
	connectTestHuman(t, router, created)
	url := "/research/sessions/" + created.GameID + "/bot-action"

	// The first clue points to a distant bot. Another policy cannot send it early.
	move := ResearchBotActionPayload{
		RosterPlayerID: "roster_player_4",
		Action:         `{"type":3,"target":3,"value":2}`,
	}
	if response := researchJSONRequest(t, router, http.MethodPost, url, move, "secret"); response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("inactive policy received HTTP %d, want 422", response.Code)
	}

	// Seat zero has red cards throughout. Later seats clue back across the table.
	for turn, id := range []string{"2", "4", "3", "1"} {
		move.RosterPlayerID = "roster_player_" + id
		response := researchJSONRequest(t, router, http.MethodPost, url, move, "secret")
		if response.Code != http.StatusOK {
			t.Fatalf("turn %d rejected: %s", turn, response.Body)
		}
		move.Action = `{"type":2,"target":0,"value":0}`
	}
	status := testGameStatus(t, router, created.GameID)
	if status["current_turn_roster_player_id"] != "roster_player_0" || len(status["actions"].([]interface{})) != 4 {
		t.Fatalf("expected four moves followed by the human, got %v", status)
	}
	if len(status["legal_actions"].([]interface{})) != 0 {
		t.Fatal("the human's clue options must remain private")
	}
	if response := researchJSONRequest(t, router, http.MethodPost, url, move, "secret"); response.Code != http.StatusConflict {
		t.Fatalf("policy moved on the human's turn: %d", response.Code)
	}
}

// TestMultiplayerRosterLimits keeps player counts and role assignments unambiguous.
func TestMultiplayerRosterLimits(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()

	// These are complete deals, so a bad roster must fail before any table opens.
	rejectInvalidPayload(t, router, seatedGame(0), "2 to 5 players")
	rejectInvalidPayload(t, router, seatedGame(0, 1, 2, 3, 4, 5), "2 to 5 players")
	extraHuman := seatedGame(1, 2, 0)
	extraHuman.RosterPlayers[2].Type = "human"
	rejectInvalidPayload(t, router, extraHuman, "exactly one human")
	duplicate := seatedGame(1, 2, 0)
	duplicate.RosterPlayers[2].RosterPlayerID = "roster_player_1"
	rejectInvalidPayload(t, router, duplicate, "IDs must be unique")
}

// TestRejectedPolicyMoveNeedsConfirmation checks a rejection by the game itself.
func TestRejectedPolicyMoveNeedsConfirmation(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	created := createTestGame(t, router, seatedGame(2, 1, 0))
	connectTestHuman(t, router, created)
	status := testGameStatus(t, router, created.GameID)

	// Pausing the engine makes it refuse an otherwise legal card action.
	table, _ := tables.Get(created.TableID, true)
	table.Lock(nil)
	table.Game.Paused = true
	table.Unlock(nil)

	// A false success would tell the launcher to move on to the next policy.
	move := ResearchBotActionPayload{
		RosterPlayerID: "roster_player_2", Action: status["legal_actions"].([]interface{})[0].(string),
	}
	url := "/research/sessions/" + created.GameID + "/bot-action"
	response := researchJSONRequest(t, router, http.MethodPost, url, move, "secret")
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("rejected move returned HTTP %d, want 422", response.Code)
	}
	status = testGameStatus(t, router, created.GameID)
	if len(status["actions"].([]interface{})) != 0 || status["current_turn_roster_player_id"] != move.RosterPlayerID {
		t.Fatalf("rejected move advanced the game: %v", status)
	}
}

// TestDuplicatePolicySubmission checks that a retry cannot claim the same move twice.
func TestDuplicatePolicySubmission(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	created := createTestGame(t, router, seatedGame(2, 1, 0))
	connectTestHuman(t, router, created)

	// Both HTTP requests carry a legal opening clue for the same seat.
	body, err := json.Marshal(ResearchBotActionPayload{
		RosterPlayerID: "roster_player_2", Action: `{"type":2,"target":1,"value":0}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	url := "/research/sessions/" + created.GameID + "/bot-action"
	ready := make(chan struct{})
	results := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() {
			// Give each client its own request before releasing them together.
			request := httptest.NewRequest(http.MethodPost, url, bytes.NewReader(body))
			request.Header.Set("Authorization", "Bearer secret")
			response := httptest.NewRecorder()
			<-ready
			router.ServeHTTP(response, request)
			results <- response.Code
		}()
	}
	close(ready)
	codes := map[int]int{}
	codes[<-results]++
	codes[<-results]++
	if codes[http.StatusOK] != 1 || codes[http.StatusUnprocessableEntity] != 1 {
		t.Fatalf("expected one accepted move and one out-of-turn rejection, got %v", codes)
	}
	status := testGameStatus(t, router, created.GameID)
	if len(status["actions"].([]interface{})) != 1 || status["current_turn_roster_player_id"] != "roster_player_1" {
		t.Fatalf("expected exactly one move and the next policy's turn, got %v", status)
	}
}
