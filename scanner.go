package main

import (
	"errors"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	totals  totals

	// Files that may not be kept, to be processed after those that may be
	deferred []deferredFile

	// Paths that were already visited; nil unless directories overlap
	visited map[string]struct{}
}

type deferredFile struct {
	path, pathSuffix string

	// fileTable state at the time of the walk
	scanDir, relDir string
}

func newScanner() *scanner {
	s := &scanner{}
	s.table = newFileTable(&s.options, &s.totals)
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
	f.totals.Start()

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
		f.processFile(d.path, d.pathSuffix)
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

// firstVisit returns false if path was already visited through another root.
func (f *scanner) firstVisit(path string) bool {
	if f.visited == nil {
		return true
	}
	if _, ok := f.visited[path]; ok {
		return false
	}
	f.visited[path] = struct{}{}
	return true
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
				f.totals.Hidden.Add(nil)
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

	if !f.options.Recursive && typ.IsDir() && path != f.table.scanDir {
		return filepath.SkipDir
	}

	if typ&os.ModeSymlink != 0 {
		if typ.IsDir() {
			return filepath.SkipDir
		}
		return nil
	}

	if !typ.IsDir() && !f.firstVisit(path) {
		return nil
	}

	// Were a file that may not be kept processed before one that may be, only
	// the first of several duplicates would be available to match the latter.
	if !typ.IsDir() && !f.options.MustKeep.Includes(path) {
		f.deferred = append(f.deferred, deferredFile{path, pathSuffix, f.table.scanDir, f.table.relDir})
		return nil
	}

	f.processFile(path, pathSuffix)
	return nil
}

// processFile matches a single file, performs the requested operation, and
// reports the result.
func (f *scanner) processFile(path, pathSuffix string) {
	current, err := f.execute(path, pathSuffix)
	if err == fileIsSkipped {
		f.totals.Skipped.Add(current)
	} else if err != fileIsIgnored {
		f.totals.Errors.Add(current)
		fmt.Println(err)
	}
}

// perform runs a single operation on file and prints the result. Returns true
// if it succeeded, or would have been attempted if not for --dry-run. A signal
// does not end the process until the operation has completed.
func (f *scanner) perform(file *fileRecord, operation func() error) bool {
	f.Mutex.Destructive.RLock()
	defer f.Mutex.Destructive.RUnlock()

	switch err := operation(); err {
	case nil:
		fmt.Printf(" success\n")
	case noErrDryRun:
		fmt.Printf(" skipped\n")
	default:
		fmt.Printf(" %s: %s\n", file.RelPath, err)
		f.totals.Errors.Add(file)
		return false
	}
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

func (f *scanner) execute(path, pathSuffix string) (current *fileRecord, err error) {
	match, current, err := f.table.find(path, pathSuffix)

	if current != nil {
		f.totals.Files.Add(current)
	}

	m, ok := err.(matchFlag)
	if !ok || m == fileIsIgnored || m == fileIsSkipped {
		return current, err
	}

	if m == fileIsUnique || match == current || match.FilePath == current.FilePath {
		if match.FilePath != current.FilePath {
			fmt.Printf("%s: same file as %s, reached by another path; ignored\n", current.RelPath, match.RelPath)
		}
		f.totals.Unique.Add(current)
		return current, fileIsIgnored
	}

	comparison := "=="
	if m.has(matchHardlink) {
		f.totals.Links.Add(current)
		if f.options.IgnoreExistingLinks {
			return current, fileIsIgnored
		}
		comparison = "<=>"
	} else {
		f.totals.Dupes.Add(current)
	}

	if f.options.Verbose || !current.Protect(&f.options.Protect) || !match.Protect(&f.options.Protect) {
		fmt.Printf("%s %s %s (%s)\n", match.RelPath, comparison, current.RelPath, humanize.IBytes(uint64(current.Size())))
	}

	verb := f.options.Verb()
	if verb == VerbNone {
		return current, fileIsIgnored
	}

	swapMatch, err := f.selectAndSwap(current, match, m)
	if err != nil {
		return current, err
	}

	if swapMatch {
		if match.Protect(&f.options.Protect) {
			panic("attempted invalid swap")
		}
		f.table.db.remove(match)
		f.table.db.insert(current)
		match, current = current, match
	}

	// TODO handle uid and gid and perms
	hardlinked := m.has(matchHardlink)
	switch verb {
	case VerbDelete:
		if f.perform(current, func() error {
			fmt.Printf("  delete( %s )", current.RelPath)
			if f.options.DryRun {
				return noErrDryRun
			}
			return removeDuplicate(current, match, hardlinked)
		}) {
			f.countProcessed(verb, current, match, hardlinked)
		}

	case VerbSplitLinks:
		if (hardlinked || f.options.CopyUnlinked) && f.replaceFile(verb, current, match) {
			f.countProcessed(verb, current, match, hardlinked)
		}

	case VerbClone, VerbMakeLinks:
		if verb == VerbClone || !hardlinked {
			if !f.replaceFile(verb, current, match) {
				return current, fileIsIgnored
			}
			f.countProcessed(verb, current, match, hardlinked)
		}

		// Were current previously the kept file, others may still be linked to it
		for _, d := range current.dependents {
			if verb == VerbMakeLinks && hardlinked {
				match.dependents = append(match.dependents, d)
				continue
			}
			if f.updateDependent(verb, d, match) {
				match.addDependent(d.fileRecord, f.options.DryRun)
			}
		}
		current.dependents = nil
		match.addDependent(current, f.options.DryRun || verb == VerbMakeLinks && hardlinked)
	}

	return current, fileIsIgnored
}

func (f *scanner) countProcessed(verb verb, current, match *fileRecord, hardlinked bool) {
	if f.options.DryRun {
		f.totals.Skipped.Add(current)
		return
	}
	f.totals.Processed.Add(current)

	before := &f.totals.Dupes
	if hardlinked {
		before = &f.totals.Links
	}
	before.Remove(current)
	switch verb {
	case VerbMakeLinks:
		f.totals.Links.Add(match)
	case VerbSplitLinks:
		f.totals.Dupes.Add(current)
	case VerbClone:
		f.totals.Cloned.Add(match)
	}
}

// replaceFile replaces dup with a hardlink, clone, or copy of kept.
func (f *scanner) replaceFile(verb verb, dup, kept *fileRecord) bool {
	name, create := "clone", cloneFile
	switch verb {
	case VerbMakeLinks:
		name, create = "hardlink", os.Link
	case VerbSplitLinks:
		name, create = "copy", copyFunc
	}

	return f.perform(dup, func() error {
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

		err := checkSameSize(kept.FilePath, tmp)
		if err == nil {
			err = os.Rename(tmp, dup.FilePath)
		}
		if err != nil {
			os.Remove(tmp)
		}
		return err
	})
}

// updateDependent replaces a file that shares the data of a previously kept
// file, so that it shares the data of the newly kept file instead.
func (f *scanner) updateDependent(verb verb, d dependent, kept *fileRecord) bool {
	if err := d.checkUnchanged(); err != nil {
		fmt.Printf("%s: not updated, %s\n", d.RelPath, err)
		f.totals.Errors.Add(d.fileRecord)
		return false
	}
	return f.replaceFile(verb, d.fileRecord, kept)
}

// copyFunc is a variable so that tests can simulate an incomplete copy.
var copyFunc = copyFile

// checkSameSize returns an error if dst, a new copy of src, is incomplete.
func checkSameSize(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	dstInfo, err := os.Stat(dst)
	if err != nil {
		return err
	}
	if srcInfo.Size() != dstInfo.Size() {
		return fmt.Errorf("not replaced, copy of %s has %d of %d bytes", src, dstInfo.Size(), srcInfo.Size())
	}
	return nil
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

func (f *scanner) Exit(code int) {
	f.Mutex.Destructive.Lock()
	os.Exit(code)
}

type totals struct {
	Started time.Time

	Files  total
	Unique total
	Dupes  total
	Cloned total
	Links  total

	Processed total
	Skipped   total
	Errors    total

	// Hidden entries skipped during traversal; count only, never sized
	Hidden total
}

type total struct {
	count uint64
	size  uint64
}

func (t *totals) PrettyFormat(v verb) string {
	lines := []string{
		fmt.Sprintf("%s elapsed", t.End()),
	}

	for _, x := range []struct {
		total
		suffix string
	}{
		{t.Files, "scanned"},
		{t.Unique, "unique"},
		{t.Links, "as hardlinks"},
		{t.Cloned, "as clones"},
		{t.Dupes, "duplicated"},
		{},
		{t.Processed, fmt.Sprintf("%s successfully", v.PastTense())},
		{t.Skipped, "skipped"},
		{t.Errors, "had errors"},
	} {
		if x.count != 0 {
			lines = append(lines, fmt.Sprintf("%s %s", x.String(), x.suffix))
		} else if x.suffix == "" {
			lines = append(lines, "")
		}
	}
	if hidden, _ := t.Hidden.Get(); hidden != 0 {
		lines = append(lines, fmt.Sprintf("%s hidden entries skipped (use --include-hidden)", t.Hidden.CountString()))
	}
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	return strings.Join(lines, "\n")
}

func (t *total) String() string {
	count, size := t.Get()
	return fmt.Sprintf("%d files (%s)", count, humanize.IBytes(size))
}

// CountString formats the count only, for totals that never track size
func (t *total) CountString() string {
	count, _ := t.Get()
	return fmt.Sprintf("%d", count)
}

func (t *totals) Start() {
	t.Started = time.Now()
}

func (t *totals) End() time.Duration {
	return time.Since(t.Started)
}

func (t *total) Add(r *fileRecord) {
	atomic.AddUint64(&t.count, 1)
	if r != nil && r.Size() > 0 {
		atomic.AddUint64(&t.size, uint64(r.Size()))
	}
}

func (t *total) Remove(r *fileRecord) {
	atomic.AddUint64(&t.count, uSubtract(1))
	if r != nil && r.Size() > 0 {
		atomic.AddUint64(&t.size, uSubtract(uint64(r.Size())))
	}
}

func uSubtract(positive uint64) (negative uint64) {
	return ^(positive - 1)
}

func (t *total) Get() (count, size uint64) {
	return atomic.LoadUint64(&t.count), atomic.LoadUint64(&t.size)
}
