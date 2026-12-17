package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path"
	"strconv"
	"testing"

	gsessions "github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

// TestControlPortServesGameOnly checks that the launcher's port exposes no site administration.
func TestControlPortServesGameOnly(t *testing.T) {
	researchTestInit(t)
	router := localControlRouter()
	// Readiness is unauthenticated, while game control still requires a bearer token.
	for _, check := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/health", http.StatusOK},
		{http.MethodPost, "/research/single-game", http.StatusUnauthorized},
		{http.MethodGet, "/version", http.StatusNotFound},
		{http.MethodPost, "/ban", http.StatusNotFound},
	} {
		response := researchJSONRequest(t, router, check.method, check.path, nil, "")
		if response.Code != check.want {
			t.Errorf("%s %s returned %d, want %d", check.method, check.path, response.Code, check.want)
		}
	}
}

// TestSingleGameControlSurface checks the local API excludes other game modes.
func TestSingleGameControlSurface(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	// Use the HTTP status to distinguish an absent route from an authorization failure.
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/research/pregame-table"},
		{http.MethodPost, "/research/replay/open"},
		{http.MethodPost, "/research/sessions/1/current-game-layout"},
		{http.MethodPost, "/research/sessions/1/bot-join-session"},
		{http.MethodGet, "/research/tunnel-ws-health"},
	} {
		response := researchJSONRequest(t, router, route.method, route.path, nil, "")
		if response.Code != http.StatusNotFound {
			t.Errorf("%s %s returned %d, want 404", route.method, route.path, response.Code)
		}
	}
}

// TestSingleGameRequiresHumanAndPolicy checks both unsupported partner pairs.
func TestSingleGameRequiresHumanAndPolicy(t *testing.T) {
	for _, kind := range []string{"human", "bot"} {
		t.Run(kind, func(t *testing.T) {
			researchTestInit(t)
			payload := researchSingleGamePayload()
			// Both roster entries have distinct IDs and valid seats but the same role.
			payload.RosterPlayers[0].Type = kind
			payload.RosterPlayers[1].Type = kind
			response := researchJSONRequest(t, researchTestRouter(), http.MethodPost, "/research/single-game", payload, "secret")
			if response.Code != http.StatusUnprocessableEntity {
				t.Fatalf("two %s players received HTTP %d, want 422", kind, response.Code)
			}
		})
	}
}

// TestResearchControlAPIRejectsInvalidDeckOrder checks that a deal contains all 50 cards.
func TestResearchControlAPIRejectsInvalidDeckOrder(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	payload := researchSingleGamePayload()
	payload.SeededInitialLayout.DeckOrder = payload.SeededInitialLayout.DeckOrder[:49]
	rejectInvalidPayload(t, router, payload, "Deck Order must contain 50 cards")
}

// TestResearchControlAPIRejectsInvalidLayoutDetails checks deck identities and both seat mappings.
func TestResearchControlAPIRejectsInvalidLayoutDetails(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*ResearchCreatePayload)
		message string
	}{
		{
			name: "card range",
			mutate: func(payload *ResearchCreatePayload) {
				payload.SeededInitialLayout.DeckOrder[0] = ResearchCardIdentity{Color: 9, Rank: 0}
			},
			message: "outside JAXMARL card ranges",
		},
		{
			name: "card counts",
			mutate: func(payload *ResearchCreatePayload) {
				payload.SeededInitialLayout.DeckOrder[0] = ResearchCardIdentity{Color: 0, Rank: 4}
			},
			message: "Deck Order has",
		},
		{
			name: "seat order permutation",
			mutate: func(payload *ResearchCreatePayload) {
				payload.SeededInitialLayout.SeatOrder = []int{0, 0}
			},
			message: "Seat Order must be a permutation",
		},
		{
			name: "assignment map",
			mutate: func(payload *ResearchCreatePayload) {
				payload.SeededInitialLayout.RosterPlayerToSeatID = map[string]string{
					"0": "seat_0",
					"1": "seat_1",
				}
			},
			message: "assignment must be derived from Seat Order",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			researchTestInit(t)
			router := researchTestRouter()
			payload := researchSingleGamePayload()
			test.mutate(&payload)
			rejectInvalidPayload(t, router, payload, test.message)
		})
	}
}

// rejectInvalidPayload verifies that the server diagnosed the invalid field.
func rejectInvalidPayload(t *testing.T, router *gin.Engine, payload ResearchCreatePayload, message string) {
	t.Helper()
	response := researchJSONRequest(t, router, http.MethodPost, "/research/single-game", payload, "secret")
	if response.Code != http.StatusUnprocessableEntity || !bytes.Contains(response.Body.Bytes(), []byte(message)) {
		t.Fatalf("want 422 with %q, got %d: %s", message, response.Code, response.Body)
	}
}

// TestResearchControlAPIRequiresAdminToken checks that anonymous requests cannot create games.
func TestResearchControlAPIRequiresAdminToken(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()

	response := researchJSONRequest(
		t,
		router,
		http.MethodPost,
		"/research/single-game",
		researchSingleGamePayload(),
		"",
	)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", response.Code, response.Body.String())
	}
	if !bytes.Contains(response.Body.Bytes(), []byte("Admin token is required")) {
		t.Fatalf("missing admin-token validation message: %s", response.Body.String())
	}
}

// TestResearchWebsocketConnectDataDefaultsToJSONArrays checks the browser welcome message.
func TestResearchWebsocketConnectDataDefaultsToJSONArrays(t *testing.T) {
	data := newWebsocketConnectData()
	if !data.Settings.KeldonMode {
		t.Fatal("expected websocket defaults to use Keldon mode")
	}
	payload, err := json.Marshal(struct {
		Friends         []string `json:"friends"`
		PlayingAtTables []uint64 `json:"playingAtTables"`
	}{
		Friends:         data.FriendsList,
		PlayingAtTables: data.PlayingAtTables,
	})
	if err != nil {
		t.Fatalf("marshal welcome defaults: %v", err)
	}

	expected := `{"friends":[],"playingAtTables":[]}`
	if string(payload) != expected {
		t.Fatalf("expected welcome defaults to marshal as %s, got %s", expected, string(payload))
	}
}

// TestResearchControlAPIAcceptsZeroGameSeed distinguishes an explicit zero from a missing seed.
func TestResearchControlAPIAcceptsZeroGameSeed(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	payload := researchSingleGamePayload()
	payload.Game.GameSeed = researchIntPtr(0)

	created := createTestGame(t, router, payload)
	if created.GameSeed != 0 || created.GameID != "single_game_0" {
		t.Fatalf("expected zero Game Seed session, got %#v", created)
	}
}

// TestResearchControlAPIRejectsMissingGameSeedMetadata checks the required seed field.
func TestResearchControlAPIRejectsMissingGameSeedMetadata(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	payload := researchSingleGamePayload()
	payload.Game.GameSeed = nil
	rejectInvalidPayload(t, router, payload, "game.game_seed metadata")
}

// TestResearchControlAPICreatesWaitingTableWithMagicJoinLink checks which seat waits for the link.
func TestResearchControlAPICreatesWaitingTableWithMagicJoinLink(t *testing.T) {
	t.Setenv("DOMAIN", "localhost")
	t.Setenv("PORT", "1212")
	researchTestInit(t)
	router := researchTestRouter()
	payload := researchSingleGamePayload()

	created := createTestGame(t, router, payload)
	if created.GameSeed != 102 {
		t.Fatalf("expected Game Seed 102, got %d", created.GameSeed)
	}
	if created.TableID == 0 {
		t.Fatal("expected response to expose the created table ID")
	}
	if len(created.JoinLinks) != 1 {
		t.Fatalf("expected one human join link, got %#v", created.JoinLinks)
	}
	if !bytes.HasPrefix([]byte(created.JoinLinks["roster_player_0"]), []byte("http://localhost:1212/join/")) {
		t.Fatalf("expected configured local hostname in join link, got %#v", created.JoinLinks)
	}

	tableList := tables.GetList(true)
	if len(tableList) != 1 {
		t.Fatalf("expected one created table, got %d", len(tableList))
	}
	table := tableList[0]
	if table.Running {
		t.Fatal("table should wait for the human to join before starting")
	}
	if table.Visible {
		t.Fatal("table should not be visible in the public lobby")
	}
	if !table.Players[0].Present || table.Players[1].Present {
		t.Fatal("expected bot seat present and human seat pending")
	}
	if table.Players[0].Name != "Player 1" || table.Players[1].Name != "Player 2" {
		t.Fatalf("players were not assigned from Seat Order: %#v", []string{
			table.Players[0].Name,
			table.Players[1].Name,
		})
	}
	for _, player := range table.Players {
		if player.Stats == nil || player.Stats.Variant == nil {
			t.Fatalf("expected research player stats to include variant stats: %#v", player)
		}
	}
}

// TestResearchMagicJoinGuestConnectionAutoStartsInjectedTable verifies every card after joining.
func TestResearchMagicJoinGuestConnectionAutoStartsInjectedTable(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	payload := researchSingleGamePayload()

	created := createTestGame(t, router, payload)
	session := connectTestHuman(t, router, created)

	table, ok := tables.Get(created.TableID, true)
	if !ok {
		t.Fatalf("created table %d does not exist", created.TableID)
	}
	table.Lock(nil)
	defer table.Unlock(nil)

	if !table.Running {
		t.Fatal("table should auto-start after every reserved seat is present")
	}
	if table.Players[1].Session != session {
		t.Fatal("magic-joined guest session was not bound to its reserved human seat")
	}
	if table.Game.Seed != "102" {
		t.Fatalf("expected public Game Seed to be recorded, got %q", table.Game.Seed)
	}
	if len(table.Game.Deck) != 50 {
		t.Fatalf("expected a 50-card deck, got %d", len(table.Game.Deck))
	}
	for index, expected := range payload.SeededInitialLayout.DeckOrder {
		card := table.Game.Deck[index]
		expectedSuitIndex := researchExpectedLiveSuitIndexForJAXMARLColor(expected.Color)
		if card.SuitIndex != expectedSuitIndex || card.Rank != expected.Rank+1 {
			t.Fatalf(
				"deck card %d mismatch: got (%d,%d), want (%d,%d)",
				index,
				card.SuitIndex,
				card.Rank,
				expectedSuitIndex,
				expected.Rank+1,
			)
		}
	}
}

// TestResearchBotActionEndpointAppliesLegalBotMove checks the complete policy turn over HTTP.
func TestResearchBotActionEndpointAppliesLegalBotMove(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	payload := researchSingleGamePayload()

	created := createTestGame(t, router, payload)
	connectTestHuman(t, router, created)

	status := testGameStatus(t, router, created.GameID)
	if status["current_turn_roster_player_id"] != "roster_player_1" {
		t.Fatalf("expected bot to take the first turn, got %#v", status["current_turn_roster_player_id"])
	}
	legalActions := status["legal_actions"].([]interface{})
	if len(legalActions) == 0 {
		t.Fatal("expected legal bot actions")
	}

	actionResponse := researchJSONRequest(
		t,
		router,
		http.MethodPost,
		"/research/sessions/"+created.GameID+"/bot-action",
		map[string]interface{}{
			"roster_player_id": "roster_player_1",
			"action":           legalActions[0].(string),
		},
		"secret",
	)
	if actionResponse.Code != http.StatusOK {
		t.Fatalf("expected bot action 200, got %d: %s", actionResponse.Code, actionResponse.Body.String())
	}
	// The launcher consumes a single ordered history of confirmed moves.
	var confirmed struct {
		Actions      []map[string]int `json:"actions"`
		OtherHistory json.RawMessage  `json:"canonical_public_events"`
	}
	if err := json.Unmarshal(actionResponse.Body.Bytes(), &confirmed); err != nil {
		t.Fatalf("read confirmed action: %v", err)
	}
	if len(confirmed.Actions) != 1 || confirmed.Actions[0]["turn_index"] != 0 || confirmed.OtherHistory != nil {
		t.Fatalf("expected only the first action in the actions list, got %s", actionResponse.Body.String())
	}

	// A fresh poll must agree with the move confirmation.
	status = testGameStatus(t, router, created.GameID)
	if len(status["actions"].([]interface{})) != 1 || status["current_turn_roster_player_id"] != "roster_player_0" {
		t.Fatalf("expected one applied action and the human's turn, got %#v", status)
	}
}

// TestSingleGameRejectsInvalidActions checks that rejected moves never advance the game.
func TestSingleGameRejectsInvalidActions(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	created := createTestGame(t, router, researchSingleGamePayload())
	url := "/research/sessions/" + created.GameID + "/bot-action"
	missingCard := researchEncodeAction(ResearchBotAction{Type: ActionTypePlay, Target: 100})
	move := ResearchBotActionPayload{RosterPlayerID: "roster_player_1", Action: missingCard}

	// The policy cannot play before the browser joins.
	if response := researchJSONRequest(t, router, http.MethodPost, url, move, "secret"); response.Code != http.StatusConflict {
		t.Fatalf("bot move before joining returned %d, want 409", response.Code)
	}
	connectTestHuman(t, router, created)
	if response := researchJSONRequest(t, router, http.MethodPost, url, move, "secret"); response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid card returned %d, want 422", response.Code)
	}

	// Even a legal action cannot be sent under the human's ID.
	status := testGameStatus(t, router, created.GameID)
	move.Action = status["legal_actions"].([]interface{})[0].(string)
	move.RosterPlayerID = "roster_player_0"
	if response := researchJSONRequest(t, router, http.MethodPost, url, move, "secret"); response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("human request to bot endpoint returned %d, want 422", response.Code)
	}
	status = testGameStatus(t, router, created.GameID)
	if status["current_turn_roster_player_id"] != "roster_player_1" || len(status["actions"].([]interface{})) != 0 {
		t.Fatalf("a rejected move changed the opening turn: %#v", status)
	}
}

// TestHumanTurnHidesClueOptions prevents the policy from learning its own cards.
func TestHumanTurnHidesClueOptions(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	// Put the human first. Their valid clues would identify the policy's suits and ranks.
	payload := researchSingleGamePayload()
	payload.SeededInitialLayout.SeatOrder = []int{0, 1}
	payload.SeededInitialLayout.RosterPlayerToSeatID = map[string]string{"0": "seat_0", "1": "seat_1"}
	created := createTestGame(t, router, payload)
	connectTestHuman(t, router, created)
	status := researchJSONRequest(t, router, http.MethodGet, "/research/sessions/"+created.GameID+"/status", nil, "secret")
	var view struct {
		Actor string   `json:"current_turn_roster_player_id"`
		Legal []string `json:"legal_actions"`
	}
	if status.Code != http.StatusOK || json.Unmarshal(status.Body.Bytes(), &view) != nil {
		t.Fatalf("get status returned %d: %s", status.Code, status.Body)
	}
	if view.Actor != "roster_player_0" || view.Legal == nil || len(view.Legal) != 0 {
		t.Fatalf("expected a human turn with an empty legal list, got %#v", view)
	}
}

// TestResearchLegalActionsIncludeEveryVisibleClue checks the clues against the actual human hand.
func TestResearchLegalActionsIncludeEveryVisibleClue(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	payload := researchSingleGamePayload()

	created := createTestGame(t, router, payload)
	connectTestHuman(t, router, created)

	status := testGameStatus(t, router, created.GameID)
	legalActions := status["legal_actions"].([]interface{})
	legalActionSet := make(map[string]bool, len(legalActions))
	for _, action := range legalActions {
		legalActionSet[action.(string)] = true
	}

	table, ok := tables.Get(created.TableID, true)
	if !ok {
		t.Fatalf("created table %d does not exist", created.TableID)
	}
	table.Lock(nil)
	targetHand := append([]*Card(nil), table.Game.Players[1].Hand...)
	table.Unlock(nil)

	for _, card := range targetHand {
		expectedRankClue := researchEncodeAction(ResearchBotAction{
			Type:   ActionTypeRankClue,
			Target: 1,
			Value:  card.Rank,
		})
		if !legalActionSet[expectedRankClue] {
			t.Fatalf("missing legal rank clue %s from %#v", expectedRankClue, legalActions)
		}
		expectedColorClue := researchEncodeAction(ResearchBotAction{
			Type:   ActionTypeColorClue,
			Target: 1,
			Value:  card.SuitIndex,
		})
		if !legalActionSet[expectedColorClue] {
			t.Fatalf("missing legal color clue %s from %#v", expectedColorClue, legalActions)
		}
	}
}

// createTestGame starts a single table through the same HTTP endpoint as the launcher.
func createTestGame(t *testing.T, router *gin.Engine, payload ResearchCreatePayload) CreatedResearchSingleGame {
	t.Helper()
	response := researchJSONRequest(t, router, http.MethodPost, "/research/single-game", payload, "secret")
	if response.Code != http.StatusCreated {
		t.Fatalf("game creation returned HTTP %d: %s", response.Code, response.Body)
	}
	var created CreatedResearchSingleGame
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatalf("read game creation response: %v", err)
	}
	return created
}

// connectTestHuman follows the issued link and attaches the session the browser would open.
func connectTestHuman(t *testing.T, router *gin.Engine, created CreatedResearchSingleGame) *Session {
	t.Helper()
	token := path.Base(created.JoinLinks["roster_player_0"])
	join, ok := researchJoinTokens[token]
	if !ok {
		t.Fatalf("magic join token was not registered: %s", token)
	}

	redirect := httptest.NewRecorder()
	router.ServeHTTP(redirect, httptest.NewRequest(http.MethodGet, "/join/"+token, nil))
	if redirect.Code != http.StatusFound {
		t.Fatalf("expected magic join redirect, got %d: %s", redirect.Code, redirect.Body.String())
	}
	expectedLocation := "/pre-game/" + strconv.FormatUint(created.TableID, 10) + "?researchMagicJoin=" + token
	if redirect.Header().Get("Location") != expectedLocation {
		t.Fatalf("expected magic join redirect to %q, got %q", expectedLocation, redirect.Header().Get("Location"))
	}
	userID, username, ok := researchMagicJoinTokenCredentials(token)
	if !ok {
		t.Fatal("expected magic join token to resolve websocket credentials")
	}
	if userID != join.UserID || username != join.Username {
		t.Fatalf(
			"expected token credentials (%d,%q), got (%d,%q)",
			join.UserID,
			join.Username,
			userID,
			username,
		)
	}

	session := NewFakeSession(join.UserID, join.Username)
	researchHandleGuestConnected(session)
	return session
}

// testGameStatus reads the current turn from the authenticated session endpoint.
func testGameStatus(t *testing.T, router *gin.Engine, gameID string) map[string]interface{} {
	t.Helper()
	statusResponse := researchJSONRequest(
		t,
		router,
		http.MethodGet,
		"/research/sessions/"+gameID+"/status",
		nil,
		"secret",
	)
	if statusResponse.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", statusResponse.Code, statusResponse.Body.String())
	}
	var status map[string]interface{}
	if err := json.Unmarshal(statusResponse.Body.Bytes(), &status); err != nil {
		t.Fatalf("failed to parse status response: %v", err)
	}
	return status
}

// researchTestInit resets local tables and loads the game's real definitions.
func researchTestInit(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	t.Setenv("HANABI_LIVE_ADMIN_TOKEN", "secret")
	projectPath = path.Clean("../..")
	jsonPath = path.Join(projectPath, "packages", "game", "src", "json")
	tables = NewTables()
	sessions = NewSessions()
	researchSessions = make(map[string]*ResearchSession)
	researchJoinTokens = make(map[string]*ResearchJoinToken)
	researchGuestUsers = make(map[int]*ResearchJoinToken)
	isDev = true
	colorsInit()
	suitsInit()
	variantsInit()
	charactersInit()
	actionsFunctionsInit()
}

// researchTestRouter mounts both sets of handlers in memory for one game.
func researchTestRouter() *gin.Engine {
	router := gin.New()
	store := cookie.NewStore([]byte("test-session-secret"))
	router.Use(gsessions.Sessions(HTTPSessionName, store))
	registerResearchRoutes(router)
	registerResearchPublicRoutes(router)
	return router
}

// researchJSONRequest sends an optional authenticated JSON payload to the test handler.
func researchJSONRequest(
	t *testing.T,
	router *gin.Engine,
	method string,
	url string,
	payload interface{},
	adminToken string,
) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("failed to marshal request payload: %v", err)
	}
	request := httptest.NewRequest(method, url, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if adminToken != "" {
		request.Header.Set("Authorization", "Bearer "+adminToken)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

// researchSingleGamePayload builds a bot-first deal with distinct seat and roster orders.
func researchSingleGamePayload() ResearchCreatePayload {
	return ResearchCreatePayload{
		Mode: "single_game",
		Game: ResearchGamePayload{
			GameSeed:        researchIntPtr(102),
			IdentityDisplay: "anonymous",
		},
		RosterPlayers: []ResearchRosterPlayer{
			{
				RosterIndex:    0,
				RosterPlayerID: "roster_player_0",
				Type:           "human",
				DisplayName:    "Ada",
			},
			{
				RosterIndex:    1,
				RosterPlayerID: "roster_player_1",
				Type:           "bot",
			},
		},
		SeededInitialLayout: ResearchSeededInitialLayout{
			DeckOrder: researchValidDeck(),
			SeatOrder: []int{1, 0},
			RosterPlayerToSeatID: map[string]string{
				"0": "seat_1",
				"1": "seat_0",
			},
		},
	}
}

// researchIntPtr represents a supplied seed, including zero.
func researchIntPtr(value int) *int {
	return &value
}

// researchValidDeck returns an ordered standard deck in JAXMARL coordinates.
func researchValidDeck() []ResearchCardIdentity {
	counts := []int{3, 2, 2, 2, 1}
	deck := make([]ResearchCardIdentity, 0, 50)
	for color := 0; color < 5; color++ {
		for rank, count := range counts {
			for i := 0; i < count; i++ {
				deck = append(deck, ResearchCardIdentity{Color: color, Rank: rank})
			}
		}
	}
	return deck
}

// researchExpectedLiveSuitIndexForJAXMARLColor accounts for the last two suits changing order.
func researchExpectedLiveSuitIndexForJAXMARLColor(color int) int {
	if color == 3 {
		return 4
	}
	if color == 4 {
		return 3
	}
	return color
}
