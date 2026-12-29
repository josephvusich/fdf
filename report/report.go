package report

type Report struct {
	ContentMatches [][]string `json:"content_matches"`
	NameMatches    [][]string `json:"name_matches"`
	// Unmatched lists scanned files with no content match. If --match omits
	// "content", this also includes the first file of each match.
	Unmatched []string `json:"unmatched"`
}
