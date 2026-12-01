package portfolio

import (
	_ "embed"
	"encoding/json"
)

//go:embed example.json
var exampleData []byte

// ExampleSnapshot returns the same fictional positions bundled in the UI.
func ExampleSnapshot() Snapshot {
	var snapshot Snapshot
	if err := json.Unmarshal(exampleData, &snapshot); err != nil {
		panic("invalid bundled sample snapshot: " + err.Error())
	}
	return snapshot
}
