// Package appbox starts one program in a Windows AppContainer and a job of its
// own (ADR 0075, §6 and §7): what Landlock, seccomp and the parent-death signal
// do under Linux.
//
// Windows gives such a program no file, no other process and no network, unless
// an access list names its container or a capability it holds. Two names are
// used: the container's, shared by programs of one kind, and a key, held by the
// one program that works in a given folder.
package appbox
