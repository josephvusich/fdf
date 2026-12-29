package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"github.com/josephvusich/fdf/report"
)

func writeReport(path string, pairs, namePairs [][]string, tooSmall []string, db *db) error {
	if path == "" {
		return nil
	}

	fmt.Printf("Writing %s...\n", path)

	// Files that were too small to compare have no known match either
	unmatched := slices.Clone(tooSmall)
	for _, r := range db.allRecords() {
		if !r.everMatchedContent {
			unmatched = append(unmatched, r.FilePath)
		}
	}
	slices.Sort(unmatched)
	unmatched = slices.Compact(unmatched) // nested roots may repeat a path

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
