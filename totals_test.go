package main

type testTotal struct {
	count, size uint64
}

type testTotals struct {
	Files, Unique, Links, Cloned, Dupes, Processed, Skipped, Errors, Hidden testTotal
}

// totalsOf derives the counters that existed before the summary was reworked,
// which allows tests that predate it to retain their expected values.
func totalsOf(s *scanner) (t testTotals) {
	sum := func(states ...entryState) (sum testTotal) {
		for _, f := range s.summary.folders {
			for _, state := range states {
				sum.count += uint64(f.states[state].count)
				sum.size += uint64(f.states[state].size)
			}
		}
		return sum
	}

	t.Files = sum(stateDone, stateKept, stateMatched, stateUnmatched, stateProtected, stateLinked, stateAlias, stateRestricted, stateFailed)
	t.Unique = sum(stateKept, stateUnmatched, stateProtected, stateAlias)
	t.Links = sum(stateLinked)
	t.Dupes = sum(stateMatched, stateRestricted, stateFailed) // includes both sides of a match without a verb
	t.Skipped = sum(stateEmpty, stateTooSmall)
	t.Errors = sum(stateFailed, stateUnreadable)
	t.Hidden = sum(stateHidden)
	if s.options.DryRun {
		return t
	}

	t.Processed = sum(stateDone)
	switch s.options.Verb() {
	case VerbMakeLinks:
		t.Links = sum(stateLinked, stateDone)
	case VerbClone:
		t.Cloned = sum(stateDone)
	case VerbSplitLinks:
		t.Dupes = sum(stateRestricted, stateFailed, stateDone)
	}
	return t
}
