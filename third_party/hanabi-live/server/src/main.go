// Local Hanabi Live for one human and up to four policies.
package main

import (
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Hanabi-Live/hanabi-live/logger"
	"github.com/gin-gonic/gin"
	"github.com/sasha-s/go-deadlock"
)

// The local edition always serves the editable client and disables idle timeouts.
const isDev = true

var (
	projectPath string
	jsonPath    string
	versionPath string

	models          *Models
	datetimeStarted time.Time
	tables          = NewTables()
)

// main starts one local server with the same version as its browser bundle.
func main() {
	// Resolve files next to the executable so an extracted ZIP works like a clone.
	executable, err := os.Executable()
	if err != nil {
		panic(err)
	}
	projectPath = filepath.Dir(executable)
	jsonPath = filepath.Join(projectPath, "packages", "game", "src", "json")
	versionPath = filepath.Join(projectPath, "public", "js", "bundles", "version.txt")

	logger.Init(isDev)
	defer logger.Sync()
	deadlock.Opts.DisableLockOrderDetection = true

	// Read the version produced alongside the client, even without Git metadata.
	version := getVersion()
	if version < 1 {
		logger.Fatal("Missing or invalid Hanabi Live client version")
		return
	}
	logger.Info("Starting Hanabi Live version " + strconv.Itoa(version))

	// Confirm the schema before accepting an invitation or a move.
	models, err = modelsInit()
	if err != nil {
		logger.Fatal("Could not connect to PostgreSQL: " + err.Error())
		return
	}
	defer models.Close()
	if err := models.Metadata.TestDatabase(); err != nil {
		logger.Fatal("Could not read Hanabi Live schema: " + err.Error())
		return
	}

	// Load the normal game rules before either HTTP listener starts.
	colorsInit()
	suitsInit()
	variantsInit()
	actionsFunctionsInit()
	charactersInit()
	websocketInit()
	datetimeStarted = time.Now()
	gin.SetMode(gin.ReleaseMode)
	go httpLocalhostInit()
	httpInit()
}
