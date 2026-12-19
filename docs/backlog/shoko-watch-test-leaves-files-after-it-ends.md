Found on 2026-12-19 while running the full Go suite with a live book-scan dry run loading the
machine. Not started. Delete this file when it is fixed or dropped.

## Symptom

`TestShokoWatchFollowsShoko6Events` (`src/internal/daemon/shoko_watch_test.go:172`) failed once:

```
testing.go:1619: TempDir RemoveAll cleanup: unlinkat /tmp/TestShokoWatchFollowsShoko6Events…/001: directory not empty
```

It passed 20 times in a row right after, and in the race run.

## Cause

Something the test starts (the Shoko watch's event handling, or a save it triggers) still writes
into the test's temp folder after the test returned, so `t.TempDir`'s cleanup finds a new file.
Under load the late write lands after the cleanup began. testing.md's "Never Let Background Work
Outlive Its Test" is the rule it breaks.

## What to check

Which goroutine writes there after the test ends (the watch loop, a debounced save, the store), and
whether the test waits for it to stop (cancel its context and wait) before returning.
