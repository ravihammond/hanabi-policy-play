package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"

	gsessions "github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

const (
	researchDeckColors = 5
	researchDeckRanks  = 5
)

var (
	researchDeckCountsByRank                  = []int{3, 2, 2, 2, 1}
	researchJAXMARLColorToHanabiLiveSuitIndex = []int{0, 1, 2, 4, 3}
	researchSessions                          = make(map[string]*ResearchSession)
	researchJoinTokens                        = make(map[string]*ResearchJoinToken)
	researchGuestUsers                        = make(map[int]*ResearchJoinToken)
	researchSessionsMutex                     sync.Mutex
)

type ResearchCardIdentity struct {
	Color int `json:"color"`
	Rank  int `json:"rank"`
}

type ResearchSeededInitialLayout struct {
	DeckOrder            []ResearchCardIdentity `json:"deck_order"`
	SeatOrder            []int                  `json:"seat_order"`
	RosterPlayerToSeatID map[string]string      `json:"roster_player_to_seat_id"`
}

type ResearchGamePayload struct {
	GameSeed        *int   `json:"game_seed"`
	IdentityDisplay string `json:"identity_display"`
}

type ResearchRosterPlayer struct {
	RosterIndex    int    `json:"roster_index"`
	RosterPlayerID string `json:"roster_player_id"`
	Type           string `json:"type"`
	DisplayName    string `json:"display_name,omitempty"`
}

type ResearchCreatePayload struct {
	Mode                string                      `json:"mode"`
	Game                ResearchGamePayload         `json:"game"`
	RosterPlayers       []ResearchRosterPlayer      `json:"roster_players"`
	SeededInitialLayout ResearchSeededInitialLayout `json:"seeded_initial_layout"`
}

type CreatedResearchSingleGame struct {
	TableID      uint64            `json:"table_id"`
	GameID       string            `json:"game_id"`
	Mode         string            `json:"mode"`
	GameSeed     int               `json:"game_seed"`
	LayoutSource string            `json:"layout_source"`
	SeatOrder    []int             `json:"seat_order"`
	JoinLinks    map[string]string `json:"join_links"`
}

type ResearchSession struct {
	GameID                string
	TableID               uint64
	RosterPlayerIDsBySeat []string
	HumanID               string
}

type ResearchJoinToken struct {
	TableID  uint64
	UserID   int
	Username string
}

type ResearchBotActionPayload struct {
	RosterPlayerID string `json:"roster_player_id"`
	Action         string `json:"action"`
}

type ResearchBotAction struct {
	Type   int `json:"type"`
	Target int `json:"target"`
	Value  int `json:"value"`
}

type validatedResearchLayout struct {
	deckOrder []*CardIdentity
	seatOrder []int
}

// registerResearchRoutes mounts the launcher's four control endpoints on the private port.
func registerResearchRoutes(router *gin.Engine) {
	router.GET("/health", researchHealth)
	router.POST("/research/single-game", researchCreateSingleGame)
	router.GET("/research/sessions/:gameID/status", researchGetSessionStatus)
	router.POST("/research/sessions/:gameID/bot-action", researchPostBotAction)
}

// registerResearchPublicRoutes exposes only the human join link on the browser port.
func registerResearchPublicRoutes(router *gin.Engine) {
	router.GET("/join/:token", researchMagicJoin)
}

// researchHealth reports readiness without requiring a session.
func researchHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// researchCreateSingleGame reserves a private table from the launcher's seeded layout.
func researchCreateSingleGame(c *gin.Context) {
	if !researchRequireAdminToken(c) {
		return
	}

	var payload ResearchCreatePayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
		return
	}
	if payload.Mode != "single_game" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"detail": "Control API only creates single_game sessions in this route."})
		return
	}

	layout, err := validateResearchPayload(payload)
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"detail": err.Error()})
		return
	}

	// Resolve the validated seat order once for both the table and its HTTP session.
	roster := make([]ResearchRosterPlayer, len(payload.RosterPlayers))
	seats := make([]ResearchRosterPlayer, len(layout.seatOrder))
	for _, player := range payload.RosterPlayers {
		roster[player.RosterIndex] = player
	}
	for index, rosterIndex := range layout.seatOrder {
		seats[index] = roster[rosterIndex]
	}
	table := createResearchSingleGameTable(payload.Game, seats, layout)
	gameID := fmt.Sprintf("single_game_%d", *payload.Game.GameSeed)
	links := registerSingleGame(gameID, table, seats)
	c.JSON(http.StatusCreated, CreatedResearchSingleGame{
		TableID:      table.ID,
		GameID:       gameID,
		Mode:         "single_game",
		GameSeed:     *payload.Game.GameSeed,
		LayoutSource: "payload",
		SeatOrder:    layout.seatOrder,
		JoinLinks:    links,
	})
}

// researchGetSessionStatus returns the confirmed moves and the player due to act.
func researchGetSessionStatus(c *gin.Context) {
	if !researchRequireAdminToken(c) {
		return
	}

	session, ok := researchSessionForRequest(c)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, researchSessionStatus(session))
}

// researchPostBotAction accepts a legal move from the policy and reports the result.
func researchPostBotAction(c *gin.Context) {
	if !researchRequireAdminToken(c) {
		return
	}

	session, ok := researchSessionForRequest(c)
	if !ok {
		return
	}

	var payload ResearchBotActionPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"detail": err.Error()})
		return
	}
	if payload.RosterPlayerID == session.HumanID {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"detail": "Only a policy may submit a bot action."})
		return
	}

	// Release the action lock before status takes its own snapshot.
	if researchApplyBotAction(c, session, payload) {
		c.JSON(http.StatusOK, researchSessionStatus(session))
	}
}

// researchApplyBotAction checks turn ownership and applies the move under one table lock.
func researchApplyBotAction(c *gin.Context, session *ResearchSession, payload ResearchBotActionPayload) bool {
	ctx := context.Background()
	table, exists := getTableAndLock(ctx, nil, session.TableID, true, true)
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Game table is not valid."})
		return false
	}
	defer table.Unlock(ctx)
	game := table.Game
	if !table.Running || game == nil {
		c.JSON(http.StatusConflict, gin.H{"detail": "Game has not started."})
		return false
	}
	if game.EndCondition != EndConditionInProgress {
		c.JSON(http.StatusConflict, gin.H{"detail": "Game has already completed."})
		return false
	}

	// Several policies can act in succession, but only the active one owns this turn.
	active := session.RosterPlayerIDsBySeat[game.ActivePlayerIndex]
	if active == session.HumanID {
		c.JSON(http.StatusConflict, gin.H{"detail": "It is the human's turn."})
		return false
	}
	if payload.RosterPlayerID != active {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"detail": "Only the active policy may move."})
		return false
	}
	if err := researchApplyAction(ctx, table, payload.Action); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"detail": err.Error()})
		return false
	}
	return true
}

// researchApplyAction submits exactly one move while the caller holds the table mutex.
func researchApplyAction(ctx context.Context, table *Table, encoded string) error {
	// Accept only an exact move string from the server's current legal list.
	game := table.Game
	var action ResearchBotAction
	if !stringInSlice(encoded, researchLegalActions(game)) || json.Unmarshal([]byte(encoded), &action) != nil {
		return fmt.Errorf("Bot action is not legal in the current state.")
	}

	// We already own this table's lock. The table registry still needs its read lock.
	previousActions := len(game.Actions2)
	commandAction(ctx, table.Players[game.ActivePlayerIndex].Session, &CommandData{
		TableID: table.ID, Type: action.Type, Target: action.Target, Value: action.Value,
		NoTableLock: true,
	})
	if len(game.Actions2) != previousActions+1 {
		return fmt.Errorf("Action was rejected by the game.")
	}
	return nil
}

// researchMagicJoin binds a browser session to its reserved seat and redirects to the table.
func researchMagicJoin(c *gin.Context) {
	token := c.Param("token")
	researchSessionsMutex.Lock()
	join, ok := researchJoinTokens[token]
	researchSessionsMutex.Unlock()
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"detail": "This join link is invalid."})
		return
	}

	session := gsessions.Default(c)
	session.Set("userID", join.UserID)
	if err := session.Save(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"detail": "Failed to save the browser session."})
		return
	}

	joinQuery := url.QueryEscape(token)
	path := fmt.Sprintf("/pre-game/%d?researchMagicJoin=%s", join.TableID, joinQuery)
	if table, ok := tables.Get(join.TableID, true); ok {
		table.Lock(context.Background())
		if table.Running {
			path = fmt.Sprintf("/game/%d?researchMagicJoin=%s", join.TableID, joinQuery)
		}
		table.Unlock(context.Background())
	}
	c.Redirect(http.StatusFound, path)
}

// researchMagicJoinTokenCredentials resolves a join link for a WebSocket connection.
func researchMagicJoinTokenCredentials(token string) (int, string, bool) {
	if token == "" || token == "1" {
		return 0, "", false
	}
	researchSessionsMutex.Lock()
	defer researchSessionsMutex.Unlock()
	join, ok := researchJoinTokens[token]
	if !ok {
		return 0, "", false
	}
	return join.UserID, join.Username, true
}

// researchSessionForRequest resolves the game ID or sends an HTTP 404 response.
func researchSessionForRequest(c *gin.Context) (*ResearchSession, bool) {
	gameID := c.Param("gameID")
	researchSessionsMutex.Lock()
	session, ok := researchSessions[gameID]
	researchSessionsMutex.Unlock()
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"detail": "Session is not valid."})
		return nil, false
	}
	return session, true
}

// researchRequireAdminToken rejects game control calls without the launcher's token.
func researchRequireAdminToken(c *gin.Context) bool {
	adminToken := os.Getenv("HANABI_LIVE_ADMIN_TOKEN")
	expected := "Bearer " + adminToken
	if adminToken == "" || c.GetHeader("Authorization") != expected {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"detail": "Admin token is required."})
		return false
	}
	return true
}

// validateResearchPayload checks the number of seats before reserving a table.
func validateResearchPayload(payload ResearchCreatePayload) (*validatedResearchLayout, error) {
	// Check the supported table size before using roster indices.
	players := payload.RosterPlayers
	if len(players) < 2 || len(players) > 5 {
		return nil, fmt.Errorf("a game requires 2 to 5 players")
	}
	if err := validateResearchRoster(players); err != nil {
		return nil, err
	}
	if payload.Game.GameSeed == nil {
		return nil, fmt.Errorf("Payload must include game.game_seed metadata.")
	}
	return validateResearchLayout(payload.SeededInitialLayout, len(players))
}

// validateResearchRoster checks IDs, roster positions and role names before indexing the roster.
func validateResearchRoster(players []ResearchRosterPlayer) error {
	// Count browser seats while checking the IDs that route each policy's moves.
	humans := 0
	seenIndexes := make([]bool, len(players))
	seenIDs := make(map[string]bool)
	for _, player := range players {
		if player.RosterIndex < 0 || player.RosterIndex >= len(players) {
			return fmt.Errorf("Roster Player indexes must be a permutation of 0..%d.", len(players)-1)
		}
		if seenIndexes[player.RosterIndex] {
			return fmt.Errorf("Roster Player indexes must be unique.")
		}
		seenIndexes[player.RosterIndex] = true
		if player.RosterPlayerID == "" {
			return fmt.Errorf("Roster Player must include roster_player_id.")
		}
		if seenIDs[player.RosterPlayerID] {
			return fmt.Errorf("Roster Player IDs must be unique.")
		}
		seenIDs[player.RosterPlayerID] = true
		if player.Type == "human" {
			humans++
		} else if player.Type != "bot" {
			return fmt.Errorf("Roster Player type must be human or bot.")
		}
	}
	if humans != 1 {
		return fmt.Errorf("a game requires exactly one human")
	}
	return nil
}

// validateResearchLayout checks the supplied deck and both descriptions of the seating.
func validateResearchLayout(layout ResearchSeededInitialLayout, numPlayers int) (*validatedResearchLayout, error) {
	deck, err := validateResearchDeckOrder(layout.DeckOrder)
	if err != nil {
		return nil, err
	}
	seatOrder, err := validateResearchSeatOrder(layout.SeatOrder, numPlayers)
	if err != nil {
		return nil, err
	}
	if err := validateResearchAssignmentMap(seatOrder, layout.RosterPlayerToSeatID); err != nil {
		return nil, err
	}
	return &validatedResearchLayout{
		deckOrder: deck,
		seatOrder: seatOrder,
	}, nil
}

// validateResearchDeckOrder converts the complete JAXMARL deck without changing draw order.
func validateResearchDeckOrder(deckOrder []ResearchCardIdentity) ([]*CardIdentity, error) {
	expectedSize := researchDeckColors * sumInts(researchDeckCountsByRank)
	if len(deckOrder) != expectedSize {
		return nil, fmt.Errorf("Deck Order must contain %d cards, got %d.", expectedSize, len(deckOrder))
	}
	// Count cards by the original zero-based color and rank before conversion.
	var counts [researchDeckColors][researchDeckRanks]int
	converted := make([]*CardIdentity, 0, len(deckOrder))
	for _, card := range deckOrder {
		if card.Color < 0 || card.Color >= researchDeckColors || card.Rank < 0 || card.Rank >= researchDeckRanks {
			return nil, fmt.Errorf("Deck Order card (%d, %d) is outside JAXMARL card ranges.", card.Color, card.Rank)
		}
		counts[card.Color][card.Rank]++
		converted = append(converted, &CardIdentity{
			SuitIndex: researchHanabiLiveSuitIndexFromJAXMARLColor(card.Color),
			Rank:      card.Rank + 1,
		})
	}
	for color := 0; color < researchDeckColors; color++ {
		for rank, expected := range researchDeckCountsByRank {
			actual := counts[color][rank]
			if actual != expected {
				return nil, fmt.Errorf("Deck Order has %d copies of (%d, %d), expected %d.", actual, color, rank, expected)
			}
		}
	}
	return converted, nil
}

// researchHanabiLiveSuitIndexFromJAXMARLColor maps a validated color to the matching suit.
func researchHanabiLiveSuitIndexFromJAXMARLColor(color int) int {
	// JAXMARL cards are R,Y,G,W,B; Hanabi.live No Variant suits are R,Y,G,B,P.
	return researchJAXMARLColorToHanabiLiveSuitIndex[color]
}

// validateResearchSeatOrder requires a unique seat for every player.
func validateResearchSeatOrder(seatOrder []int, numPlayers int) ([]int, error) {
	if len(seatOrder) != numPlayers {
		return nil, fmt.Errorf("Seat Order must contain %d roster indexes, got %d.", numPlayers, len(seatOrder))
	}
	seen := make([]bool, numPlayers)
	for _, rosterIndex := range seatOrder {
		if rosterIndex < 0 || rosterIndex >= numPlayers || seen[rosterIndex] {
			return nil, fmt.Errorf("Seat Order must be a permutation of roster indexes 0..%d.", numPlayers-1)
		}
		seen[rosterIndex] = true
	}
	return append([]int(nil), seatOrder...), nil
}

// validateResearchAssignmentMap checks the inverse mapping against the seat order.
func validateResearchAssignmentMap(seatOrder []int, assignment map[string]string) error {
	if len(assignment) != len(seatOrder) {
		return fmt.Errorf("Roster Player-to-Seat ID assignment must be derived from Seat Order.")
	}
	for seatIndex, rosterIndex := range seatOrder {
		key := strconv.Itoa(rosterIndex)
		expected := fmt.Sprintf("seat_%d", seatIndex)
		if assignment[key] != expected {
			return fmt.Errorf("Roster Player-to-Seat ID assignment must be derived from Seat Order.")
		}
	}
	return nil
}

// createResearchSingleGameTable seats the players without letting the server shuffle the deal.
func createResearchSingleGameTable(game ResearchGamePayload, seats []ResearchRosterPlayer, layout *validatedResearchLayout) *Table {
	ctx := context.Background()
	gameSeed := *game.GameSeed
	tables.Lock(ctx)
	defer tables.Unlock(ctx)

	tableName := fmt.Sprintf("hanabi-%d-%d", gameSeed, time.Now().UnixNano())
	table := NewTable(tableName, 0)
	table.Visible = false
	table.MaxPlayers = len(seats)
	table.Players = make([]*Player, len(seats))
	table.Options = NewOptions()
	table.Options.NumPlayers = len(seats)
	table.Options.VariantName = DefaultVariantName
	table.ExtraOptions = &ExtraOptions{
		DatabaseID:        -1,
		NoWriteToDatabase: true,
		JSONReplay:        false,
		CustomNumPlayers:  len(seats),
		CustomDeck:        layout.deckOrder,
		ResearchGameSeed:  strconv.Itoa(gameSeed),
	}
	// Policies are ready immediately. Only a browser join can activate the human seat.
	for seatIndex, rosterPlayer := range seats {
		userID := researchUserIDForTableSeat(table.ID, seatIndex)
		username := researchDisplayName(game.IdentityDisplay, rosterPlayer, seatIndex)
		session := NewFakeSession(userID, username)
		present := rosterPlayer.Type == "bot"
		if present {
			sessions.Set(userID, session)
		}
		table.Players[seatIndex] = &Player{
			UserID:    userID,
			Name:      username,
			Session:   session,
			Present:   present,
			Stats:     &PregameStats{NumGames: 0, Variant: NewUserStatsRow()},
			LastTyped: time.Time{},
		}
		tables.AddPlaying(userID, table.ID)
	}
	table.OwnerID = table.Players[0].UserID
	table.OwnerUsername = table.Players[0].Name
	tables.Set(table.ID, table)
	return table
}

// registerSingleGame publishes a session and its only human join link together.
func registerSingleGame(gameID string, table *Table, seats []ResearchRosterPlayer) map[string]string {
	session := &ResearchSession{GameID: gameID, TableID: table.ID}
	session.RosterPlayerIDsBySeat = make([]string, len(seats))
	var humanSeat int
	for i, player := range seats {
		session.RosterPlayerIDsBySeat[i] = player.RosterPlayerID
		if player.Type == "human" {
			session.HumanID = player.RosterPlayerID
			humanSeat = i
		}
	}

	// Reuse the reserved human identity when the browser reconnects.
	human := table.Players[humanSeat]
	token := researchNewJoinToken()
	join := &ResearchJoinToken{TableID: table.ID, UserID: human.UserID, Username: human.Name}
	researchSessionsMutex.Lock()
	researchSessions[gameID] = session
	researchJoinTokens[token] = join
	researchGuestUsers[join.UserID] = join
	researchSessionsMutex.Unlock()
	return map[string]string{session.HumanID: researchPublicBaseURL() + "/join/" + token}
}

// researchPublicBaseURL builds the local browser address used in the join link.
func researchPublicBaseURL() string {
	host := os.Getenv("DOMAIN")
	if host == "" {
		host = "127.0.0.1"
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "80"
	}
	if port == "80" {
		envPort := os.Getenv("HANABI_LIVE_PORT")
		if envPort != "" {
			port = envPort
		}
	}
	return "http://" + host + ":" + port
}

// researchNewJoinToken generates an opaque URL component for a single human seat.
func researchNewJoinToken() string {
	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(tokenBytes)
}

// researchUserIDForTableSeat keeps local guests outside the positive account ID range.
func researchUserIDForTableSeat(tableID uint64, seatIndex int) int {
	return -100000 - int(tableID)*10 - seatIndex
}

// researchDisplayName selects the configured name or the anonymous seat label.
func researchDisplayName(identityDisplay string, player ResearchRosterPlayer, seatIndex int) string {
	if identityDisplay == "show_display_names" {
		if player.DisplayName != "" {
			return player.DisplayName
		}
		return player.RosterPlayerID
	}
	return fmt.Sprintf("Player %d", seatIndex+1)
}

// sumInts totals the standard card multiplicities for one suit.
func sumInts(values []int) int {
	total := 0
	for _, value := range values {
		total += value
	}
	return total
}

// researchSessionStatus includes empty arrays while the human is still joining.
func researchSessionStatus(session *ResearchSession) gin.H {
	status := gin.H{
		"game_id":                       session.GameID,
		"current_turn_roster_player_id": nil,
		"legal_actions":                 []string{},
		"game_finished":                 false,
		"final_score":                   nil,
		"terminal_reason":               nil,
		"actions":                       []gin.H{},
	}
	researchAttachTableStatus(status, session)
	return status
}

// researchAttachTableStatus reads the current turn and moves under one table lock.
func researchAttachTableStatus(status gin.H, session *ResearchSession) {
	ctx := context.Background()
	table, ok := tables.Get(session.TableID, true)
	if !ok {
		return
	}
	table.Lock(ctx)
	defer table.Unlock(ctx)

	status["table_id"] = table.ID
	status["active_game_started"] = table.Running
	if !table.Running || table.Game == nil {
		return
	}

	game := table.Game
	finished := game.EndCondition > EndConditionInProgress
	status["game_finished"] = finished
	status["final_score"] = game.Score
	status["terminal_reason"] = researchTerminalReason(game.EndCondition)
	status["actions"] = researchActionSummaries(game.Actions2)
	if !finished && game.ActivePlayerIndex >= 0 && game.ActivePlayerIndex < len(session.RosterPlayerIDsBySeat) {
		actor := session.RosterPlayerIDsBySeat[game.ActivePlayerIndex]
		status["current_turn_roster_player_id"] = actor
		// Only the browser may see the human's available clues about policy hands.
		if actor != session.HumanID {
			status["legal_actions"] = researchLegalActions(game)
		}
	}
}

// researchActionSummaries keeps the move sequence the policy adapter replays.
func researchActionSummaries(actions []*GameAction) []gin.H {
	summaries := make([]gin.H, 0, len(actions))
	for index, action := range actions {
		summaries = append(summaries, gin.H{
			"turn_index": index,
			"type":       action.Type,
			"target":     action.Target,
			"value":      action.Value,
		})
	}
	return summaries
}

// researchTerminalReason converts the game's end condition to a stable label.
func researchTerminalReason(endCondition int) interface{} {
	if endCondition == EndConditionInProgress {
		return nil
	}
	switch endCondition {
	case EndConditionNormal:
		return "normal"
	case EndConditionStrikeout:
		return "strikeout"
	case EndConditionTimeout:
		return "timeout"
	case EndConditionTerminatedByPlayer:
		return "terminated_by_player"
	case EndConditionTerminatedByVote:
		return "terminated_by_vote"
	default:
		return fmt.Sprintf("end_condition_%d", endCondition)
	}
}

// researchLegalActions lists card orders and distinct clues for the policy's turn.
func researchLegalActions(game *Game) []string {
	if game == nil || game.EndCondition > EndConditionInProgress {
		return []string{}
	}
	// Every own slot permits at most two moves. Each teammate can receive
	// at most one clue per rank and color, even when a hand has duplicates.
	currentPlayer := game.Players[game.ActivePlayerIndex]
	maxClues := (len(game.Players) - 1) * (researchDeckRanks + researchDeckColors)
	actions := make([]string, 0, 2*len(currentPlayer.Hand)+maxClues)
	variant := variants[game.Options.VariantName]
	canDiscard := !variant.AtMaxClueTokens(game.ClueTokens)
	for _, card := range currentPlayer.Hand {
		play := ResearchBotAction{Type: ActionTypePlay, Target: card.Order}
		actions = append(actions, researchEncodeAction(play))
		if canDiscard {
			discard := ResearchBotAction{Type: ActionTypeDiscard, Target: card.Order}
			actions = append(actions, researchEncodeAction(discard))
		}
	}
	if game.ClueTokens < variant.GetAdjustedClueTokens(1) {
		return actions
	}

	for seat, teammate := range game.Players {
		if seat == game.ActivePlayerIndex {
			continue
		}
		// Live ranks start at one, while colors start at zero. Reset these
		// flags for each seat because identical clues can target different hands.
		var seenRanks [researchDeckRanks + 1]bool
		var seenColors [researchDeckColors]bool
		for _, card := range teammate.Hand {
			if !seenRanks[card.Rank] {
				clue := ResearchBotAction{Type: ActionTypeRankClue, Target: seat, Value: card.Rank}
				actions = append(actions, researchEncodeAction(clue))
				seenRanks[card.Rank] = true
			}
			if !seenColors[card.SuitIndex] {
				clue := ResearchBotAction{Type: ActionTypeColorClue, Target: seat, Value: card.SuitIndex}
				actions = append(actions, researchEncodeAction(clue))
				seenColors[card.SuitIndex] = true
			}
		}
	}
	return actions
}

// researchEncodeAction formats a legal move for the launcher to send back unchanged.
func researchEncodeAction(action ResearchBotAction) string {
	encoded, err := json.Marshal(action)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

// researchHandleGuestConnected starts the deal on first join and resumes it on reconnect.
func researchHandleGuestConnected(s *Session) {
	researchSessionsMutex.Lock()
	join, ok := researchGuestUsers[s.UserID]
	researchSessionsMutex.Unlock()
	if !ok {
		return
	}

	ctx := NewSessionContext(s)
	table, exists := getTableAndLock(ctx, s, join.TableID, true, true)
	if !exists {
		return
	}
	defer table.Unlock(ctx)

	for _, player := range table.Players {
		if player.UserID == s.UserID {
			player.Session = s
			player.Present = !table.Running
			break
		}
	}
	s.SetTableID(table.ID)
	if table.Running {
		s.SetStatus(StatusPlaying)
		s.NotifyTableStart(table)
		return
	}

	s.SetStatus(StatusPregame)
	s.NotifyTableJoined(table)
	table.NotifyPlayerChange()
	s.NotifySpectators(table)
	if researchAllSeatsPresent(table) {
		tableStart(table, s.UserID)
		for _, player := range table.Players {
			if player.Session != nil {
				player.Session.SetStatus(StatusPlaying)
				player.Session.SetTableID(table.ID)
			}
		}
	}
}

// researchGuestUsername resolves the name for a returning browser.
func researchGuestUsername(userID int) (string, bool) {
	researchSessionsMutex.Lock()
	join, ok := researchGuestUsers[userID]
	researchSessionsMutex.Unlock()
	if !ok {
		return "", false
	}
	return join.Username, true
}

// researchAllSeatsPresent reports whether the table can start.
func researchAllSeatsPresent(table *Table) bool {
	for _, player := range table.Players {
		if !player.Present {
			return false
		}
	}
	return true
}
