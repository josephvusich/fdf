# File Duplicate Finder (fdf)

![build status](https://github.com/josephvusich/fdf/actions/workflows/go.yml/badge.svg?branch=master)

A cross-platform duplicate file finder supporting deduplication via copy-on-write clones and hard links. Inspired by [Olof Laderkvist's Windows-only fdf utility](http://www.ltr-data.se/opencode.html/).

## Installation

`go install github.com/josephvusich/fdf@latest`

### System Requirements

* Go
* One of the following platforms:

| Platform | Minimum version | Reason |
|---|---|---|
| Linux | 2.6.33+ | File-to-file `sendfile()` support |
| Mac OS X | Sierra 10.12+ | `clonefile()` and APFS support |
| Windows | Windows 10 or Windows Server 2016+ | `FSCTL_DUPLICATE_EXTENTS_TO_FILE` support |

## Usage
```
usage: fdf [--clone | --copy | --delete | --link] [-hqrtv]
        [-m FIELDS] [-z BYTES] [-n LENGTH]
        [--protect PATTERN] [--unprotect PATTERN] [directory ...]

       If no directories are given, the scan list is auto-filled from any
       *-dir options other than --exclude-dir, else the current directory
       is scanned. Every *-dir option must overlap a scanned directory, and
       must reach it by the same path.

  -a, --clone                (verb) create copy-on-write clones instead of hardlinks (not supported on all filesystems)
  -c, --copy                 (verb) split existing hardlinks via copy
                             mutually exclusive with --ignore-hardlinks
      --copy-unlinked        always copy over matching files even if not hardlinked
  -d, --delete               (verb) delete duplicate files
  -t, --dry-run              don't actually do anything, just show what would be done
      --exclude GLOB         exclude files matching GLOB from scanning
      --exclude-dir DIR      exclude DIR from scanning, throws error if DIR does not exist
                             never adds DIR to the scan list
      --help                 show this help screen and exit
      --if-kept GLOB         only remove files if the 'kept' file matches the provided GLOB
                             other matches are not reported
      --if-kept-dir DIR      only remove files if the 'kept' file is a descendant of DIR
                             other matches are not reported
      --if-not-kept GLOB     only remove files if the 'kept' file does NOT match the provided GLOB
                             other matches are not reported
      --if-not-kept-dir DIR  only remove files if the 'kept' file is NOT a descendant of DIR
                             other matches are not reported
      --ignore-content       allow --match without 'content'
  -h, --ignore-hardlinks     ignore existing hardlinks
                             mutually exclusive with --copy
      --include GLOB         include GLOB, opposite of --exclude
      --include-dir DIR      include DIR, throws error if DIR does not exist
      --include-hidden       scan files and directories whose names begin with '.'
                             never includes OS metadata such as .DS_Store
                             directories named on the command line are always scanned
      --json-report FILE     on completion, dump JSON match data to FILE
  -l, --link                 (verb) hardlink duplicate files
  -m, --match FIELDS         Evaluate FIELDS to determine file equality, where valid fields are:
                               name (case insensitive)
                                 range notation supported: name[offset:len,offset:len,...]
                                   name[0:-1] whole string
                                   name[0:-2] all except last character
                                   name[1:2]  second and third characters
                                   name[-1:1] last character
                                   name[-3:3] last 3 characters
                               copyname (case insensitive)
                                 'foo.bar' == 'foo (1).bar' == 'Copy of foo.bar', also requires +size or +content
                               namesuffix (case insensitive)
                                 one filename must end with the other, e.g.: 'foo-1.bar' and '1.bar'
                               nameprefix (case insensitive)
                                 one filename must begin with the other, e.g., 'foo-1.bar' and 'foo.bar'
                               parent (case insensitive name of immediate parent directory)
                                 range notation supported: see 'name' for examples
                               path
                                 match parent directory path
                               relpath
                                 match parent directory path relative to input dir(s)
                               size
                               content (default, also implies size)
                             specify multiple fields using '+', e.g.: name+content
  -z, --minimum-size BYTES   skip files smaller than BYTES, must be greater than the sum of --skip-header and --skip-footer (default 1)
      --preserve PATTERN     (deprecated) alias for --protect PATTERN
  -p, --protect PATTERN      prevent files matching glob PATTERN from being modified or deleted
                             may appear more than once to support multiple patterns
                             rules are applied in the order specified
      --protect-dir DIR      similar to --protect 'DIR/**/*', but throws error if DIR does not exist
  -q, --quiet                don't display current filename during scanning
  -r, --recursive            traverse subdirectories
      --skip-footer LENGTH   skip LENGTH bytes at the end of each file when comparing
  -n, --skip-header LENGTH   skip LENGTH bytes at the beginning of each file when comparing
      --timestamps MODE      MODE must be one of ignore, prefer-newer, prefer-older (default "prefer-older")
      --unprotect value      remove files added by --protect
                             may appear more than once
                             rules are applied in the order specified
      --unprotect-dir DIR    similar to --unprotect 'DIR/**/*', but throws error if DIR does not exist
  -v, --verbose              display additional details regarding protected paths
```

## Hidden Files

Files and directories whose names begin with `.` are skipped during traversal unless `--include-hidden` is given. Directories named on the command line are always scanned, even if hidden. OS metadata such as `.DS_Store` and `.Trashes` is never scanned unless named explicitly. Skipped hidden entries are counted in the summary at the end of each run.

## Summary

Each run ends with a summary of what became of every entry in each directory on the command line. An entry is a file, a symlink, or a directory that was not entered:

```
Dry run, nothing was changed (5ms)
foo: 8 entries
  4 would be deleted (20 B)
  4 would be retained
    1 unmatched (8 B)
    1 empty
    1 hidden (use --include-hidden)
    1 symlink
fizz: 2 entries
  2 would be retained
    2 protected (11 B)
Would free up to 15 B
```

Each entry is counted once, so the lines for a directory add up to its total. The only entries that are not counted are OS metadata such as `.DS_Store`. If there are more than 10 directories, a single total is printed for all of them.

| Line                            | Meaning                                                                       |
|---------------------------------|-------------------------------------------------------------------------------|
| `kept copy`                     | Other files were matched with this file, which remains in place               |
| `unmatched`                     | No match was found                                                            |
| `not hardlinked`                | As above, for `--copy`, which only considers hardlinks                        |
| `protected`                     | Excluded from changes by `--protect`, regardless of whether it has a match    |
| `already hardlinked`            | The file is already a hardlink of its match                                   |
| `same file by another path`     | The file was already counted under a different path                           |
| `duplicate, retained by …`      | The file has a match, but `--protect` or `--if-kept` does not permit a change |
| `empty`, `too small to compare` | The file is smaller than `--minimum-size`                                     |
| `could not be …`                | The operation failed; the error is printed when it occurs                     |
| `not processed`                 | The run ended before the file was processed                                   |

Space is only counted as freed once no hardlinks of a file remain. It is an upper limit, since files may already share data by other means, such as clones or snapshots.

The exit status is 1 if any entry could not be read or changed, if the JSON report could not be written, or if the run ended early. Entries that are skipped by design (e.g., hidden files and symlinks) do not affect it.

## Checking What Would Be Left in a Folder

If the files in `foo` also exist in `fizz`, `foo` can be cleaned up in two steps. First, use `--dry-run` to determine what `--delete` would leave behind:

```
fdf -r --delete --dry-run --if-kept-dir fizz --protect-dir fizz --json-report report.json foo fizz &&
  jq -r '.unmatched[] | select(startswith("'"$PWD"'/foo/"))' report.json
```

This lists the files in `foo` that do not have a copy in `fizz`. The summary shows how many entries would be retained in `foo`, including those that are not part of the report. If nothing is listed, all of the files that were compared would be deleted. `--if-kept-dir` only permits a file to be deleted if a copy remains in `fizz`, and `--protect-dir` prevents duplicates within `fizz` from being deleted as well.

Copies that only exist within `foo` do not match each other, so all of them are listed. Empty files are also listed, unless `-z 0` is specified. Paths in the report are absolute, and `unmatched` includes any files in `fizz` that were not matched, hence the filter.

Second, run it again without `--dry-run`, review what is left, and remove the empty directories:

```
fdf -r --delete --if-kept-dir fizz --protect-dir fizz foo fizz
find foo ! -type d
find foo -depth -type d -exec rmdir {} \;
```

Note that hidden files, symlinks, and the contents of directories that could not be read are not part of the report, so review the output of the first `find` before removing them. Since `rmdir` fails if a directory is not empty, nothing is lost if one is overlooked.

## Safety

A file that is reachable by two paths is not a duplicate of itself. If two directories on the command line reach the same files by different paths (e.g., `photos` and `link/photos`, where `link` is a symlink), `fdf` exits with an error before scanning, since `--protect` rules match on the path. Listing a directory twice, or alongside one of its subdirectories, is permitted. For the same reason, a directory given to `--protect-dir` or any other `*-dir` option must be specified by the path that is scanned: `--protect-dir link/photos .` is an error, whereas `--protect-dir photos .` is not.

Before `--delete` removes a duplicate, the duplicate is renamed to a temporary `.fdf-*` name and the kept file is checked again. If the kept file is no longer available, the duplicate is renamed back and the error is reported.

A file is only deleted or replaced if neither the file nor the one that is kept was modified by another process since it was scanned, as determined by its size and modification time. Otherwise, both are left as they are, and the error is reported.

## Copy-on-write Cloning

The `--clone` flag enables copy-on-write clones on compatible filesystems. Common filesystems with support include APFS, ReFS, and Btrfs. See [Comparison of file systems](https://en.wikipedia.org/wiki/Comparison_of_file_systems) on Wikipedia for more. Note that `--copy` may also create clones when using Mac OS X with an APFS filesystem.

## License

Licensed under the [Apache 2.0 license](LICENSE).

* [clonefile_windows.go](clonefile_windows.go) is adapted from [git-lfs](https://github.com/git-lfs/git-lfs/blob/285eebdddf3a47e83d3cc457397b2bcc798cf935/tools/util_windows.go), licensed under the [MIT license](LICENSE-git-lfs.md).
* [path_windows.go](path_windows.go) is adapted from the [Go standard library](https://github.com/golang/go/blob/b86e76681366447798c94abb959bb60875bcc856/src/os/path_windows.go), licensed under a [BSD-style license](LICENSE-golang).
