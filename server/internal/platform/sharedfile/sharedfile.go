// Package sharedfile reads and replaces files another process replaces as
// they are read: the playlists and segments of a conversion, which FFmpeg
// writes beside and renames over the old ones while players fetch them.
//
// On Linux, a rename over an open file is atomic and nothing else is
// needed: these are os.Open, os.ReadFile, os.Stat and os.Rename. On Windows
// they are not. A file opened without FILE_SHARE_DELETE (as os.Open does)
// cannot be replaced, and a file being replaced cannot be opened for a
// moment: on the tower, a playlist replaced every millisecond and read by
// four goroutines, 87 % of the renames and 1 439 of 80 145 opens failed in
// 10 s, and a player's fetch came back 404, twice in 20 minutes of eight
// viewers (engine/ffmpeg/README.md, « Windows : la GTX 1080 face à la RTX
// 3050 », 2026-12-06). Here files are opened sharing delete, an open or a
// stat refused while a file is being replaced is tried again for up to
// 100 ms, and a rename replaces with POSIX semantics where the system has
// them (NTFS, Windows 10 1809 and later): 0 failures either side.
package sharedfile
