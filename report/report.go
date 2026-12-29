package report

type Report struct {
	ContentMatches [][]string `json:"content_matches"`
	NameMatches    [][]string `json:"name_matches"`
	// Unmatched lists files with no content match, including those that were too
	// small to compare. If --if-kept or similar was specified, matches between
	// files that may not be kept do not count. If --match omits "content", this
	// also includes the first file of each match.
	Unmatched []string `json:"unmatched"`
}
