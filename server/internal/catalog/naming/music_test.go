package naming

import "testing"

func TestParseTrack(t *testing.T) {
	for _, tc := range []struct {
		rel  string
		want Track
	}{
		{"Massive Attack/Mezzanine (1998)/01 - Angel.flac", Track{Artist: "Massive Attack", Album: "Mezzanine", Year: 1998, Number: 1, Title: "Angel"}},
		{"Pink Floyd/1973 - The Dark Side of the Moon/CD2/03. Time.mp3", Track{Artist: "Pink Floyd", Album: "The Dark Side of the Moon", Year: 1973, Disc: 2, Number: 3, Title: "Time"}},
		{"Daft Punk/Discovery/1-05 Aerodynamic.m4a", Track{Artist: "Daft Punk", Album: "Discovery", Disc: 1, Number: 5, Title: "Aerodynamic"}},
		{"Daft Punk/Discovery/05 - Daft Punk - Aerodynamic.m4a", Track{Artist: "Daft Punk", Album: "Discovery", Number: 5, Title: "Aerodynamic"}},
		{"Nina Simone - Feeling Good.mp3", Track{Artist: "Nina Simone", Title: "Feeling Good"}},
		{"7 rings.mp3", Track{Number: 7, Title: "rings"}},
		{"Divers/Trois.flac", Track{Album: "Divers", Title: "Trois"}},
	} {
		if got := ParseTrack(tc.rel); got != tc.want {
			t.Errorf("%s\n got %+v\nwant %+v", tc.rel, got, tc.want)
		}
	}
}
