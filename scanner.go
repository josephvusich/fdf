package main

import (
	"errors"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/dustin/go-humanize"
)

type scanner struct {
	Mutex struct {
		// For removing filesystem files prior to linking/cloning, get read lock
		// Termination of process requires write lock
		Destructive sync.RWMutex
	}

	table   *fileTable
	options options
	summary summary

	// Files that may not be kept, to be processed after those that may be
	deferred []deferredFile

	// Paths that were already visited; nil unless directories overlap
	visited map[string]struct{}
}

type deferredFile struct {
	path, pathSuffix string

	// fileTable state at the time of the walk
	scanDir, relDir string

	entry *entry
}

func newScanner() *scanner {
	s := &scanner{}
	s.table = newFileTable(&s.options, &s.summary)
	s.options.MustKeep.DefaultInclude = true
	return s
}

// Don't display warnings for these dotfiles
var silentSkip = map[string]struct{}{
	".DS_Store":               {},
	".DocumentRevisions-V100": {},
	".Spotlight-V100":         {},
	".TemporaryItems":         {},
	".Trashes":                {},
	".fseventsd":              {},
}

func (f *scanner) Scan(dirs ...string) (err error) {
	if f.options.MatchMode == 0 {
		return errors.New("MatchMode not specified in options")
	}
	if !f.options.Quiet {
		f.table.termWidth, _ = terminalWidth()
	}
	f.summary.start()

	wd, err := os.Getwd()
	if err != nil {
		return err
	}

	if len(dirs) == 0 {
		dirs = []string{wd}
	}

	if err = checkAliasedRoots(dirs, f.options.Recursive); err != nil {
		return err
	}
	if rootsOverlap(dirs) {
		f.visited = map[string]struct{}{}
	}

	for _, d := range dirs {
		suffixes := map[string]string{}

		if f.table.scanDir, err = filepath.Abs(d); err != nil {
			return fmt.Errorf("unable to resolve \"%s\": %w", d, err)
		}
		if f.table.relDir, err = filepath.Rel(wd, f.table.scanDir); err != nil || len(f.table.relDir) >= len(f.table.scanDir) {
			f.table.relDir = f.table.scanDir
		}

		f.summary.addFolder(f.table.relDir)

		if err = filepath.Walk(f.table.scanDir, func(path string, info os.FileInfo, inErr error) error {
			pathSuffix := ""
			if info != nil && !info.IsDir() {
				dir := filepath.Dir(path)
				suffix, ok := suffixes[dir]
				if !ok {
					suffix, err = filepath.Rel(f.table.scanDir, dir)
					if err != nil {
						suffix = dir
					}
					suffixes[dir] = suffix
				}
				pathSuffix = suffix
			}
			return f.walkFunc(path, pathSuffix, info, inErr)
		}); err != nil {
			return err
		}
	}

	for _, d := range f.deferred {
		f.table.scanDir, f.table.relDir = d.scanDir, d.relDir
		f.processFile(d.path, d.pathSuffix, d.entry)
	}

	return nil
}

// scanRoot is a scan root along with its physical location.
type scanRoot struct {
	typed string // as given on the command line
	abs   string // prefix of every path scanned under this root
	isDir bool

	// The root itself, followed by each of its parents, with symlinks resolved
	ancestors []pathAncestor
}

type pathAncestor struct {
	info os.FileInfo
	tail string // path from this ancestor down to the original path
}

// checkAliasedRoots returns an error if two roots would scan the same files
// under different paths, e.g., "real" and "link/real" where link is a symlink
// to the current directory. Protection rules match on the path, so a protected
// file would otherwise be unprotected when reached through the other root.
//
// Repeated and nested roots are permitted as long as both yield the same paths.
func checkAliasedRoots(dirs []string, recursive bool) error {
	var roots []*scanRoot
	seen := map[string]struct{}{}
	for _, d := range dirs {
		abs, err := filepath.Abs(d)
		if err != nil {
			return fmt.Errorf("unable to resolve \"%s\": %w", d, err)
		}
		if _, dup := seen[abs]; dup {
			continue
		}
		seen[abs] = struct{}{}

		// Missing roots are reported by the scan, and symlinks are not followed
		st, err := os.Lstat(abs)
		if err != nil || st.Mode()&os.ModeSymlink != 0 {
			continue
		}
		roots = append(roots, &scanRoot{typed: d, abs: abs, isDir: st.IsDir(), ancestors: pathAncestors(abs)})
	}

	for _, outer := range roots {
		for _, inner := range roots {
			if inner == outer || !outer.isDir || len(outer.ancestors) == 0 {
				continue
			}
			for depth, a := range inner.ancestors {
				if !recursive && (depth > 1 || depth == 1 && inner.isDir) {
					break
				}
				if !os.SameFile(outer.ancestors[0].info, a.info) {
					continue
				}
				if filepath.Join(outer.abs, a.tail) != inner.abs {
					return fmt.Errorf("\"%s\" and \"%s\" reach the same files by different paths; list only one", outer.typed, inner.typed)
				}
				break
			}
		}
	}
	return nil
}

// pathAncestors returns abs and each of its parents, nearest first, with
// symlinks resolved. The result is empty if abs does not exist.
func pathAncestors(abs string) (ancestors []pathAncestor) {
	path, err := filepath.EvalSymlinks(abs)
	if err != nil {
		path = abs
	}
	tail := ""
	for {
		info, err := os.Stat(path)
		if err != nil {
			return ancestors
		}
		ancestors = append(ancestors, pathAncestor{info: info, tail: tail})

		parent := filepath.Dir(path)
		if parent == path {
			return ancestors
		}
		tail = filepath.Join(filepath.Base(path), tail)
		path = parent
	}
}

// rootsOverlap reports whether a path could be visited through more than one of
// the roots.
func rootsOverlap(dirs []string) bool {
	seen := map[string]struct{}{}
	var roots []string
	for _, d := range dirs {
		abs, err := filepath.Abs(d)
		if err != nil {
			return true
		}
		if _, dup := seen[abs]; dup {
			return true
		}
		seen[abs] = struct{}{}
		roots = append(roots, abs)
	}
	for _, r := range roots {
		for parent := filepath.Dir(r); parent != r; r, parent = parent, filepath.Dir(parent) {
			if _, ok := seen[parent]; ok {
				return true
			}
		}
	}
	return false
}

// addEntry adds an entry to the summary. Returns nil if path was already visited
// through another root, in which case it must not be processed again.
func (f *scanner) addEntry(path string, state entryState, size int64) *entry {
	if f.visited != nil {
		if _, ok := f.visited[path]; ok {
			f.summary.updateFolder(func(root *folder) { root.overlaps = true })
			return nil
		}
		f.visited[path] = struct{}{}
	}
	return f.summary.addEntry(state, size)
}

func (f *scanner) walkFunc(path, pathSuffix string, info os.FileInfo, inErr error) error {
	if info == nil {
		return fmt.Errorf("unable to stat: %s", path)
	}
	typ := info.Mode()
	base := filepath.Base(path)

	if inErr != nil {
		if _, silent := silentSkip[base]; !silent {
			fmt.Printf("%s: %s\n", path, inErr)
			f.addEntry(path, stateUnreadable, 0)
		}
		return nil
	}

	// Hidden entries are skipped unless --include-hidden is given, except that
	// an explicitly named scan root is always scanned. OS metadata in
	// silentSkip is never scanned unless named explicitly.
	if path != f.table.scanDir && base[0] == '.' {
		_, silent := silentSkip[base]
		if silent || !f.options.IncludeHidden {
			if !silent {
				f.addEntry(path, stateHidden, 0)
				if f.options.Verbose {
					fmt.Printf("%s: skipping hidden entry (use --include-hidden)\n", path)
				}
			}
			if typ.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
	}

	f.table.progress(path, true)

	// Avoid hogging too many resources
	time.Sleep(0)

	if typ.IsDir() {
		if !f.options.Recursive && path != f.table.scanDir {
			f.addEntry(path, stateNotRecursed, 0)
			return filepath.SkipDir
		}
		return nil
	}

	if path == f.table.scanDir {
		f.summary.updateFolder(func(root *folder) { root.isFile = true })
	}

	if typ&os.ModeSymlink != 0 {
		f.addEntry(path, stateSymlink, 0)
		return nil
	}

	entry := f.addEntry(path, statePending, info.Size())
	if entry == nil {
		return nil
	}

	// Were a file that may not be kept processed before one that may be, only
	// the first of several duplicates would be available to match the latter.
	if !f.options.MustKeep.Includes(path) {
		f.deferred = append(f.deferred, deferredFile{path, pathSuffix, f.table.scanDir, f.table.relDir, entry})
		return nil
	}

	f.processFile(path, pathSuffix, entry)
	return nil
}

// processFile matches a single file, performs the requested operation, and
// reports the result.
func (f *scanner) processFile(path, pathSuffix string, e *entry) {
	match, current, err := f.table.find(path, pathSuffix)
	if current != nil {
		current.entry = e
	}

	m, ok := err.(matchFlag)
	if !ok {
		f.summary.set(e, stateUnreadable)
		fmt.Println(err)
		return
	}

	switch {
	case m == fileIsIgnored:
		f.summary.set(e, stateExcluded)
	case m == fileIsSkipped && e.size == 0:
		f.summary.set(e, stateEmpty)
	case m == fileIsSkipped:
		f.summary.set(e, stateTooSmall)
	case m != fileIsUnique:
		f.processMatch(current, match, m)
	case match.FilePath != current.FilePath:
		fmt.Printf("%s: same file as %s, reached by another path; ignored\n", current.RelPath, match.RelPath)
		f.summary.set(e, stateAlias)
	case current.FailedChecksum != nil:
		f.summary.set(e, stateUnreadable)
	case current.Protect(&f.options.Protect):
		f.summary.set(e, stateProtected)
	default:
		f.summary.set(e, stateUnmatched)
	}
}

// perform runs a single operation on dup and records the result. Returns true
// if it succeeded, or would have been attempted if not for --dry-run. A signal
// does not end the process until the operation has completed.
func (f *scanner) perform(verb verb, dup, kept *fileRecord, hardlinked bool, operation func() error) bool {
	f.Mutex.Destructive.RLock()
	defer f.Mutex.Destructive.RUnlock()

	switch err := operation(); err {
	case nil:
		fmt.Printf(" success\n")
	case noErrDryRun:
		fmt.Printf(" skipped\n")
	default:
		fmt.Printf(" %s: %s\n", dup.RelPath, err)
		f.summary.set(dup.entry, stateFailed)
		return false
	}
	f.summary.done(verb, dup, kept, hardlinked)
	return true
}

var (
	// Used as a special status for dry-runs
	// Files skipped for other reasons should use fileIsSkipped
	// Unlike fileIsSkipped, noErrDryRun displays the filepath along with "skipped"
	noErrDryRun = errors.New("skipped")
)

// selectAndSwap returns true if current should be kept, replacing match,
// based on protection status and filename preferences. Returns an error
// if both records are protected.
func (f *scanner) selectAndSwap(current, match *fileRecord, m matchFlag) (swapMatch bool, err error) {
	currentCanBeKept := current.SatisfiesKept(&f.options.MustKeep)
	matchCanBeKept := match.SatisfiesKept(&f.options.MustKeep)

	currentProtected := current.Protect(&f.options.Protect)
	if currentProtected && f.options.Verbose {
		fmt.Printf("    skip( %s ) protected\n", current.RelPath)
	}
	matchProtected := match.Protect(&f.options.Protect)
	if matchProtected && f.options.Verbose {
		fmt.Printf("    skip( %s ) protected\n", match.RelPath)
	}

	canSwap := !matchProtected && currentCanBeKept
	canAvoidSwap := !currentProtected && matchCanBeKept

	if canSwap != canAvoidSwap {
		return canSwap, nil
	}

	if !canSwap && !canAvoidSwap {
		return false, fileIsSkipped
	}

	if m.has(matchCopyName) && len(current.FoldedName) < len(match.FoldedName) {
		if f.options.Verbose {
			fmt.Printf("  keep-shortest( %s ) kept\n", current.RelPath)
		}
		return true, nil
	}

	if filepath.Dir(current.FilePath) == filepath.Dir(match.FilePath) && current.FoldedName < match.FoldedName {
		if f.options.Verbose {
			fmt.Printf("  keep-first-in-sort( %s ) kept\n", current.RelPath)
		}
		return true, nil
	}

	if f.options.TimestampBehavior != TimestampIgnore && f.options.TimestampBehavior != "" {
		currentNewer := current.ModTime().After(match.ModTime())
		wantNewer := f.options.TimestampBehavior == TimestampNewer

		// Equal timestamps express no preference, so the first file is kept
		if currentNewer == wantNewer && !current.ModTime().Equal(match.ModTime()) {
			if f.options.Verbose {
				fmt.Printf("  %s( %s ) kept\n", f.options.TimestampBehavior, current.RelPath)
			}
			return true, nil
		}
	}

	return false, nil
}

// markKept records that others were matched with r, which remains in place.
func (f *scanner) markKept(r *fileRecord) {
	state := stateKept
	if f.options.Verb() == VerbNone {
		state = stateMatched
	} else if r.Protect(&f.options.Protect) {
		state = stateProtected
	}
	f.summary.set(r.entry, state)
}

func (f *scanner) processMatch(current, match *fileRecord, m matchFlag) {
	verb := f.options.Verb()
	hardlinked := m.has(matchHardlink)
	ignored := hardlinked && f.options.IgnoreExistingLinks

	bothProtected := current.Protect(&f.options.Protect) && match.Protect(&f.options.Protect)
	if !ignored && (f.options.Verbose || !bothProtected) {
		comparison := "=="
		if hardlinked {
			comparison = "<=>"
		}
		fmt.Printf("%s %s %s (%s)\n", match.RelPath, comparison, current.RelPath, humanize.IBytes(uint64(current.Size())))
	}

	if verb == VerbNone {
		f.markKept(match)
		if ignored {
			f.summary.set(current.entry, stateLinked)
		} else {
			f.summary.matched(current, match, hardlinked)
		}
		return
	}

	swapMatch, err := f.selectAndSwap(current, match, m)
	if err != nil {
		for _, r := range []*fileRecord{current, match} {
			if r.Protect(&f.options.Protect) {
				f.summary.set(r.entry, stateProtected)
			} else if r == current || r.entry != nil && r.entry.state == stateUnmatched {
				f.summary.set(r.entry, stateRestricted)
			}
		}
		return
	}

	if swapMatch {
		if match.Protect(&f.options.Protect) {
			panic("attempted invalid swap")
		}
		f.table.db.remove(match)
		f.table.db.insert(current)
		match, current = current, match
	}
	f.markKept(match)

	alreadyLinked := ignored || verb == VerbMakeLinks && hardlinked
	if alreadyLinked {
		f.summary.set(current.entry, stateLinked)
	}

	// TODO handle uid and gid and perms
	switch verb {
	case VerbDelete:
		if ignored {
			return
		}
		f.perform(verb, current, match, hardlinked, func() error {
			fmt.Printf("  delete( %s )", current.RelPath)
			if f.options.DryRun {
				return noErrDryRun
			}
			return removeDuplicate(current, match)
		})

	case VerbSplitLinks:
		// Mutually exclusive with --ignore-hardlinks
		if hardlinked || f.options.CopyUnlinked {
			f.replaceFile(verb, current, match, hardlinked)
		}

	case VerbClone, VerbMakeLinks:
		if !alreadyLinked && !f.replaceFile(verb, current, match, hardlinked) {
			return
		}

		// Were current previously the kept file, others may still be linked to it
		for _, d := range current.dependents {
			if alreadyLinked {
				match.dependents = append(match.dependents, d)
			} else if f.updateDependent(verb, d, match) {
				match.dependents = append(match.dependents, d)
			}
		}
		current.dependents = nil
		match.dependents = append(match.dependents, current)
	}
}

// replaceFile replaces dup with a hardlink, clone, or copy of kept.
func (f *scanner) replaceFile(verb verb, dup, kept *fileRecord, hardlinked bool) bool {
	name, create := "clone", cloneFunc
	switch verb {
	case VerbMakeLinks:
		name, create = "hardlink", linkFunc
	case VerbSplitLinks:
		name, create = "copy", copyFunc
	}

	var replacement os.FileInfo
	ok := f.perform(verb, dup, kept, hardlinked, func() error {
		fmt.Printf("  %s( %s => %s )", name, kept.RelPath, dup.RelPath)
		if f.options.DryRun {
			return noErrDryRun
		}

		var tmp string
		for retry := 0; ; retry++ {
			var err error
			if tmp, err = tempName(dup); err != nil {
				return err
			}
			if err = create(kept.FilePath, tmp); err == nil {
				break
			}
			if !errors.Is(err, syscall.EEXIST) {
				os.Remove(tmp)
			} else if retry < 2 {
				continue
			}
			return fmt.Errorf("%s: %w", f.table.Rel(tmp), err)
		}

		info, err := checkReplacement(tmp, dup, kept)
		if err == nil {
			err = os.Rename(tmp, dup.FilePath)
		}
		if err != nil {
			os.Remove(tmp)
			return err
		}
		replacement = info
		return nil
	})
	if replacement != nil {
		// Required by checkUnchanged, should dup have to be replaced again
		dup.FileInfo = replacement
	}
	return ok
}

// updateDependent replaces a file that shares the data of a previously kept
// file, so that it shares the data of the newly kept file instead.
func (f *scanner) updateDependent(verb verb, d, kept *fileRecord) bool {
	if d.Protect(&f.options.Protect) {
		return false // protected files are kept, so this is only a safeguard
	}
	return f.replaceFile(verb, d, kept, false)
}

// These are variables so that tests can simulate failures, as well as changes by
// other processes.
var (
	linkFunc  = os.Link
	cloneFunc = cloneFile
	copyFunc  = copyFile
)

// checkReplacement returns an error unless the file at tmp may replace dup. It
// must be a complete copy of kept, and neither dup nor kept may have been
// modified, as either could then be the only copy of its contents.
func checkReplacement(tmp string, dup, kept *fileRecord) (os.FileInfo, error) {
	for _, r := range []*fileRecord{kept, dup} {
		if err := r.checkUnchanged(r.FilePath); err != nil {
			return nil, fmt.Errorf("not replaced, %w", err)
		}
	}
	info, err := os.Lstat(tmp)
	if err != nil {
		return nil, err
	}
	if info.Size() != kept.Size() {
		return nil, fmt.Errorf("not replaced, copy of %s has %d of %d bytes", kept.RelPath, info.Size(), kept.Size())
	}
	return info, nil
}

func tempName(r *fileRecord) (string, error) {
	dir := filepath.Dir(r.FilePath)
	if dir == "" {
		dir = "."
	}
	f, err := ioutil.TempFile(dir, ".fdf-")
	if err != nil {
		return "", err
	}
	name := f.Name()
	defer os.Remove(name)
	defer f.Close()
	return name, nil
}

// interrupt waits for the current operation to complete, prints the summary, and
// ends the process.
func (f *scanner) interrupt() {
	f.Mutex.Destructive.Lock()
	fmt.Printf("\n%s\n", f.summary.Format(&f.options, true, nil))
	os.Exit(1)
}
