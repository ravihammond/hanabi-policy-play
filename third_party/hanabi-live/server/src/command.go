package main

import (
	"context"
)

type CommandData struct {
	// various
	TableID uint64 `json:"tableID"`

	// setting
	Name    string `json:"name"`
	Setting string `json:"setting"`

	// action
	Votes  []int `json:"-"`
	Type   int   `json:"type"`
	Target int   `json:"target"`
	Value  int   `json:"value"`

	// note
	Note  string `json:"note"`
	Order int    `json:"order"`

	// inactive
	Inactive bool `json:"inactive"`

	// Used when a command handler calls another command handler
	// (e.g. the mutex lock is already acquired and does not need to be acquired again)
	NoTableLock  bool `json:"-"` // To avoid "t.Lock()"
	NoTablesLock bool `json:"-"` // To avoid "tables.Lock()"
}

// The launcher owns the table. The browser plays its seat and can rejoin it.
var commandMap = map[string]func(context.Context, *Session, *CommandData){
	"getGameInfo1":  commandGetGameInfo1,
	"getGameInfo2":  commandGetGameInfo2,
	"loaded":        commandLoaded,
	"action":        commandAction,
	"note":          commandNote,
	"setting":       commandSetting,
	"inactive":      commandInactive,
	"tableReattend": commandTableReattend,
}
