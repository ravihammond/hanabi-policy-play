package main

import (
	"net/http"
	"sync/atomic"

	gsessions "github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// httpWS admits only the human invited to the local game.
func httpWS(c *gin.Context) {
	// An explicit invitation takes precedence over any older browser session.
	var userID int
	var username string
	var ok bool
	if token := c.Query("researchMagicJoin"); token != "" {
		userID, username, ok = researchMagicJoinTokenCredentials(token)
	} else {
		userID, _ = gsessions.Default(c).Get("userID").(int)
		username, ok = researchGuestUsername(userID)
	}
	if !ok {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}

	// Each reconnect gets a new socket ID while keeping the player's seat.
	keys := map[string]interface{}{
		"sessionID": atomic.AddUint64(&sessionIDCounter, 1),
		"userID":    userID,
		"username":  username,
	}
	if err := melodyRouter.HandleRequestWithKeys(c.Writer, c.Request, keys); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
	}
}
