package errorreport

import (
	"strings"
	"testing"
)

// A line of the log loses everything that could name its owner: titles,
// paths, addresses, ids, secrets, host names, and free text under any key.
func TestALogLineKeepsOnlyWhatIsAllowed(t *testing.T) {
	line := `{"time":"2026-12-11T13:35:35.586211062+01:00","level":"ERROR","msg":"conversion failed",` +
		`"source":{"function":"playback.(*Service).runError","file":"playback/session.go","line":559},` +
		`"component":"playback","correlation_id":"01a2651a-0317","account_id":"acc","session_id":"s","job_id":"j",` +
		`"route.itemId":"x","item":"Interstellar","title":"Le Fabuleux Destin","library":"Films de Val",` +
		`"path":"/srv/films/Interstellar.mkv","remote_addr":"192.168.1.77:5000","host":"maison.example",` +
		`"token":"pfw1_secret","api_key":"k","email_to":"val@example.com","note":"a free text with spaces",` +
		`"chain":"vaapi:/dev/dri/renderD128","encoder":"h264_nvenc","load":0.99,"hybrid":false,"tries":3,` +
		`"error":"open \"/srv/films/Interstellar.mkv\": permission denied from 192.168.1.77",` +
		`"error_types":"*fs.PathError > syscall.Errno","error_class":"EACCES",` +
		`"error_detail":{"engine":"ffmpeg","command":"ffmpeg -i /srv/films/x.mkv -c:v h264_vaapi /var/cache/out.m3u8","stderr":"[h264 @ 0x55d] bad\n/srv/films/x.mkv: Invalid data","exit_code":187}}`
	got, ok := ReduceLogLine([]byte(line))
	if !ok {
		t.Fatal("not read as a log line")
	}
	for _, leak := range []string{"Interstellar", "Fabuleux", "Films de Val", "/srv", "192.168", "maison", "pfw1", "secret", "val@",
		"01a2651a", "acc", `"s"`, "free text", "renderD128", "itemId", "0x55d"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q left in %s", leak, got)
		}
	}
	for _, kept := range []string{`{"time":"2026-12-11T12:35:35Z","level":"ERROR","msg":"conversion failed","component":"playback",` +
		`"source":"playback.(*Service).runError (playback/session.go:559)"`,
		`"encoder":"h264_nvenc"`, `"load":0.99`, `"hybrid":false`, `"tries":3`, `"error_class":"EACCES"`,
		`"error_types":"*fs.PathError > syscall.Errno"`, `"error":"open <quoted>: permission denied from <ip>"`,
		`"error_detail.exit_code":187`, `"error_detail.engine":"ffmpeg"`, `<input>`, `h264_vaapi`, `line(s) left out`} {
		if !strings.Contains(got, kept) {
			t.Errorf("%s missing from %s", kept, got)
		}
	}
	if _, ok := ReduceLogLine([]byte("not json")); ok {
		t.Error("a line that is not a record was kept")
	}
}
