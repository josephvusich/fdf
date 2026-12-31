package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/josephvusich/go-getopt"
	"github.com/josephvusich/go-matchers"
	"github.com/josephvusich/go-matchers/glob"
)

const fileBufferSize = 0x100000 // 1MB

type verb int

const (
	VerbNone verb = iota
	VerbClone
	VerbSplitLinks
	VerbMakeLinks
	VerbDelete
)

const (
	TimestampIgnore = "ignore"
	TimestampNewer  = "prefer-newer"
	TimestampOlder  = "prefer-older"
)

var (
	validTimestampFlags = map[string]struct{}{
		TimestampIgnore: {},
		TimestampNewer:  {},
		TimestampOlder:  {},
	}
)

func (v verb) PastTense() string {
	switch v {
	case VerbNone:
		return "skipped"
	case VerbClone:
		return "cloned"
	case VerbSplitLinks:
		return "copied"
	case VerbMakeLinks:
		return "hardlinked"
	case VerbDelete:
		return "deleted"
	}
	return fmt.Sprintf("unknown verb value %d", v)
}

type options struct {
	clone       bool
	splitLinks  bool
	makeLinks   bool
	deleteDupes bool

	MatchMode matchFlag

	// Whether --match includes "content", explicitly or by default. MatchMode is
	// not sufficient to determine this, as matchHardlink implies matchContent.
	matchesContent bool

	Comparers []comparer
	Protect   matchers.RuleSet
	Exclude   matchers.RuleSet
	MustKeep  matchers.RuleSet

	TimestampBehavior string

	Recursive     bool
	IncludeHidden bool

	// --*-dir arguments in flag order, captured during ParseArgs
	dirFlagArgs []dirFlagArg

	minSize    int64
	SkipHeader int64
	SkipFooter int64

	IgnoreExistingLinks bool
	CopyUnlinked        bool
	Quiet               bool
	Verbose             bool
	DryRun              bool

	JsonReport string
}

func keysToStringList(m map[string]struct{}) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, ", ")
}

// errNothingToCompare is returned for files that are skipped in full. Were they
// opened, all such files would compare as empty and therefore equal.
var errNothingToCompare = errors.New("file is not larger than the skipped header and footer")

// OpenFile returns a reader that follows options.SkipHeader and options.SkipFooter
func (o *options) OpenFile(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	if o.SkipHeader <= 0 && o.SkipFooter == 0 {
		return f, nil
	}

	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}

	if st.Size()-o.SkipHeader <= o.SkipFooter {
		f.Close()
		return nil, errNothingToCompare
	}

	if o.SkipHeader > 0 {
		if _, err = f.Seek(o.SkipHeader, io.SeekStart); err != nil {
			f.Close()
			return nil, err
		}
	}

	if o.SkipFooter == 0 {
		return f, nil
	}

	return newLimitReadCloser(f, st.Size()-o.SkipHeader-o.SkipFooter), nil
}

type limitReadCloser struct {
	io.Reader
	io.Closer
}

func newLimitReadCloser(f *os.File, n int64) *limitReadCloser {
	return &limitReadCloser{
		Reader: bufio.NewReaderSize(io.LimitReader(f, n), fileBufferSize),
		Closer: f,
	}
}

var matchFunc = regexp.MustCompile(`^([a-z]+)(?:\[([^\]]+)])?$`)

func (o *options) parseRange(rangePattern string, cmpFlag matchFlag, cmpFunc func(r *fileRecord) string) error {
	// non-indexed fields must use range matchers
	if cmpFlag == matchNothing && rangePattern == "" {
		rangePattern = ":"
	}

	if rangePattern != "" {
		cmp, err := newComparer(rangePattern, cmpFunc)
		if err != nil {
			return err
		}
		o.Comparers = append(o.Comparers, cmp)
	} else {
		o.MatchMode |= cmpFlag
	}
	return nil
}

// TODO add mod time
// does not modify options on error
func (o *options) parseMatchSpec(matchSpec string, v verb) (err error) {
	o.MatchMode = matchNothing
	o.matchesContent = false
	if matchSpec == "" {
		matchSpec = "content"
	}
	modes := strings.Split(strings.ToLower(matchSpec), "+")
	for _, m := range modes {
		r := matchFunc.FindStringSubmatch(m)
		if r == nil {
			return fmt.Errorf("invalid field: %s", m)
		}

		switch r[1] {
		case "content":
			o.MatchMode |= matchContent
			o.matchesContent = true
		case "name":
			if err := o.parseRange(r[2], matchName, func(r *fileRecord) string { return r.FoldedName }); err != nil {
				return err
			}
		case "parent":
			if err := o.parseRange(r[2], matchParent, func(r *fileRecord) string { return r.FoldedParent }); err != nil {
				return err
			}
		case "relpath":
			o.MatchMode |= matchPathSuffix
		case "path":
			if err := o.parseRange(r[2], matchNothing, func(r *fileRecord) string { return filepath.Dir(r.FilePath) }); err != nil {
				return err
			}
			// rely on path suffix match to narrow down possible matches pre-comparer
			o.MatchMode |= matchPathSuffix
		case "copyname":
			o.MatchMode |= matchCopyName
		case "namesuffix":
			o.MatchMode |= matchNameSuffix
		case "nameprefix":
			o.MatchMode |= matchNamePrefix
		case "size":
			o.MatchMode |= matchSize
		default:
			return fmt.Errorf("unknown matcher: %s", m)
		}
	}
	if o.MatchMode&matchCopyName != 0 || o.MatchMode&matchNameSuffix != 0 {
		if o.MatchMode&matchCopyName != 0 && o.MatchMode&matchNameSuffix != 0 {
			return errors.New("cannot specify both copyname and namesuffix for --match")
		}
		if o.MatchMode&matchName != 0 {
			return errors.New("cannot specify both name and copyname/namesuffix for --match")
		}
		if o.MatchMode&matchSize == 0 {
			return errors.New("--match copyname/namesuffix also require either size or content")
		}
	}
	if o.MatchMode == matchNothing {
		return errors.New("must specify at least one non-partial matcher")
	}
	if v == VerbSplitLinks && !o.CopyUnlinked {
		o.MatchMode |= matchHardlink
	}

	return nil
}

func (o *options) Verb() verb {
	switch true {
	case o.makeLinks:
		return VerbMakeLinks
	case o.clone:
		return VerbClone
	case o.splitLinks:
		return VerbSplitLinks
	case o.deleteDupes:
		return VerbDelete
	}
	return VerbNone
}

// MinSize returns the smallest file size to scan. Files must be larger than the
// skipped header and footer, otherwise there is nothing left to compare.
func (o *options) MinSize() int64 {
	if skipped := o.SkipHeader + o.SkipFooter; skipped > 0 && skipped+1 > o.minSize {
		return skipped + 1
	}
	return o.minSize
}

func (o *options) ParseArgs(args []string) (dirs []string) {
	fs := getopt.NewFlagSet(args[0], flag.ContinueOnError)
	printUsage := func() {
		fmt.Fprint(os.Stderr,
			"usage: fdf [--clone | --copy | --delete | --link] [-hqrtv]\n"+
				"        [-m FIELDS] [-z BYTES] [-n LENGTH]\n"+
				"        [--protect PATTERN] [--unprotect PATTERN] [directory ...]\n\n"+
				"       If no directories are given, the scan list is auto-filled from any\n"+
				"       *-dir options other than --exclude-dir, else the current directory\n"+
				"       is scanned. Every *-dir option must overlap a scanned directory, and\n"+
				"       must reach it by the same path.\n\n")
		fs.PrintDefaults()
	}
	fs.Usage = func() {}
	badOptions := false

	o.Protect.DefaultInclude = false
	protect, unprotect := o.Protect.FlagValues(globMatcher)
	protectDir, unprotectDir := o.Protect.FlagValues(globMatcherFromDir)

	o.Exclude.DefaultInclude = false
	exclude, include := o.Exclude.FlagValues(globMatcher)
	excludeDir, includeDir := o.Exclude.FlagValues(globMatcherFromDir)

	o.MustKeep.DefaultInclude = true
	mustKeep, mustNotKeep := o.MustKeep.FlagValues(globMatcher)
	mustKeepDir, mustNotKeepDir := o.MustKeep.FlagValues(globMatcherFromDir)

	recordDir := func(v flag.Value, name string, seedScan bool) flag.Value {
		return &dirFlagRecorder{inner: v, flagName: name, seedScan: seedScan, dest: &o.dirFlagArgs}
	}

	fs.BoolVar(&o.clone, "clone", false, "(verb) create copy-on-write clones instead of hardlinks (not supported on all filesystems)")
	fs.BoolVar(&o.splitLinks, "copy", false, "(verb) split existing hardlinks via copy\nmutually exclusive with --ignore-hardlinks")
	fs.BoolVar(&o.Recursive, "recursive", false, "traverse subdirectories")
	fs.BoolVar(&o.IncludeHidden, "include-hidden", false, "scan files and directories whose names begin with '.'\n"+
		"never includes OS metadata such as .DS_Store\n"+
		"directories named on the command line are always scanned")
	fs.BoolVar(&o.makeLinks, "link", false, "(verb) hardlink duplicate files")
	fs.BoolVar(&o.deleteDupes, "delete", false, "(verb) delete duplicate files")
	fs.BoolVar(&o.DryRun, "dry-run", false, "don't actually do anything, just show what would be done")
	fs.BoolVar(&o.IgnoreExistingLinks, "ignore-hardlinks", false, "ignore existing hardlinks\nmutually exclusive with --copy")
	fs.BoolVar(&o.CopyUnlinked, "copy-unlinked", false, "always copy over matching files even if not hardlinked")
	fs.BoolVar(&o.Quiet, "quiet", false, "don't display current filename during scanning")
	fs.BoolVar(&o.Verbose, "verbose", false, "display additional details regarding protected paths")
	helpFlag := fs.Bool("help", false, "show this help screen and exit")
	fs.Int64Var(&o.minSize, "minimum-size", 1, "skip files smaller than `BYTES`, must be greater than the sum of --skip-header and --skip-footer")
	fs.Int64Var(&o.SkipHeader, "skip-header", 0, "skip `LENGTH` bytes at the beginning of each file when comparing")
	fs.Int64Var(&o.SkipFooter, "skip-footer", 0, "skip `LENGTH` bytes at the end of each file when comparing")
	fs.Var(exclude, "exclude", "exclude files matching `GLOB` from scanning")
	fs.Var(recordDir(excludeDir, "exclude-dir", false), "exclude-dir", "exclude `DIR` from scanning, throws error if DIR does not exist\nnever adds DIR to the scan list")
	fs.Var(include, "include", "include `GLOB`, opposite of --exclude")
	fs.Var(recordDir(includeDir, "include-dir", true), "include-dir", "include `DIR`, throws error if DIR does not exist")
	fs.Var(protect, "protect", "prevent files matching glob `PATTERN` from being modified or deleted\n"+
		"may appear more than once to support multiple patterns\n"+
		"rules are applied in the order specified")
	fs.Var(protect, "preserve", "(deprecated) alias for --protect `PATTERN`")
	fs.Var(recordDir(protectDir, "protect-dir", true), "protect-dir", "similar to --protect 'DIR/**/*', but throws error if `DIR` does not exist")
	fs.Var(unprotect, "unprotect", "remove files added by --protect\nmay appear more than once\nrules are applied in the order specified")
	fs.Var(recordDir(unprotectDir, "unprotect-dir", true), "unprotect-dir", "similar to --unprotect 'DIR/**/*', but throws error if `DIR` does not exist")
	fs.Var(mustKeep, "if-kept", "only remove files if the 'kept' file matches the provided `GLOB`\nother matches are not reported")
	fs.Var(mustNotKeep, "if-not-kept", "only remove files if the 'kept' file does NOT match the provided `GLOB`\nother matches are not reported")
	fs.Var(recordDir(mustKeepDir, "if-kept-dir", true), "if-kept-dir", "only remove files if the 'kept' file is a descendant of `DIR`\nother matches are not reported")
	fs.Var(recordDir(mustNotKeepDir, "if-not-kept-dir", true), "if-not-kept-dir", "only remove files if the 'kept' file is NOT a descendant of `DIR`\nother matches are not reported")
	fs.StringVar(&o.TimestampBehavior, "timestamps", TimestampOlder, "`MODE` must be one of "+keysToStringList(validTimestampFlags))
	matchSpec := fs.String("match", "", "Evaluate `FIELDS` to determine file equality, where valid fields are:\n"+
		"  name (case insensitive)\n"+
		"    range notation supported: name[offset:len,offset:len,...]\n"+
		"      name[0:-1] whole string\n"+
		"      name[0:-2] all except last character\n"+
		"      name[1:2]  second and third characters\n"+
		"      name[-1:1] last character\n"+
		"      name[-3:3] last 3 characters\n"+
		"  copyname (case insensitive)\n"+
		"    'foo.bar' == 'foo (1).bar' == 'Copy of foo.bar', also requires +size or +content\n"+
		"  namesuffix (case insensitive)\n"+
		"    one filename must end with the other, e.g.: 'foo-1.bar' and '1.bar'\n"+
		"  nameprefix (case insensitive)\n"+
		"    one filename must begin with the other, e.g., 'foo-1.bar' and 'foo.bar'\n"+
		"  parent (case insensitive name of immediate parent directory)\n"+
		"    range notation supported: see 'name' for examples\n"+
		"  path\n"+
		"    match parent directory path\n"+
		"  relpath\n"+
		"    match parent directory path relative to input dir(s)\n"+
		"  size\n"+
		"  content (default, also implies size)\n"+
		"specify multiple fields using '+', e.g.: name+content")
	allowNoContent := fs.Bool("ignore-content", false, "allow --match without 'content'")
	fs.StringVar(&o.JsonReport, "json-report", "", "on completion, dump JSON match data to `FILE`")

	fs.Alias("a", "clone")
	fs.Alias("c", "copy")
	fs.Alias("r", "recursive")
	fs.Alias("l", "link")
	fs.Alias("d", "delete")
	fs.Alias("q", "quiet")
	fs.Alias("v", "verbose")
	fs.Alias("t", "dry-run")
	fs.Alias("h", "ignore-hardlinks")
	fs.Alias("z", "minimum-size")
	fs.Alias("m", "match")
	fs.Alias("n", "skip-header")
	fs.Alias("p", "protect")

	if err := fs.Parse(args[1:]); err != nil {
		os.Exit(1)
	}

	var err error
	if o.Quiet && o.Verbose {
		fmt.Println("Invalid flag combination: --quiet and --verbose are mutually exclusive")
		badOptions = true
	}

	if o.CopyUnlinked && !o.splitLinks {
		fmt.Println("--copy-unlinked is only valid with --copy")
		badOptions = true
	}

	if o.SkipHeader < 0 || o.SkipFooter < 0 {
		fmt.Println("--skip-header and --skip-footer must not be negative")
		badOptions = true
	}

	if _, ok := validTimestampFlags[o.TimestampBehavior]; !ok {
		fmt.Println("--timestamps must be one of:", keysToStringList(validTimestampFlags))
		badOptions = true
	}

	if err = o.parseMatchSpec(*matchSpec, o.Verb()); err != nil {
		fmt.Println("Invalid --match parameter:", err)
		badOptions = true
	}

	if o.MatchMode&matchContent != matchContent && !*allowNoContent && (o.Verb() != VerbNone && !o.DryRun) {
		fmt.Println("Must specify --ignore-content to use --match without 'content'")
		badOptions = true
	} else if o.matchesContent && *allowNoContent {
		if *matchSpec == "" {
			fmt.Println("--ignore-content requires --match without 'content'")
		} else {
			fmt.Println("--ignore-content specified, but --match contains 'content'")
		}
		badOptions = true
	} else if o.DryRun && *allowNoContent {
		fmt.Println("--ignore-content is mutually exclusive with --dry-run")
		badOptions = true
	} else if o.Verb() == VerbNone && *allowNoContent {
		fmt.Println("--ignore-content specified without a verb")
		badOptions = true
	}

	if o.Verb() == VerbSplitLinks && o.IgnoreExistingLinks {
		fmt.Println("Invalid flag combination: --copy and --ignore-hardlinks are mutually exclusive")
		badOptions = true
	}

	if wd, wdErr := os.Getwd(); wdErr != nil {
		fmt.Println("unable to resolve working directory:", wdErr)
		badOptions = true
	} else if dirs, err = resolveScanDirs(fs.Args(), o.dirFlagArgs, wd, o.Recursive); err != nil {
		fmt.Println(err)
		badOptions = true
	}

	if *helpFlag {
		printUsage()
		os.Exit(0)
	}

	if badOptions {
		os.Exit(1)
	}

	return dirs
}

func globMatcher(pattern string) (matchers.Matcher, error) {
	abs, err := filepath.Abs(pattern)
	if err != nil {
		return nil, fmt.Errorf("unable to resolve \"%s\": %w", pattern, err)
	}
	return glob.NewMatcher(abs)
}

func globMatcherFromDir(dir string) (matchers.Matcher, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("unable to resolve \"%s\": %w", dir, err)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("unable to resolve \"%s\": %w", dir, err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", dir)
	}
	return glob.NewMatcher(dirPattern(abs))
}

// dirPattern returns the glob for all files inside dir, which must be absolute
func dirPattern(dir string) string {
	return filepath.Join(dir, "**", "*")
}

// dirFlagArg records a single --*-dir flag occurrence, in flag order.
type dirFlagArg struct {
	flagName string // long flag name without dashes, e.g. "protect-dir"
	value    string // directory as typed by the user
	seedScan bool   // every -dir flag except exclude-dir seeds the scan list
}

// dirFlagRecorder wraps the flag.Value returned by RuleSet.FlagValues for
// the --*-dir flags, recording each raw argument so ParseArgs can auto-fill
// and validate scan roots. Set only records values the inner matcher accepts,
// so every recorded value is an existing directory.
type dirFlagRecorder struct {
	inner    flag.Value
	flagName string
	seedScan bool
	dest     *[]dirFlagArg
}

func (d *dirFlagRecorder) Set(value string) error {
	if err := d.inner.Set(value); err != nil {
		return err
	}
	*d.dest = append(*d.dest, dirFlagArg{flagName: d.flagName, value: value, seedScan: d.seedScan})
	return nil
}

// String must tolerate a zero-value receiver: flag.PrintDefaults probes a
// reflect-created zero value of each flag's type to detect default values.
func (d *dirFlagRecorder) String() string {
	if d == nil || d.inner == nil {
		return ""
	}
	return d.inner.String()
}

// isPathAncestor reports whether descendant is strictly inside ancestor.
// Both must be absolute, cleaned paths. Purely lexical: no symlink
// resolution, no case folding (consistent with globMatcherFromDir).
func isPathAncestor(ancestor, descendant string) bool {
	if len(descendant) <= len(ancestor) || !strings.HasPrefix(descendant, ancestor) {
		return false
	}
	if strings.HasSuffix(ancestor, string(filepath.Separator)) {
		return true // filesystem root: "/" on Unix, `C:\` on Windows
	}
	return descendant[len(ancestor)] == filepath.Separator
}

// resolveScanDirs determines the effective scan roots and validates that
// every --*-dir flag value overlaps (equals, contains, or is contained by)
// at least one of them, and matches the paths of the files it contains.
//
// If positionals is non-empty it is returned verbatim (no auto-fill).
// Otherwise the list is auto-filled from the seeding -dir flags in flag
// order, deduplicated by absolute path (first as-typed form wins); when
// recursive, auto-filled roots nested inside another auto-filled root are
// dropped to avoid walking them twice. If nothing seeds the list, nil is
// returned and validation runs against wd (scanner.Scan's default).
func resolveScanDirs(positionals []string, dirFlags []dirFlagArg, wd string, recursive bool) ([]string, error) {
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(wd, p)
	}

	dirs := positionals
	if len(dirs) == 0 {
		seen := map[string]struct{}{}
		var seeded, seededAbs []string
		for _, d := range dirFlags {
			if !d.seedScan {
				continue
			}
			a := abs(d.value)
			if _, dup := seen[a]; dup {
				continue
			}
			seen[a] = struct{}{}
			seeded = append(seeded, d.value)
			seededAbs = append(seededAbs, a)
		}
		if recursive {
			var keep []string
			for i := range seededAbs {
				nested := false
				for j := range seededAbs {
					if i != j && isPathAncestor(seededAbs[j], seededAbs[i]) {
						nested = true
						break
					}
				}
				if !nested {
					keep = append(keep, seeded[i])
				}
			}
			seeded = keep
		}
		dirs = seeded
	}

	roots := make([]string, 0, len(dirs))
	for _, d := range dirs {
		roots = append(roots, abs(d))
	}
	display := dirs
	if len(roots) == 0 {
		roots = []string{filepath.Clean(wd)}
		display = []string{wd}
	}

	var errs []error
	for _, d := range dirFlags {
		a := abs(d.value)
		overlaps := false
		for _, r := range roots {
			if r == a || isPathAncestor(r, a) || isPathAncestor(a, r) {
				overlaps = true
				break
			}
		}
		if !overlaps {
			errs = append(errs, fmt.Errorf("--%s \"%s\" does not overlap any scanned directory (scanned: %s)",
				d.flagName, d.value, strings.Join(display, ", ")))
			continue
		}
		for i, r := range roots {
			if err := checkDirFlag(d, a, r, display[i], recursive); err != nil {
				errs = append(errs, err)
				break
			}
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return dirs, nil
}

// checkDirFlag returns an error if files that are inside both dir and root are
// scanned by a path that the flag does not match, e.g., --protect-dir
// "link/photos" when "photos" is scanned and link is a symlink. Were this
// permitted, the flag would have no effect on those files.
func checkDirFlag(d dirFlagArg, dir, root, rootDisplay string, recursive bool) error {
	scanned, tail := scannedPath(dir, root, recursive)
	if scanned == "" {
		return nil
	}

	m, err := glob.NewMatcher(dirPattern(dir))
	if err != nil {
		return err
	}
	if m.Match(scanned) {
		return nil
	}
	if isPathAncestor(dir, scanned) {
		return fmt.Errorf("--%s \"%s\" is not supported, since its name contains pattern characters", d.flagName, d.value)
	}
	return fmt.Errorf("--%s \"%s\" has no effect on files scanned as \"%s\"; use the scanned path instead",
		d.flagName, d.value, filepath.Join(rootDisplay, tail))
}

// scannedPath returns the path by which a file inside both dir and root would
// be scanned, along with the part of its directory below root. The path is
// empty if they have no files in common.
func scannedPath(dir, root string, recursive bool) (path, tail string) {
	// Symlinks are not followed, including when listed as a root
	st, err := os.Lstat(root)
	if err != nil || st.Mode()&os.ModeSymlink != 0 {
		return "", ""
	}
	dirAncestors, rootAncestors := pathAncestors(dir), pathAncestors(root)
	if len(dirAncestors) == 0 || len(rootAncestors) == 0 {
		return "", ""
	}

	const anyFile = "f"
	for depth, a := range dirAncestors {
		if depth > 0 && !recursive {
			break
		}
		if os.SameFile(rootAncestors[0].info, a.info) {
			return filepath.Join(root, a.tail, anyFile), a.tail
		}
	}
	for _, a := range rootAncestors {
		if os.SameFile(dirAncestors[0].info, a.info) {
			if st.IsDir() {
				return filepath.Join(root, anyFile), ""
			}
			return root, ""
		}
	}
	return "", ""
}

func (o *options) globPattern() string {
	if o.Recursive {
		return "./**/*"
	}
	return "./*"
}
