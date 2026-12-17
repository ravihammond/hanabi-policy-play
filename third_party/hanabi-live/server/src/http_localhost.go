package main

import (
	"net"
	"net/http"
	"os"
	"strconv"

	"github.com/Hanabi-Live/hanabi-live/logger"
	"github.com/gin-gonic/gin"
)

// httpLocalhostInit starts the launcher's control listener on its own port.
func httpLocalhostInit() {
	// Compose binds the container listener to a loopback port on the host.
	host := os.Getenv("LOCALHOST_HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	port := os.Getenv("LOCALHOST_PORT")
	if port == "" {
		port = "8081"
	}
	server := &http.Server{
		Addr:         net.JoinHostPort(host, port),
		Handler:      localControlRouter(),
		ReadTimeout:  HTTPReadTimeout,
		WriteTimeout: HTTPWriteTimeout,
	}
	if err := server.ListenAndServe(); err != nil {
		logger.Fatal("Local game control server stopped: " + err.Error())
	}
}

// localControlRouter restricts the private port to health and game operations.
func localControlRouter() *gin.Engine {
	router := gin.Default()
	registerResearchRoutes(router)
	return router
}

// logoutUser closes the socket when a player signs out in the browser.
func logoutUser(userID int) {
	s, ok := sessions.Get(userID)

	if !ok {
		logger.Info("Attempted to manually log out user " + strconv.Itoa(userID) + ", " +
			"but they were not online.")
		return
	}

	if err := s.ms.Close(); err != nil {
		logger.Error("Failed to manually close the WebSocket session for user " +
			strconv.Itoa(userID) + ": " + err.Error())
	} else {
		logger.Info("Successfully terminated the WebSocket session for user " +
			strconv.Itoa(userID) + ".")
	}
}
