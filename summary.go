package main

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dustin/go-humanize"
)

// entryState describes what became of a single entry.
type entryState int

const (
	statePending     entryState = iota // not processed, as the run was interrupted
	stateDone                          // deleted, hardlinked, cloned, or copied
	stateKept                          // others were matched with this file
	stateMatched                       // has a match, but no operation was requested
	stateUnmatched                     // no match found
	stateProtected                     // excluded from operations by --protect
	stateLinked                        // already a hardlink of its match
	stateAlias                         // the same file as another entry, not a hardlink
	stateRestricted                    // has a match, but may not be operated on
	stateEmpty                         // zero bytes
	stateTooSmall                      // below options.MinSize
	stateHidden                        // file or directory
	stateSymlink                       // symlinks are not followed
	stateExcluded                      // excluded by --exclude
	stateNotRecursed                   // directory, --recursive was not specified
	stateUnreadable                    // file or directory
	stateFailed                        // the operation failed
	stateCount
)

// Folders are listed individually unless there are more than this.
const maxFolders = 10

// summary tracks the state of every entry that was found. An entry is a file, a
// symlink, or a directory that was not entered.
type summary struct {
	mutex   sync.Mutex
	started time.Time
	folders []*folder
	space   spaceTracker
}

// folder is a directory (or file) named on the command line.
type folder struct {
	name   string
	isFile bool
	states [stateCount]total

	// Some of its entries were counted as part of an earlier folder
	overlaps bool
}

type total struct {
	count, size int64
}

func (t *total) add(count, size int64) {
	t.count += count
	t.size += count * size
}

type entry struct {
	folder *folder
	state  entryState
	size   int64
}

func (s *summary) start() {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.started = time.Now()
}

// addFolder begins a new folder, to which subsequent entries are added.
func (s *summary) addFolder(name string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.folders = append(s.folders, &folder{name: name})
}

// updateFolder modifies the folder that was added last.
func (s *summary) updateFolder(update func(f *folder)) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	update(s.folders[len(s.folders)-1])
}

func (s *summary) addEntry(state entryState, size int64) *entry {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	e := &entry{folder: s.folders[len(s.folders)-1], state: state, size: size}
	e.folder.states[state].add(1, size)
	return e
}

// set moves an entry to a different state. No-op if e is nil.
func (s *summary) set(e *entry, state entryState) {
	if e == nil {
		return
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.setLocked(e, state)
}

func (s *summary) setLocked(e *entry, state entryState) {
	e.folder.states[e.state].add(-1, e.size)
	e.state = state
	e.folder.states[state].add(1, e.size)
}

// done records a successful operation, or one that --dry-run prevented.
func (s *summary) done(v verb, dup, kept *fileRecord, hardlinked bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	if dup.entry != nil {
		s.setLocked(dup.entry, stateDone)
	}
	s.space.apply(v, dup, kept, hardlinked)
}

// matched records that dup has a match, in the absence of a verb.
func (s *summary) matched(dup, kept *fileRecord, hardlinked bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	state := stateMatched
	if hardlinked {
		state = stateLinked
	}
	if dup.entry != nil {
		s.setLocked(dup.entry, state)
	}
	s.space.apply(VerbNone, dup, kept, hardlinked)
}

// failures returns the number of entries that could not be read or operated on.
func (s *summary) failures() (count int64) {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	for _, f := range s.folders {
		count += f.states[stateUnreadable].count + f.states[stateFailed].count
	}
	return count
}

// Format returns the summary. scanErr is the reason the run ended early, if any.
func (s *summary) Format(o *options, interrupted bool, scanErr error) string {
	failures := s.failures()

	s.mutex.Lock()
	defer s.mutex.Unlock()

	elapsed := formatElapsed(time.Since(s.started))
	var lines []string
	switch {
	case scanErr != nil:
		lines = append(lines, fmt.Sprintf("Incomplete (%s): %s", elapsed, scanErr))
	case interrupted:
		lines = append(lines, fmt.Sprintf("Interrupted (%s)", elapsed))
	case o.DryRun:
		lines = append(lines, fmt.Sprintf("Dry run, nothing was changed (%s)", elapsed))
	default:
		lines = append(lines, fmt.Sprintf("Finished (%s)", elapsed))
	}

	folders := s.folders
	if n := len(folders); scanErr != nil && n > 0 && folders[n-1].count() == 0 {
		folders = folders[:n-1] // could not be scanned
	}
	if len(folders) > maxFolders {
		folders = []*folder{combine(folders)}
	}
	for _, f := range folders {
		lines = append(lines, f.format(o)...)
	}

	if line := formatSpace(o, s.space.freed); line != "" {
		lines = append(lines, line)
	}
	if failures != 0 {
		lines = append(lines, plural(failures, "entry", "entries")+" failed, see the errors above")
	}
	return strings.Join(lines, "\n")
}

func combine(folders []*folder) *folder {
	all := &folder{}
	noun := "folders"
	for _, f := range folders {
		if f.isFile {
			noun = "paths"
		}
		for state, t := range f.states {
			all.states[state].count += t.count
			all.states[state].size += t.size
		}
	}
	all.name = fmt.Sprintf("%d %s", len(folders), noun)
	return all
}

func (f *folder) count() (count int64) {
	for _, t := range f.states {
		count += t.count
	}
	return count
}

func (f *folder) format(o *options) (lines []string) {
	count := f.count()
	if count == 0 {
		if f.overlaps {
			return []string{f.name + ": already counted above"}
		}
		return []string{f.name + ": no entries"}
	}
	lines = append(lines, f.name+": "+plural(count, "entry", "entries"))

	v := o.Verb()
	indent := "  "
	if v != VerbNone {
		wouldBe := ""
		if o.DryRun {
			wouldBe = "would be "
		}
		done := f.states[stateDone]
		if done.count != 0 {
			lines = append(lines, fmt.Sprintf("  %d %s%s%s", done.count, wouldBe, v.PastTense(), done.formatSize()))
		}
		if rest := count - done.count; rest != 0 {
			adjective := "unchanged"
			if v == VerbDelete {
				adjective = "retained"
			}
			lines = append(lines, fmt.Sprintf("  %d %s%s", rest, wouldBe, adjective))
		}
		indent = "    "
	}

	for _, r := range f.reasons(o) {
		if t := f.states[r.state]; t.count != 0 {
			label := r.one
			if t.count != 1 && r.many != "" {
				label = r.many
			}
			lines = append(lines, fmt.Sprintf("%s%d %s%s", indent, t.count, label, t.formatSize()))
		}
	}
	return lines
}

type reason struct {
	state     entryState
	one, many string // many is empty if it is the same as one
}

// reasons returns a label for every state but stateDone, in display order.
func (f *folder) reasons(o *options) []reason {
	unmatched := "unmatched"
	if o.MatchMode.has(matchHardlink) {
		unmatched = "not hardlinked"
	}
	return []reason{
		{stateMatched, "matched", ""},
		{stateKept, "kept copy", "kept copies"},
		{stateUnmatched, unmatched, ""},
		{stateProtected, "protected", ""},
		{stateLinked, "already hardlinked", ""},
		{stateAlias, "same file by another path", ""},
		{stateRestricted, "duplicate, retained by --protect or --if-kept", "duplicates, retained by --protect or --if-kept"},
		{stateEmpty, "empty", ""},
		{stateTooSmall, "too small to compare", ""},
		{stateHidden, "hidden (use --include-hidden)", ""},
		{stateSymlink, "symlink", "symlinks"},
		{stateExcluded, "excluded", ""},
		{stateNotRecursed, "folder not scanned (use --recursive)", "folders not scanned (use --recursive)"},
		{stateUnreadable, "could not be read", ""},
		{stateFailed, "could not be " + o.Verb().PastTense(), ""},
		{statePending, "not processed", ""},
	}
}

func (t total) formatSize() string {
	if t.size <= 0 {
		return ""
	}
	return fmt.Sprintf(" (%s)", humanize.IBytes(uint64(t.size)))
}

func formatSpace(o *options, freed int64) string {
	switch {
	case freed > 0:
		verb := "Freed"
		if o.Verb() == VerbNone {
			verb = "Could free"
		} else if o.DryRun {
			verb = "Would free"
		}
		return fmt.Sprintf("%s up to %s", verb, humanize.IBytes(uint64(freed)))
	case freed < 0:
		verb := "Uses"
		if o.DryRun {
			verb = "Would use"
		}
		return fmt.Sprintf("%s up to %s more", verb, humanize.IBytes(uint64(-freed)))
	}
	return ""
}

func formatElapsed(d time.Duration) string {
	switch {
	case d < time.Millisecond:
		d = d.Round(time.Microsecond)
	case d < time.Second:
		d = d.Round(time.Millisecond)
	case d < time.Minute:
		d = d.Round(100 * time.Millisecond)
	default:
		d = d.Round(time.Second)
	}
	return d.String()
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
