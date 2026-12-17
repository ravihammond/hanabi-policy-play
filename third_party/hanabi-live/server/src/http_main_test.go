package main

import (
	"bytes"
	"net/http/httptest"
	"path"
	"testing"
)

// TestMainPageTitleUsesWebsiteNameInDevMode checks what the player sees in the tab.
func TestMainPageTitleUsesWebsiteNameInDevMode(t *testing.T) {
	researchTestInit(t)
	// Use the same version Docker copies into the bundle when it builds the game.
	versionPath = path.Join(projectPath, "VERSION")

	response := httptest.NewRecorder()
	httpServeTemplate(response, &TemplateData{
		Title:  "Main",
		Domain: "localhost",
		IsDev:  isDev,
	}, "main")

	body := response.Body.Bytes()
	if bytes.Contains(body, []byte("<title>Test</title>")) {
		t.Fatalf("main page title still uses the dev placeholder: %q", titleHTML(body))
	}
	if !bytes.Contains(body, []byte("<title>Hanabi</title>")) {
		t.Fatalf("main page title does not use WebsiteName: %q", titleHTML(body))
	}
}

// titleHTML extracts the page title for a concise test failure.
func titleHTML(body []byte) []byte {
	// Report no title when the template omitted either tag.
	start := bytes.Index(body, []byte("<title>"))
	end := bytes.Index(body, []byte("</title>"))
	if start == -1 || end == -1 || end < start {
		return nil
	}
	return body[start : end+len("</title>")]
}
