package winapp

import "testing"

func TestShareRoot(t *testing.T) {
	for in, want := range map[string]string{
		`\\nas\films`: `\\nas\films`, `\\nas\films\`: `\\nas\films`, `\\nas\mes films\À voir`: `\\nas\mes films`, `//192.168.1.5/video/x`: `\\192.168.1.5\video`,
		`Z:\films`: "", `\\nas`: "", `\\nas\`: "", `\films`: "", `films`: "", ``: "", `\\?\C:\x`: "", `\\.\pipe\x`: "", `\\nas\a:b`: "",
	} {
		if got, err := ShareRoot(in); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
}
