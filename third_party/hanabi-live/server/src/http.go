package main

import (
	"net/http"
	"os"
	"path"
	"text/template"
	"time"

	"github.com/Hanabi-Live/hanabi-live/logger"
	"github.com/gin-contrib/gzip"
	gsessions "github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

type TemplateData struct {
	// Shared
	WebsiteName string
	Title       string // Used to populate the "<title>" tag
	Domain      string // Used to validate that the user is going to the correct URL
	Version     int
	IsDev       bool
}

const (
	// HTTPSessionName identifies this app independently of other Hanabi servers.
	HTTPSessionName  = "policyplay"
	HTTPReadTimeout  = 5 * time.Second
	HTTPWriteTimeout = 10 * time.Second
)

var domain string

// httpInit starts the browser listener inside the game's private Compose network.
// Compose assigns it a fresh loopback port on the host.
func httpInit() {
	domain = os.Getenv("DOMAIN")
	secret := os.Getenv("SESSION_SECRET")
	if domain == "" || secret == "" || os.Getenv("COMPOSE_PROJECT_NAME") == "" {
		logger.Fatal("Set DOMAIN, SESSION_SECRET and COMPOSE_PROJECT_NAME before starting Hanabi Live.")
		return
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "80"
	}
	server := &http.Server{
		Addr:         "0.0.0.0:" + port,
		Handler:      newPlayRouter(secret),
		ReadTimeout:  HTTPReadTimeout,
		WriteTimeout: HTTPWriteTimeout,
	}
	if err := server.ListenAndServe(); err != nil {
		logger.Fatal("Could not start Hanabi Live: " + err.Error())
	}
}

// newPlayRouter serves the browser for an already created game. Only the
// private control listener can create tables and submit policy moves.
func newPlayRouter(sessionSecret string) *gin.Engine {
	// Neither access logs nor panic dumps should include a player's join token.
	router := gin.New()
	router.Use(gin.RecoveryWithWriter(nil), gzip.Gzip(gzip.DefaultCompression))

	// Cookies ignore ports. Give each Compose game a distinct browser session
	// so a second game cannot replace an earlier invitation's credentials.
	name := HTTPSessionName + "-" + os.Getenv("COMPOSE_PROJECT_NAME") + ".sid"
	store := cookie.NewStore([]byte(sessionSecret))
	store.Options(gsessions.Options{Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	router.Use(gsessions.Sessions(name, store))
	registerResearchPublicRoutes(router)
	router.GET("/ws", httpWS)
	router.GET("/pre-game/:tableID", httpMain)
	router.GET("/game/:tableID", httpMain)
	router.Static("/public", path.Join(projectPath, "public"))
	router.StaticFile("/favicon.ico", path.Join(projectPath, "public", "img", "favicon.ico"))
	return router
}

// httpServeTemplate renders a browser page inside the shared HTML layout.
func httpServeTemplate(w http.ResponseWriter, data *TemplateData, templateName ...string) {
	// Since we are using the GZip middleware, we have to specify the content type,
	// or else the page will be downloaded by the browser as "download.gz"
	w.Header().Set("Content-Type", "text/html; charset=utf-8")

	viewsPath := path.Join(projectPath, "server", "src", "views")
	layoutPath := path.Join(viewsPath, "layout.tmpl")
	logoPath := path.Join(viewsPath, "logo.tmpl")

	// Turn the slice of file names into a slice of full paths
	for i := 0; i < len(templateName); i++ {
		templateName[i] = path.Join(viewsPath, templateName[i]+".tmpl")
	}

	// ParseFiles reports missing templates as well as syntax errors.
	templateName = append(templateName, layoutPath, logoPath)
	tmpl, err := template.ParseFiles(templateName...)
	if err != nil {
		logger.Error("Failed to create the template: " + err.Error())
		http.Error(
			w,
			http.StatusText(http.StatusInternalServerError),
			http.StatusInternalServerError,
		)
		return
	}

	// Add extra data that should be the same for every page request
	data.WebsiteName = WebsiteName
	data.Version = getVersion()

	// Execute the template and send it to the user
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		logger.Error("Failed to render the game: " + err.Error())
		http.Error(
			w,
			http.StatusText(http.StatusInternalServerError),
			http.StatusInternalServerError,
		)
	}
}
