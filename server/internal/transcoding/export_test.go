package transcoding

// SetMemAvailable replaces the system's available memory, for tests.
func SetMemAvailable(f func() int64) (restore func()) {
	saved := memAvailable
	memAvailable = f
	return func() { memAvailable = saved }
}
