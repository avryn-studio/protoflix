package quality

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

func audio(i int, lang, title string, def bool) Stream {
	return Stream{Index: i, Kind: "audio", Language: lang, Title: title, Default: def}
}

func sub(i int, lang, title string, forced bool) Stream {
	return Stream{Index: i, Kind: "subtitle", Language: lang, Title: title, Forced: forced}
}

func TestLabels(t *testing.T) {
	film := Stream{Index: 0, Kind: "video", Width: 1920, Height: 1080}
	for name, c := range map[string]struct {
		streams []Stream
		want    []string // reasons
	}{
		"sound file":                  {[]Stream{film, audio(1, "fre", "VFF : AC3 5.1", true), audio(2, "eng", "VO", false), sub(3, "fre", "French Forced", true)}, nil},
		"one track without language":  {[]Stream{film, audio(1, "", "", true)}, nil},
		"two, one without language":   {[]Stream{film, audio(1, "fre", "", true), audio(2, "und", "", false)}, []string{ReasonNoLanguage}},
		"the title says otherwise":    {[]Stream{film, audio(1, "eng", "French (France)", true), audio(2, "eng", "English", false)}, []string{ReasonContradicts}},
		"other code, same language":   {[]Stream{film, audio(1, "fra", "Français", true), sub(2, "deu", "Deutsch", false)}, nil},
		"title naming two languages":  {[]Stream{film, sub(1, "fre", "French subs for English parts", false)}, nil},
		"words that are not a tag":    {[]Stream{film, audio(1, "fre", "Surround de Dan", true), sub(2, "fre", "No comment", false)}, nil},
		"commentary by a Frenchman":   {[]Stream{film, audio(1, "fre", "", true), audio(2, "eng", "Commentary with the French crew", false)}, nil},
		"two defaults":                {[]Stream{film, audio(1, "fre", "", true), audio(2, "eng", "", true), audio(3, "spa", "", false)}, []string{ReasonManyDefaults}},
		"all default, as old MP4 are": {[]Stream{film, audio(1, "fre", "", true), audio(2, "eng", "", true)}, nil},
		"audio description first":     {[]Stream{film, audio(1, "fre", "VFF AD", true), audio(2, "fre", "VFF", false)}, []string{ReasonCommentary}},
		"commentary not first":        {[]Stream{film, audio(1, "fre", "", true), audio(2, "eng", "Director's commentary", false)}, nil},
		"forced in the title only":    {[]Stream{film, sub(1, "fre", "FR Forced : SRT", false), sub(2, "fre", "Forcés", false)}, []string{ReasonForcedUnsaid, ReasonForcedUnsaid}},
		"not forced":                  {[]Stream{film, sub(1, "fre", "Non-forced", false)}, nil},
	} {
		var got []string
		for _, f := range facts(File{Streams: c.streams}) {
			got = append(got, f.Evidence.Reason)
			if f.Evidence.Track == nil || f.Evidence.Track.Number == 0 {
				t.Errorf("%s: no track in %+v", name, f)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if n := len(facts(File{Streams: c.streams, Personal: true})); n != 0 {
			t.Errorf("%s: %d findings about a family video", name, n)
		}
	}
	for said, want := range map[string]string{
		"mediaanalysis: the file could not be read as media: [matroska,webm @ 0000020cd0935300] EBML header parsing failed\r": "EBML header parsing failed",
		"mediaanalysis: the file could not be read as media":                                                                  "",
		"moov atom not found": "moov atom not found",
	} {
		if got := engineWords(said); got != want {
			t.Errorf("engineWords(%q) = %q, want %q", said, got, want)
		}
	}
	bad := facts(File{Unreadable: true, Error: "moov atom not found"})
	if len(bad) != 1 || bad[0].Kind != Unreadable || bad[0].Certainty != Certain || bad[0].Evidence.Message == "" {
		t.Fatalf("%+v", bad)
	}
}

func copyOf(work, path, edition string, w, h int, minutes float64, langs ...string) Copy {
	c := Copy{Work: work, Version: id.New(), Edition: edition, Library: "Films"}
	c.ID, c.RelPath, c.Size, c.Duration = id.New(), path, 1000, time.Duration(minutes*float64(time.Minute))
	c.Streams = []Stream{{Kind: "video", Width: w, Height: h}}
	for i, l := range langs {
		c.Streams = append(c.Streams, audio(i+1, l, "", i == 0))
	}
	return c
}

func TestDuplicates(t *testing.T) {
	a := copyOf("movie:1", "a.mkv", "", 1920, 1080, 100, "fre", "eng")
	for name, c := range map[string]struct {
		b    Copy
		want string
	}{
		"twice the same version": {copyOf("movie:1", "b.mkv", "", 1920, 800, 100.5, "eng", "fra"), ReasonSameKind},
		"in 4K":                  {copyOf("movie:1", "b.mkv", "", 3840, 2160, 100, "fre", "eng"), ""},
		"another edition":        {copyOf("movie:1", "b.mkv", "Director's Cut", 1920, 1080, 100, "fre", "eng"), ""},
		"longer":                 {copyOf("movie:1", "b.mkv", "", 1920, 1080, 112, "fre", "eng"), ""},
		"another language":       {copyOf("movie:1", "b.mkv", "", 1920, 1080, 100, "eng"), ""},
		"another film":           {copyOf("movie:2", "b.mkv", "", 1920, 1080, 100, "fre", "eng"), ""},
		"second disc":            {copyOf("movie:1", "a.cd2.mkv", "", 1920, 1080, 100, "fre", "eng"), ""},
	} {
		got := duplicates([]Copy{a, c.b})
		if c.want == "" {
			if len(got) != 0 {
				t.Errorf("%s: %+v", name, got)
			}
			continue
		}
		if len(got) != 1 || got[0].Evidence.Reason != c.want || got[0].Certainty != Suspected || len(got[0].Evidence.Files) != 2 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// The guardian read both: the same bytes. Certain, whatever their names.
	b := a
	b.ID, b.RelPath, b.Edition = id.New(), "copie.mkv", "Copie"
	a.Sum, b.Sum = []byte{1, 2}, []byte{1, 2}
	if got := duplicates([]Copy{a, b}); len(got) != 1 || got[0].Certainty != Certain || got[0].Evidence.Reason != ReasonIdentical {
		t.Fatalf("%+v", got)
	}
	// Another file joins them: it is something else to look at.
	one := duplicates([]Copy{a, b})[0].Signature
	if two := duplicates([]Copy{a, b, copyOf("movie:1", "c.mkv", "", 1920, 1080, 100, "fre", "eng")}); len(two) != 1 || two[0].Signature == one {
		t.Fatalf("%+v", two)
	}
	// The order of the files, which follows their random IDs, changes nothing.
	c := copyOf("movie:1", "c.mkv", "", 1920, 1080, 100, "fre", "eng")
	ids := []id.ID{a.ID, b.ID, c.ID}
	for _, o := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		a.ID, b.ID, c.ID = ids[o[0]], ids[o[1]], ids[o[2]]
		if got := duplicates([]Copy{a, b, c}); len(got) != 1 || len(got[0].Evidence.Files) != 3 || got[0].Certainty != Suspected {
			t.Fatalf("order %v: %+v", o, got)
		}
	}
}

// textured is a picture as a camera gives it: details of every size, softer as
// they get finer. grained adds the little noise an encoder leaves. enlarged makes
// a picture twice as large, as a false 4K is made.
func textured(w, h int) []uint16 {
	rng := rand.New(rand.NewPCG(7, 8))
	p := make([]float64, w*h)
	for i := range p {
		p[i] = rng.Float64() * 900
	}
	for range 2 {
		q := make([]float64, w*h)
		for y := range h {
			for x := range w {
				at := func(dx, dy int) float64 { return p[min(max(y+dy, 0), h-1)*w+min(max(x+dx, 0), w-1)] }
				q[y*w+x] = at(0, 0)/4 + (at(-1, 0)+at(1, 0)+at(0, -1)+at(0, 1))/8 + (at(-1, -1)+at(1, -1)+at(-1, 1)+at(1, 1))/16
			}
		}
		p = q
	}
	out := make([]uint16, w*h)
	for i, v := range p {
		out[i] = uint16(v)
	}
	return out
}

func grained(p []uint16) []uint16 {
	rng := rand.New(rand.NewPCG(9, 9))
	for i := range p {
		p[i] += uint16(rng.IntN(8))
	}
	return p
}

func enlarged(p []uint16, w, h int) []uint16 {
	out := make([]uint16, 4*w*h)
	at := func(x, y int) float64 { return float64(p[min(y, h-1)*w+min(x, w-1)]) }
	for y := range 2 * h {
		for x := range 2 * w {
			fx, fy := float64(x%2)/2, float64(y%2)/2
			v := (at(x/2, y/2)*(1-fx)+at(x/2+1, y/2)*fx)*(1-fy) + (at(x/2, y/2+1)*(1-fx)+at(x/2+1, y/2+1)*fx)*fy
			out[y*2*w+x] = uint16(v + 0.5)
		}
	}
	return out
}

func TestFineDetailNeedsSomethingToLookAt(t *testing.T) {
	flat := make([]uint16, 1024*1024)
	for i := range flat {
		flat[i] = 400
	}
	if _, ok := fineDetail(flat, 1024, 1024); ok {
		t.Error("a flat picture told something")
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range flat {
		flat[i] = uint16(200 + rng.IntN(600))
	}
	if _, ok := fineDetail(flat, 1024, 1024); ok {
		t.Error("noise told something")
	}
}

func TestLag(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	n := 20 * soundRate
	music := make([]float64, n)
	for i := range music {
		music[i] = rng.NormFloat64() * 1000 * (1 + math.Sin(float64(i)/9000))
	}
	for _, shift := range []int{0, 80, -1720, 3200} {
		x, y := make([]float64, n), make([]float64, n)
		for i := range x {
			x[i] = music[i] + rng.NormFloat64()*800 // each its own voices
			if j := i - shift; j >= 0 && j < n {
				y[i] = music[j] + rng.NormFloat64()*800
			}
		}
		if s, clear := lag(x, y, soundRate, soundReach); clear < soundClear || math.Abs(s*soundRate-float64(shift)) > 1 {
			t.Errorf("shift of %d: %.0f samples, clarity %.1f", shift, s*soundRate, clear)
		}
	}
	other := make([]float64, n)
	for i := range other {
		other[i] = rng.NormFloat64() * 1000
	}
	if _, clear := lag(music, other, soundRate, soundReach); clear >= soundClear {
		t.Errorf("nothing in common: clarity %.1f", clear)
	}
	if _, clear := lag(make([]float64, n), music, soundRate, soundReach); clear != 0 {
		t.Errorf("silence: clarity %.1f", clear)
	}
}

func TestAgreed(t *testing.T) {
	ms := func(v ...int) (l []time.Duration) {
		for _, x := range v {
			l = append(l, time.Duration(x)*time.Millisecond)
		}
		return l
	}
	if v, ok := agreed(ms(215, 199, 217)); !ok || v != 215*time.Millisecond {
		t.Error(v, ok)
	}
	if _, ok := agreed(ms(400)); ok {
		t.Error("one excerpt is enough")
	}
	if _, ok := agreed(ms(0, 400, 800)); ok {
		t.Error("they disagree")
	}
}

// fakeStore keeps the files to examine and what was saved about them.
type fakeStore struct {
	Store
	due   []File
	saved map[string][]Finding
	kinds map[string][]Kind
	read  *int
}

func (s *fakeStore) FactsDue(context.Context, int, int) ([]File, error)         { return nil, nil }
func (s *fakeStore) Copies(context.Context) ([]Copy, error)                     { return nil, nil }
func (s *fakeStore) SaveDuplicates(context.Context, []Finding, time.Time) error { return nil }
func (s *fakeStore) SamplesDue(context.Context, int, int) ([]File, error) {
	return slices.DeleteFunc(slices.Clone(s.due), func(f File) bool { _, done := s.saved[f.RelPath]; return done }), nil
}

func (s *fakeStore) SaveSamples(_ context.Context, f File, kinds []Kind, found []Finding, _ int, _ time.Time) error {
	s.saved[f.RelPath], s.kinds[f.RelPath] = found, kinds
	return nil
}

func (s *fakeStore) File(_ context.Context, file id.ID) (File, bool, error) {
	for _, f := range s.due {
		if f.ID == file {
			return f, true, nil
		}
	}
	return File{}, false, nil
}

func (s *fakeStore) SaveRead(_ context.Context, f File, errs int, found []Finding, _ time.Time) error {
	s.read, s.saved[f.RelPath] = &errs, found
	return nil
}

// fakeInspector says what each file holds, by its name.
type fakeInspector struct {
	end     map[string]time.Duration
	errors  map[string]int
	on      func(File) // called at each look
	picture []uint16
}

func (i *fakeInspector) KeyPicture(_ context.Context, _ File, _, w, h int, _ time.Duration) ([]uint16, error) {
	if len(i.picture) != w*h {
		return nil, errors.New("no picture")
	}
	return i.picture, nil
}

func (i *fakeInspector) TwoSoundtracks(context.Context, File, int, int, int, time.Duration, time.Duration) (x, y []float64, err error) {
	return nil, nil, errors.New("no sound")
}

func (i *fakeInspector) Tail(_ context.Context, f File, streams []int, _ time.Duration) (Tail, error) {
	if i.on != nil {
		i.on(f)
	}
	end, ok := i.end[f.RelPath]
	if !ok {
		end = f.Duration
	}
	if end < 0 {
		return Tail{}, nil
	}
	return Tail{Ends: map[int]time.Duration{streams[0]: end}}, nil
}

func (i *fakeInspector) Decode(_ context.Context, f File, _ []int, at, length time.Duration, progress func(time.Duration)) (Decoded, error) {
	if length == 0 && progress != nil {
		progress(f.Duration / 2)
	}
	n := i.errors[f.RelPath]
	if end, ok := i.end[f.RelPath]; ok && at+length > end {
		n++ // "File ended prematurely"
	}
	d := Decoded{Heard: Heard{Errors: n}, End: f.Duration}
	if n > 0 {
		d.First, d.FirstAt = "error while decoding MB 1 2", time.Minute
	}
	return d, nil
}

func setup(t *testing.T, names ...string) (*Service, *fakeStore, *fakeInspector) {
	t.Helper()
	dir := t.TempDir()
	st := &fakeStore{saved: map[string][]Finding{}, kinds: map[string][]Kind{}}
	for _, n := range names {
		p := filepath.Join(dir, n)
		if err := os.WriteFile(p, []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		st.due = append(st.due, File{ID: id.New(), Root: dir, RelPath: n, Size: fi.Size(), MTimeMs: fi.ModTime().UnixMilli(), Duration: time.Hour,
			Streams: []Stream{{Index: 0, Kind: "video", Width: 1920, Height: 1080}, audio(1, "fre", "", true)}})
	}
	in := &fakeInspector{end: map[string]time.Duration{}, errors: map[string]int{}}
	s := New(Options{Store: st, Inspector: in})
	(&Module{S: s}).Configure(t.Context(), true, nil)
	return s, st, in
}

func TestPassTellsTheFaultyFromTheSound(t *testing.T) {
	s, st, in := setup(t, "sain.mkv", "coupe.mkv", "vide.mkv", "abime.mkv")
	in.end["coupe.mkv"], in.end["vide.mkv"] = 36*time.Minute, -1
	in.errors["abime.mkv"] = 2
	r, err := s.RunPass(t.Context(), time.Minute, nil)
	if err != nil || r.Samples != 4 || r.Found != 3 {
		t.Fatalf("%+v %v", r, err)
	}
	if len(st.saved["sain.mkv"]) != 0 {
		t.Errorf("sound file: %+v", st.saved["sain.mkv"])
	}
	c := st.saved["coupe.mkv"]
	if len(c) != 1 || c[0].Kind != Truncated || c[0].Certainty != Certain || *c[0].Evidence.EndMs != 36*60_000 || c[0].Evidence.DeclaredMs != 3600_000 || c[0].Signature == "" {
		t.Errorf("cut: %+v", c)
	}
	if v := st.saved["vide.mkv"]; len(v) != 1 || v[0].Kind != Truncated || v[0].Evidence.EndMs != nil || v[0].Certainty != Suspected {
		t.Errorf("nothing at the end: %+v", v)
	}
	if a := st.saved["abime.mkv"]; len(a) != 1 || a[0].Kind != Damaged || a[0].Certainty != Suspected || a[0].Evidence.Bad != 3 {
		t.Errorf("damaged: %+v", a)
	}
}

// Stopped half-way, the pass goes on with the files it did not look at.
func TestPassGoesOnWhereItStopped(t *testing.T) {
	s, st, in := setup(t, "a.mkv", "b.mkv", "c.mkv")
	ctx, stop := context.WithCancel(t.Context())
	looked := []string{}
	in.on = func(f File) {
		looked = append(looked, f.RelPath)
		if len(looked) == 2 {
			stop()
		}
	}
	if _, err := s.RunPass(ctx, time.Minute, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	in.on = func(f File) { looked = append(looked, f.RelPath) }
	if r, err := s.RunPass(t.Context(), time.Minute, nil); err != nil || r.Samples != 2 {
		t.Fatalf("%+v %v", r, err)
	}
	if !slices.Equal(looked, []string{"a.mkv", "b.mkv", "b.mkv", "c.mkv"}) || len(st.saved) != 3 {
		t.Fatal(looked)
	}
}

// A disk that goes, or a file that changes, is never the file's fault.
func TestPassDoesNotBlameTheFileForTheDisk(t *testing.T) {
	s, st, in := setup(t, "a.mkv", "b.mkv")
	in.end["a.mkv"] = time.Minute
	in.on = func(f File) { // it goes during the reading
		if err := os.Rename(f.Root, f.Root+"-parti"); err != nil {
			t.Error(err)
		}
	}
	r, err := s.RunPass(t.Context(), time.Minute, nil)
	if err != nil || r.Samples != 0 || r.Skipped != 2 || len(st.saved) != 0 {
		t.Fatalf("%+v %v %v", r, err, st.saved)
	}

	s, st, in = setup(t, "a.mkv")
	in.end["a.mkv"] = time.Minute
	in.on = func(f File) {
		if err := os.WriteFile(filepath.Join(f.Root, f.RelPath), []byte("another content"), 0o600); err != nil {
			t.Error(err)
		}
	}
	if r, err := s.RunPass(t.Context(), time.Minute, nil); err != nil || r.Skipped != 1 || len(st.saved) != 0 {
		t.Fatalf("%+v %v %v", r, err, st.saved)
	}
}

func TestReadWhole(t *testing.T) {
	s, st, in := setup(t, "a.mkv", "b.mkv")
	in.errors["b.mkv"] = 5
	last := 0.0
	if r, err := s.ReadWhole(t.Context(), st.due[0].ID, func(v float64) { last = v }); err != nil || r.Errors != 0 || *st.read != 0 || last != 0.5 {
		t.Fatalf("%+v %v %v", r, err, last)
	}
	if _, err := s.ReadWhole(t.Context(), st.due[1].ID, nil); err != nil {
		t.Fatal(err)
	}
	if b := st.saved["b.mkv"]; len(b) != 1 || b[0].Certainty != Certain || !b[0].Evidence.Whole || b[0].Evidence.AtMs[0] != 60_000 {
		t.Fatalf("%+v", b)
	}
	if _, err := s.ReadWhole(t.Context(), id.New(), nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// Excerpts know less than the whole: they do not come back on it.
	st.due[1].ReadSame = true
	st.saved, st.kinds = map[string][]Finding{}, map[string][]Kind{}
	if _, err := s.RunPass(t.Context(), time.Minute, nil); err != nil {
		t.Fatal(err)
	}
	if len(st.saved["b.mkv"]) != 0 || slices.Contains(st.kinds["b.mkv"], Damaged) || !slices.Contains(st.kinds["a.mkv"], Damaged) {
		t.Fatalf("%+v %+v", st.saved, st.kinds)
	}
}

func TestOff(t *testing.T) {
	s, st, _ := setup(t, "a.mkv")
	(&Module{S: s}).Configure(t.Context(), false, nil)
	if r, err := s.RunPass(t.Context(), time.Minute, nil); err != nil || r != (PassResult{}) || len(st.saved) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	_, e1 := s.Overview(t.Context())
	_, e2 := s.Findings(t.Context(), "", false)
	_, e3 := s.Files(t.Context(), "a")
	_, e4 := s.CheckNow(t.Context())
	_, e5 := s.AskRead(t.Context(), id.New())
	_, e6 := s.ReadWhole(t.Context(), id.New(), nil)
	for i, err := range []error{e1, e2, e3, e4, e5, e6, s.SetIgnored(t.Context(), id.New(), true)} {
		if !errors.Is(err, ErrOff) {
			t.Errorf("%d: %v", i, err)
		}
	}
}

func TestDefinitionOnlySuspectsStandard4K(t *testing.T) {
	const w, h = 3840, 2160
	s, _, in := setup(t)
	f := File{Duration: time.Hour, Streams: []Stream{{Kind: "video", Width: w, Height: h}}}
	look := func(p []uint16) *Finding {
		in.picture = p
		v, err := s.definition(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	half := textured(w/2, h/2)
	if v := look(grained(textured(w, h))); v != nil {
		t.Fatalf("real 4K reported: %+v", v)
	}
	if v := look(grained(enlarged(half, w/2, h/2))); v == nil || v.Certainty != Suspected || v.Evidence.Checked != pictures {
		c, ok := fineDetail(in.picture, w, h)
		t.Fatalf("enlarged 1080p not seen: %+v (%.1f %v, %v)", v, c, ok, spectrum(in.picture, w, h, true))
	}
	f.Duration = 9 * time.Minute
	if v := look(in.picture); v != nil {
		t.Fatalf("short video reported, on one shot perhaps: %+v", v)
	}
	f.Duration, f.Streams[0].HDR = time.Hour, true
	if v := look(in.picture); v != nil {
		t.Fatalf("HDR reported: %+v", v)
	}
}
