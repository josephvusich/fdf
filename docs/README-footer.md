
## Hidden Files

Files and directories whose names begin with `.` are skipped during traversal unless `--include-hidden` is given. Directories named on the command line are always scanned, even if hidden. OS metadata such as `.DS_Store` and `.Trashes` is never scanned unless named explicitly. A summary of skipped hidden entries is printed with the totals at the end of each run.

## Checking What Would Be Left in a Folder

If the files in `foo` also exist in `fizz`, `foo` can be cleaned up in two steps. First, use `--dry-run` to determine what `--delete` would leave behind:

```
fdf -r --delete --dry-run --if-kept-dir fizz --protect-dir fizz --json-report report.json foo fizz &&
  jq -r '.unmatched[] | select(startswith("'"$PWD"'/foo/"))' report.json
```

This lists the files in `foo` that do not have a copy in `fizz`. If nothing is listed, all of the files that were compared would be deleted. `--if-kept-dir` only permits a file to be deleted if a copy remains in `fizz`, and `--protect-dir` prevents duplicates within `fizz` from being deleted as well.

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

## Copy-on-write Cloning

The `--clone` flag enables copy-on-write clones on compatible filesystems. Common filesystems with support include APFS, ReFS, and Btrfs. See [Comparison of file systems](https://en.wikipedia.org/wiki/Comparison_of_file_systems) on Wikipedia for more. Note that `--copy` may also create clones when using Mac OS X with an APFS filesystem.

## License

Licensed under the [Apache 2.0 license](LICENSE).

* [clonefile_windows.go](clonefile_windows.go) is adapted from [git-lfs](https://github.com/git-lfs/git-lfs/blob/285eebdddf3a47e83d3cc457397b2bcc798cf935/tools/util_windows.go), licensed under the [MIT license](LICENSE-git-lfs.md).
* [path_windows.go](path_windows.go) is adapted from the [Go standard library](https://github.com/golang/go/blob/b86e76681366447798c94abb959bb60875bcc856/src/os/path_windows.go), licensed under a [BSD-style license](LICENSE-golang).
