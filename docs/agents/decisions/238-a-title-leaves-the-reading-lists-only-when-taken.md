# 238. A title leaves the reading lists only when taken off a list the app still reads, never through a settings change

**Location:** `internal/daemon/books_check.go` — `leftBookTitles`, `leftAStillReadList`.
Tests: `TestLeftBookTitles_SettingsChangeIsNoDeparture`, `TestLeftBookTitles`,
`TestLeftBookTitles_DeleteSparesHandPicks`.

Amends [#232](232-a-book-titles-missing-volumes-are-picked-by-the.md) (`book_left_list`).

**What it looks like:** a title that was on the reading lists at the last book check and is on
none now is not always "a title that left". `leftBookTitles` also asks where it was: on a list the
app still reads the same way, an account still in `anilist_usernames` or `mal_usernames`, in a
status still in `book_statuses`. When every list it was on is one the settings stopped reading, it
is let go as under `keep`, whatever `book_left_list` says.

**Why it's right:** found in the 2026-12-07 review (U7). The book check compares the titles of two
checks. Between them, the user can change what the app reads:
- take `PLANNING` out of `book_statuses` (or empty it, to follow only the titles added by hand);
- remove a username.

Every title of those lists then drops out of the next check. With `book_left_list: delete` and
`auto_delete_downloads` on, the comparison alone would delete all their downloaded volumes, and
`follow` would mark them all as added by hand: the opposite of what a user narrowing the lists
wants. Neither change takes a title off a list. The user's list is unchanged; the app stopped
reading it.

A title the user really took off (moved to a status not followed, removed from the list) was on a
list that is still read, in a status still followed: that is the departure `book_left_list` acts on.
A title on two lists counts as leaving when it was on at least one still-read list and is on none
now.

This is the safe side for the user's files. A settings change, at worst, stops following a title
and leaves its files, as `keep` does, and the user can still delete them by hand.

**Don't "fix" by:**

- **Acting on every title missing from this check** "because the lists are the truth": a settings
  change would delete or adopt whole lists.
- **Comparing against the statuses and usernames of the last check** instead of the current
  settings. A title's own source (account and status) already says which list it was on. The
  question is whether that list is still read now.
- **Treating a username whose case changed as the same account.** The account keys are the
  usernames as typed: a renamed entry reads as a list no longer read, the safe side.
