package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/josephvusich/fdf/report"
)

func writeReport(path string, pairs, namePairs [][]string, db *db) error {
	if path == "" {
		return nil
	}

	fmt.Printf("Writing %s...\n", path)

	// Sorted by path, as that is the order of allRecords
	var unmatched []string
	for _, r := range db.allRecords() {
		if !r.everMatchedContent {
			unmatched = append(unmatched, r.FilePath)
		}
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(&report.Report{
		ContentMatches: pairs,
		NameMatches:    namePairs,
		Unmatched:      unmatched,
	})
}
