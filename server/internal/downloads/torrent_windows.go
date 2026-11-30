package downloads

import "os"

// noFollow: modules do not run on Windows.
const noFollow = 0

// singleName: modules do not run on Windows.
func singleName(os.FileInfo) bool { return true }
