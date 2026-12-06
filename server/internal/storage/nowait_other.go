//go:build !unix

package storage

// openNoWait: no pipes to wait on through a path here.
const openNoWait = 0
