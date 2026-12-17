package main

import (
	"net/http"
	"net/http/httptest"
	"path"
	"testing"
)

// TestPlayRoutes checks both sides of the public HTTP boundary. The browser
// can load its game and assets, while creation stays on the private listener.
func TestPlayRoutes(t *testing.T) {
	researchTestInit(t)
	versionPath = path.Join(projectPath, "VERSION")
	t.Setenv("COMPOSE_PROJECT_NAME", "game-a")
	router := newPlayRouter("test-secret")
	for _, page := range []string{
		"/pre-game/42", "/game/42", "/public/img/favicon-16x16.png", "/favicon.ico",
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, page, nil))
		if response.Code != http.StatusOK || response.Body.Len() == 0 {
			t.Errorf("GET %s should serve game content, got %d", page, response.Code)
		}
	}

	for _, request := range []struct{ method, path string }{
		{"GET", "/"}, {"GET", "/lobby"}, {"GET", "/create-table"}, {"GET", "/shared-replay/1"},
		{"GET", "/history"}, {"GET", "/export/1"}, {"GET", "/api/v1/variants"},
		{"GET", "/password-reset"}, {"GET", "/shutdown"}, {"POST", "/login"},
		{"POST", "/research/single-game"}, {"GET", "/research/sessions/game/status"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(request.method, request.path, nil))
		if response.Code != http.StatusNotFound {
			t.Errorf("%s %s is reachable (status %d)", request.method, request.path, response.Code)
		}
	}
}

// TestPlayJoinCookies checks actual join responses for two isolated games.
// Browsers share localhost cookies across ports, even on different Compose stacks.
func TestPlayJoinCookies(t *testing.T) {
	for _, project := range []string{"game-a", "game-b"} {
		researchTestInit(t)
		t.Setenv("COMPOSE_PROJECT_NAME", project)
		created := createTestGame(t, researchTestRouter(), researchSingleGamePayload())
		request := httptest.NewRequest(http.MethodGet, created.JoinLinks["roster_player_0"], nil)
		response := httptest.NewRecorder()
		newPlayRouter("test-secret").ServeHTTP(response, request)
		cookies := response.Result().Cookies()
		if response.Code != http.StatusFound || len(cookies) != 1 {
			t.Fatalf("join returned %d with %d cookies", response.Code, len(cookies))
		}
		session := cookies[0]
		if session.Name != "policyplay-"+project+".sid" || session.Value == "" {
			t.Errorf("expected a game-specific session, got %q", session.Name)
		}
		if session.MaxAge != 0 || !session.Expires.IsZero() || session.Domain != "" || session.Path != "/" {
			t.Error("expected a host-only cookie for this browser session")
		}
		if !session.HttpOnly || session.SameSite != http.SameSiteStrictMode {
			t.Error("expected HttpOnly and SameSite=Strict")
		}
	}
}

// TestPlayCommands prevents a browser from starting another game on this server.
func TestPlayCommands(t *testing.T) {
	// Keep the board controls while reserving game setup for the launcher.
	for _, name := range []string{"action", "loaded", "getGameInfo1", "getGameInfo2", "note"} {
		if commandMap[name] == nil {
			t.Errorf("game command %q is unavailable", name)
		}
	}
	for _, name := range []string{"tableCreate", "tableStart", "tableRestart", "tableSpectate", "replayCreate", "chat"} {
		if commandMap[name] != nil {
			t.Errorf("unexpected browser command %q", name)
		}
	}
}

// TestPlaySocketRejectsUnknownGuest checks access before a game is opened.
func TestPlaySocketRejectsUnknownGuest(t *testing.T) {
	// Neither a missing cookie nor a fabricated invitation identifies a player.
	researchTestInit(t)
	router := newPlayRouter("test-secret")
	for _, target := range []string{"/ws", "/ws?researchMagicJoin=unknown"} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, target, nil))
		if response.Code != http.StatusUnauthorized {
			t.Errorf("GET %s should reject anonymous upgrades, got %d", target, response.Code)
		}
	}
}

// TestOpeningMoveDelivery covers the gap between sending history and receiving loaded.
func TestOpeningMoveDelivery(t *testing.T) {
	researchTestInit(t)
	router := researchTestRouter()
	created := createTestGame(t, router, researchSingleGamePayload())
	human := connectTestHuman(t, router, created)
	table, _ := tables.Get(created.TableID, true)

	// The policy never sends a browser acknowledgement. The human needs the
	// opening history before accepting individual moves, including on rejoin.
	for _, attempt := range []string{"join", "rejoin"} {
		if attempt == "rejoin" {
			researchHandleGuestConnected(human)
		}
		if !table.Players[0].Present || table.Players[1].Present {
			t.Errorf("%s should start with only the policy ready", attempt)
		}
		commandGetGameInfo2(NewSessionContext(human), human, &CommandData{TableID: table.ID})
		if !table.Players[1].Present {
			t.Errorf("%s can lose the next policy move while waiting for loaded", attempt)
		}
	}
}
