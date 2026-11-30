package screensaver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/outbound"
)

const (
	schemaPath  = "../../../api/screensaver/scene.schema.json"
	examplePath = "../../../api/screensaver/examples/scene.json"
)

func loadSchema(t *testing.T) *schema {
	t.Helper()
	b, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatal(err)
	}
	return &schema{root: root}
}

// valid checks a value as the TV receives it.
func valid(t *testing.T, sch *schema, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if err := sch.validate(doc); err != nil {
		t.Fatalf("scene does not match the schema: %v\n%s", err, b)
	}
}

func TestExampleMatchesSchema(t *testing.T) {
	sch := loadSchema(t)
	b, err := os.ReadFile(examplePath)
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if err := sch.validate(doc); err != nil {
		t.Fatal(err)
	}
	// The checker does refuse: a card of an unknown shape, a field too many.
	bad := map[string]any{"version": 1, "refresh_s": 300, "settings": map[string]any{"idle_min": 5, "seconds": true, "slide_s": 40},
		"backdrops": []any{}, "cards": []any{map[string]any{"kind": "weather", "place": "Lyon"}}}
	if sch.validate(bad) == nil {
		t.Fatal("a weather card without now passed")
	}
	bad["cards"], bad["extra"] = []any{}, true
	if sch.validate(bad) == nil {
		t.Fatal("an unknown field passed")
	}
}

// clock is a time the test moves.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

var (
	alice = identity.Principal{AccountID: id.New(), Role: identity.RoleAdult}
	bob   = identity.Principal{AccountID: id.New(), Role: identity.RoleAdult}
)

func art(kind, url string, lang string) catalog.ArtworkView {
	a := catalog.ArtworkView{Kind: kind, URL: url}
	if lang != "" {
		a.HasText, a.Language = true, &lang
	}
	return a
}

// library gives each account its own works, as rights do.
func library(t *testing.T) func(ctx context.Context, p identity.Principal, q catalog.Query) (catalog.Page, error) {
	return func(_ context.Context, p identity.Principal, q catalog.Query) (catalog.Page, error) {
		if q.Sort != catalog.SortAdded {
			t.Errorf("sort %q", q.Sort)
		}
		year := 2026
		if p.AccountID == bob.AccountID {
			return catalog.Page{Items: []catalog.Summary{{ID: "itm_bob", Title: "Bob's film", Year: &year,
				Artwork: []catalog.ArtworkView{art("backdrop", "/api/v1/artwork/art_bob", "")}}}}, nil
		}
		if q.Limit < 200 { // the recently added of « tonight »
			return catalog.Page{Items: []catalog.Summary{{ID: "itm_new", Title: "L'Odyssée", Year: &year,
				Artwork: []catalog.ArtworkView{art("poster", "/api/v1/artwork/art_np", "fr"), art("backdrop", "/api/v1/artwork/art_nb", "")}}}}, nil
		}
		var items []catalog.Summary
		for i := range 100 {
			items = append(items, catalog.Summary{ID: fmt.Sprintf("itm_%03d", i), Title: fmt.Sprintf("Film %d", i),
				Artwork: []catalog.ArtworkView{
					art("poster", fmt.Sprintf("/api/v1/artwork/poster_%d", i), "fr"),
					art("backdrop", fmt.Sprintf("/api/v1/artwork/worded_%d", i), "en"),
					art("backdrop", fmt.Sprintf("/api/v1/artwork/clean_%d", i), ""),
				}})
		}
		items = append(items, catalog.Summary{ID: "itm_poster_only", Title: "Poster only",
			Artwork: []catalog.ArtworkView{art("poster", "/api/v1/artwork/only_poster", "")}})
		return catalog.Page{Items: items}, nil
	}
}

func continueWatching(_ context.Context, p identity.Principal, _ int) ([]catalog.ResumeEntry, error) {
	if p.AccountID != alice.AccountID {
		return nil, nil
	}
	season, ep := 4, 5
	// The latest is from the private space: never shown to the room (audit V1, 7.5).
	return []catalog.ResumeEntry{{Item: catalog.Summary{ID: "itm_own", Title: "Vidéo perso"}, Private: true}, {Item: catalog.Summary{ID: "itm_ep", Title: "Le retour", IndexNumber: &ep,
		Artwork: []catalog.ArtworkView{art("still", "/api/v1/artwork/still", "")}}, ParentTitle: "Tulsa King", SeasonNumber: &season}}, nil
}

func photos(_ context.Context, p identity.Principal, _ int) ([]Photo, error) {
	if p.AccountID != alice.AccountID {
		return nil, nil
	}
	return []Photo{{ID: "pht_wide", Width: 4000, Height: 3000}, {ID: "pht_tall", Width: 3000, Height: 4000}}, nil
}

func newTestService(t *testing.T, o Options) (*Service, *Module, *fakeClock) {
	t.Helper()
	c := &fakeClock{t: time.Date(2026, 11, 10, 14, 15, 0, 0, time.UTC)}
	o.Now = c.now
	if o.Sources.Library == nil {
		o.Sources = Sources{Library: library(t), Continue: continueWatching, Photos: photos}
	}
	s := New(o)
	return s, &Module{S: s}, c
}

func settings(kv ...any) map[string]any {
	m := map[string]any{}
	for _, st := range (&Module{}).Manifest().Settings {
		if st.Default != nil {
			m[st.Key] = st.Default
		}
	}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func TestOffIsNotFound(t *testing.T) {
	s, m, _ := newTestService(t, Options{})
	m.Configure(context.Background(), false, settings())
	_, err := s.Scene(context.Background(), alice, "fr")
	var e *Error
	if !errors.As(err, &e) || e.Code != "module_disabled" || e.Status != 404 {
		t.Fatalf("got %v", err)
	}
}

func TestScenePerAccount(t *testing.T) {
	sch := loadSchema(t)
	ctx := context.Background()
	s, m, _ := newTestService(t, Options{})
	m.Configure(ctx, true, settings("idle_min", 7.0, "seconds", false))

	sc, err := s.Scene(ctx, alice, "fr")
	if err != nil {
		t.Fatal(err)
	}
	valid(t, sch, sc)
	if sc.Settings.IdleMin != 7 || sc.Settings.Seconds || sc.Settings.SlideS != 40 || sc.Settings.Night == nil || sc.Settings.Night.From != "23:00" {
		t.Fatalf("settings %+v", sc.Settings)
	}
	if sc.RefreshS != refreshQuiet {
		t.Fatalf("refresh %d", sc.RefreshS)
	}
	if len(sc.Backdrops) != maxBackdrops {
		t.Fatalf("%d backdrops", len(sc.Backdrops))
	}
	ordered := true
	for i, b := range sc.Backdrops {
		if !strings.Contains(b.URL, "/clean_") || b.Source != "library" || b.ItemID == "" || b.Title == "" {
			t.Fatalf("backdrop %+v: a backdrop without text, not a poster", b)
		}
		ordered = ordered && b.ItemID == fmt.Sprintf("itm_%03d", i)
	}
	if ordered {
		t.Fatal("backdrops are not shuffled")
	}
	// No photo while the setting is off.
	for _, b := range sc.Backdrops {
		if b.Source == "photo" {
			t.Fatal("a private photo with the setting off")
		}
	}
	// « Tonight »: the next episode and what was added.
	if len(sc.Cards) != 1 {
		t.Fatalf("cards %+v", sc.Cards)
	}
	tn := sc.Cards[0].(*TonightCard)
	if tn.Next == nil || tn.Next.Title != "Tulsa King" || tn.Next.Subtitle != "S04E05 · Le retour" || tn.Next.Image != "/api/v1/artwork/still" {
		t.Fatalf("next %+v", tn.Next)
	}
	if len(tn.New) != 1 || tn.New[0].Title != "L'Odyssée" || tn.New[0].Subtitle != "2026" || tn.New[0].Image != "/api/v1/artwork/art_nb" {
		t.Fatalf("new %+v", tn.New)
	}

	// The order holds across refreshes: the slideshow does not start again.
	again, _ := s.Scene(ctx, alice, "fr")
	if again.Backdrops[0] != sc.Backdrops[0] || again.Backdrops[59] != sc.Backdrops[59] {
		t.Fatal("the backdrops changed order within the hour")
	}

	// Bob sees his works only, and has nothing to continue.
	sb, err := s.Scene(ctx, bob, "fr")
	if err != nil {
		t.Fatal(err)
	}
	valid(t, sch, sb)
	if len(sb.Backdrops) != 1 || sb.Backdrops[0].ItemID != "itm_bob" {
		t.Fatalf("bob's backdrops %+v", sb.Backdrops)
	}
	if tb := sb.Cards[0].(*TonightCard); tb.Next != nil || len(tb.New) != 1 || tb.New[0].ItemID != "itm_bob" {
		t.Fatalf("bob's tonight %+v", tb)
	}

	// Night off, tonight off.
	m.Configure(ctx, true, settings("night", false, "tonight", false))
	sc, _ = s.Scene(ctx, alice, "fr")
	valid(t, sch, sc)
	if sc.Settings.Night != nil || len(sc.Cards) != 0 {
		t.Fatalf("%+v", sc)
	}
}

func TestPrivatePhotos(t *testing.T) {
	sch := loadSchema(t)
	ctx := context.Background()
	s, m, _ := newTestService(t, Options{})

	m.Configure(ctx, true, settings("background", BackgroundPhotos))
	sc, _ := s.Scene(ctx, alice, "fr")
	valid(t, sch, sc)
	if len(sc.Backdrops) != 1 || sc.Backdrops[0].URL != "/api/v1/me/library/photos/pht_wide/file" || sc.Backdrops[0].Source != "photo" || sc.Backdrops[0].Title != "" {
		t.Fatalf("photos %+v", sc.Backdrops)
	}
	// Bob has no photo: his films rather than nothing, never Alice's photos.
	sb, _ := s.Scene(ctx, bob, "fr")
	if len(sb.Backdrops) != 1 || sb.Backdrops[0].Source != "library" {
		t.Fatalf("bob %+v", sb.Backdrops)
	}

	m.Configure(ctx, true, settings("background", BackgroundBoth))
	sc, _ = s.Scene(ctx, alice, "fr")
	valid(t, sch, sc)
	if sc.Backdrops[0].Source != "library" || sc.Backdrops[1].Source != "photo" || sc.Backdrops[2].Source != "library" {
		t.Fatalf("not alternating: %+v", sc.Backdrops[:3])
	}
}

// openMeteo is a fake Open-Meteo: geocoding and forecast.
type openMeteo struct {
	geo, forecast atomic.Int32
	all           atomic.Int32
	fail          atomic.Bool
	lastQuery     atomic.Value
}

func (f *openMeteo) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.all.Add(1)
		if f.fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/v1/search":
			f.geo.Add(1)
			if r.URL.Query().Get("name") == "Laguiole" {
				_, _ = w.Write([]byte(`{"results":[{"name":"Laguiole","latitude":10,"longitude":10,"country":"France","admin1":"Occitanie","admin2":"Lozère","postcodes":["48000"]},
{"name":"Laguiole","latitude":44.68464,"longitude":2.84737,"country":"France","admin1":"Occitanie","admin2":"Aveyron","postcodes":["12210"]}]}`))
				return
			}
			if r.URL.Query().Get("name") != "Lyon" {
				_, _ = w.Write([]byte(`{}`))
				return
			}
			_, _ = w.Write([]byte(`{"results":[{"name":"Lyon","latitude":45.74846,"longitude":4.84671,"country":"France","admin1":"Auvergne-Rhône-Alpes"}]}`))
		case "/v1/forecast":
			f.forecast.Add(1)
			f.lastQuery.Store(r.URL.RawQuery)
			hours, temps, codes := []string{}, []string{}, []string{}
			for h := range 24 {
				hours = append(hours, fmt.Sprintf(`"2026-11-10T%02d:00"`, h))
				temps = append(temps, fmt.Sprintf("%d.0", h/2))
				codes = append(codes, "2")
			}
			fmt.Fprintf(w, `{"current":{"time":"2026-11-10T14:15","temperature_2m":12.43,"weather_code":3,"is_day":1},
"hourly":{"time":[%s],"temperature_2m":[%s],"weather_code":[%s]},
"daily":{"time":["2026-11-10","2026-11-11"],"temperature_2m_min":[8.04,6],"temperature_2m_max":[15.2,14],"precipitation_sum":[0.4,0],
"sunrise":["2026-11-10T07:41","2026-11-11T07:42"],"sunset":["2026-11-10T17:12","2026-11-11T17:11"]}}`,
				strings.Join(hours, ","), strings.Join(temps, ","), strings.Join(codes, ","))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func weatherOptions(srv *httptest.Server) Options {
	return Options{Weather: outbound.New(outbound.Options{AnyHost: true, AllowPrivate: true, AllowHTTP: true}),
		GeoURL: srv.URL + "/v1/search", ForecastURL: srv.URL + "/v1/forecast"}
}

func TestWeather(t *testing.T) {
	sch := loadSchema(t)
	ctx := context.Background()
	om := &openMeteo{}
	s, m, clk := newTestService(t, weatherOptions(om.server(t)))
	m.Configure(ctx, true, settings("weather", true, "weather_city", "Lyon", "tonight", false))
	if err := m.Check(ctx); err != nil {
		t.Fatal(err)
	}
	sc, err := s.Scene(ctx, alice, "fr")
	if err != nil {
		t.Fatal(err)
	}
	valid(t, sch, sc)
	w := sc.Cards[0].(*WeatherCard)
	if w.Place != "Lyon" || w.Now.TempC != 12.4 || w.Now.Code != 3 || w.Now.IsDay == nil || !*w.Now.IsDay {
		t.Fatalf("now %+v", w)
	}
	if w.Today == nil || *w.Today.MinC != 8 || *w.Today.MaxC != 15.2 || *w.Today.RainMm != 0.4 || w.Today.Sunrise != "07:41" || w.Today.Sunset != "17:12" {
		t.Fatalf("today %+v", w.Today)
	}
	var at []string
	for _, h := range w.Hours {
		at = append(at, h.At)
	}
	if strings.Join(at, " ") != "15:00 18:00 21:00" { // the day ends at 23:00 in the fake
		t.Fatalf("hours %v", at)
	}
	// Coordinates leave rounded to a tenth of a degree.
	q := om.lastQuery.Load().(string)
	if !strings.Contains(q, "latitude=45.7&") || !strings.Contains(q, "longitude=4.8&") {
		t.Fatalf("query %s", q)
	}

	// Kept 15 minutes; the city is found once, Check included.
	clk.add(14 * time.Minute)
	_, _ = s.Scene(ctx, alice, "fr")
	_, _ = s.Scene(ctx, bob, "fr")
	if om.geo.Load() != 1 || om.forecast.Load() != 1 {
		t.Fatalf("geo %d, forecast %d", om.geo.Load(), om.forecast.Load())
	}
	clk.add(2 * time.Minute)
	_, _ = s.Scene(ctx, alice, "fr")
	if om.geo.Load() != 1 || om.forecast.Load() != 2 {
		t.Fatalf("after 16 min: geo %d, forecast %d", om.geo.Load(), om.forecast.Load())
	}

	// Open-Meteo down: no weather card, the scene still answers; not asked again for a minute.
	om.fail.Store(true)
	clk.add(16 * time.Minute)
	before := om.all.Load()
	sc, err = s.Scene(ctx, alice, "fr")
	if err != nil || len(sc.Cards) != 0 {
		t.Fatalf("cards %+v, %v", sc.Cards, err)
	}
	_, _ = s.Scene(ctx, alice, "fr")
	if om.all.Load() != before+1 {
		t.Fatalf("asked again at once: %d requests", om.all.Load()-before)
	}

	om.fail.Store(false)
	// What follows the name tells places apart: postcode, department.
	p, err := s.weather.place(ctx, "Laguiole (12210 Aveyron)")
	if err != nil || p.Lat != 44.7 || p.Lon != 2.8 {
		t.Fatalf("Laguiole: %+v %v", p, err)
	}
	if _, err := s.weather.place(ctx, "Laguiole, Cantal"); err == nil {
		t.Fatal("a hint that matches nothing was ignored")
	}
	// A city that does not exist is told by Check.
	m.Configure(ctx, true, settings("weather", true, "weather_city", "Nulle-Part"))
	if err := m.Check(ctx); err == nil || !strings.Contains(err.Error(), "introuvable") {
		t.Fatalf("unknown city: %v", err)
	}
}

// homeAssistantServer is a fake Home Assistant.
type homeAssistantServer struct {
	states, todos atomic.Int32
	failTodo      atomic.Bool
}

const haToken = "long-lived"

func (f *homeAssistantServer) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+haToken {
			http.Error(w, "401: Unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/":
			_, _ = w.Write([]byte(`{"message":"API running."}`))
		case r.Method == "GET" && r.URL.Path == "/api/states":
			f.states.Add(1)
			_, _ = w.Write([]byte(`[
{"entity_id":"sensor.power","state":"1234.5","attributes":{"unit_of_measurement":"W","device_class":"power","friendly_name":"Puissance"}},
{"entity_id":"person.lea","state":"home","attributes":{"friendly_name":"Léa"}},
{"entity_id":"binary_sensor.door","state":"on","attributes":{"device_class":"door","friendly_name":"Porte d'entrée"}},
{"entity_id":"sensor.secret","state":"42","attributes":{"friendly_name":"Not chosen"}},
{"entity_id":"todo.courses","state":"2","attributes":{"friendly_name":"Courses"}}]`))
		case r.Method == "POST" && r.URL.Path == "/api/services/todo/get_items" && r.URL.RawQuery == "return_response":
			f.todos.Add(1)
			if f.failTodo.Load() {
				http.Error(w, "boom", 500)
				return
			}
			var in struct {
				EntityID []string `json:"entity_id"`
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.EntityID) != 1 || in.EntityID[0] != "todo.courses" {
				http.Error(w, "bad body", 400)
				return
			}
			items := []string{`{"summary":"Lait","status":"completed"}`}
			for i := range 9 {
				items = append(items, fmt.Sprintf(`{"summary":"Article %d","status":"needs_action"}`, i))
			}
			fmt.Fprintf(w, `{"changed_states":[],"service_response":{"todo.courses":{"items":[%s]}}}`, strings.Join(items, ","))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHomeAssistant(t *testing.T) {
	sch := loadSchema(t)
	ctx := context.Background()
	fake := &homeAssistantServer{}
	srv := fake.server(t)
	s, m, clk := newTestService(t, Options{})
	entities := "sensor.power = Consommation\nperson.lea\nbinary_sensor.door\nsensor.missing\ntodo.courses"
	m.Configure(ctx, true, settings("ha", true, "ha_url", srv.URL+"/some/path", "ha_token", haToken, "ha_entities", entities, "tonight", false))
	if err := m.Check(ctx); err != nil {
		t.Fatal(err)
	}
	sc, err := s.Scene(ctx, alice, "fr")
	if err != nil {
		t.Fatal(err)
	}
	valid(t, sch, sc)
	if sc.RefreshS != refreshLive || len(sc.Cards) != 2 {
		t.Fatalf("refresh %d, cards %+v", sc.RefreshS, sc.Cards)
	}
	ent := sc.Cards[0].(*EntitiesCard)
	want := []EntityItem{
		{Label: "Consommation", Value: "1,2 kW", Icon: "zap"},
		{Label: "Léa", Value: "À la maison", Icon: "user", Tone: "good"},
		{Label: "Porte d'entrée", Value: "Ouverte", Icon: "door-open", Tone: "warning"},
	}
	if fmt.Sprint(ent.Items) != fmt.Sprint(want) {
		t.Fatalf("entities %+v", ent.Items)
	}
	tasks := sc.Cards[1].(*TasksCard)
	if tasks.Title != "Courses" || len(tasks.Items) != 8 || tasks.More != 2 || tasks.Items[0].Done || tasks.Items[0].Text != "Article 0" {
		t.Fatalf("tasks %+v", tasks)
	}
	// English values for an English account.
	clk.add(31 * time.Second)
	sc, _ = s.Scene(ctx, alice, "en-GB")
	if v := sc.Cards[0].(*EntitiesCard).Items[0].Value; v != "1.2 kW" {
		t.Fatalf("en value %q", v)
	}

	// Read again after 30 s only.
	n := fake.states.Load()
	_, _ = s.Scene(ctx, alice, "fr")
	_, _ = s.Scene(ctx, bob, "fr")
	if fake.states.Load() != n {
		t.Fatal("read again within 30 s")
	}
	clk.add(31 * time.Second)
	_, _ = s.Scene(ctx, alice, "fr")
	if fake.states.Load() != n+1 {
		t.Fatal("not read again after 30 s")
	}

	// A list that cannot be read drops its card only.
	fake.failTodo.Store(true)
	clk.add(31 * time.Second)
	sc, _ = s.Scene(ctx, alice, "fr")
	if len(sc.Cards) != 1 || sc.Cards[0].(*EntitiesCard) == nil {
		t.Fatalf("cards %+v", sc.Cards)
	}

	// A wrong token: no Home Assistant card, the scene still answers, Check says why.
	m.Configure(ctx, true, settings("ha", true, "ha_url", srv.URL, "ha_token", "wrong", "ha_entities", entities, "tonight", false))
	sc, err = s.Scene(ctx, alice, "fr")
	if err != nil || len(sc.Cards) != 0 {
		t.Fatalf("cards %+v, %v", sc.Cards, err)
	}
	if err := m.Check(ctx); err == nil || !strings.Contains(err.Error(), "jeton") {
		t.Fatalf("check: %v", err)
	}
}

// The module reaches the configured host and no other: the exception is not
// a way into the rest of the local network.
func TestHomeAssistantOnlyItsHost(t *testing.T) {
	ctx := context.Background()
	fake := &homeAssistantServer{}
	srv := fake.server(t)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("other host reached") }))
	defer other.Close()
	s, m, _ := newTestService(t, Options{})
	m.Configure(ctx, true, settings("ha", true, "ha_url", srv.URL, "ha_token", haToken, "ha_entities", "sensor.power"))
	_, err := s.ha.client.Get(ctx, other.URL+"/api/states", nil)
	if !errors.Is(err, outbound.ErrHostNotAllowed) {
		t.Fatalf("got %v", err)
	}
	// Link-local addresses (cloud metadata) stay refused, even configured.
	m.Configure(ctx, true, settings("ha", true, "ha_url", "http://169.254.169.254", "ha_token", haToken, "ha_entities", "sensor.power"))
	if _, err := s.ha.client.Get(ctx, "http://169.254.169.254/api/states", nil); !errors.Is(err, outbound.ErrPrivateAddress) {
		t.Fatalf("link-local: %v", err)
	}
}

func TestSettingsProblems(t *testing.T) {
	ctx := context.Background()
	_, m, _ := newTestService(t, Options{})
	m.Configure(ctx, true, settings("night_from", "25:00", "ha_url", "ftp://x", "ha_entities", "pas une entité\nsensor.ok"))
	err := m.Check(ctx)
	if err == nil || !strings.Contains(err.Error(), "HH:MM") || !strings.Contains(err.Error(), "http://") || !strings.Contains(err.Error(), "pas une entité") {
		t.Fatalf("check: %v", err)
	}
	c := parseConfig(settings("night_from", "7:30", "ha_entities", "sensor.a=Un, sensor.b ; todo.c"))
	if c.night == nil || c.night.From != "07:30" || len(c.entities) != 3 || c.entities[0].Label != "Un" || c.entities[2].ID != "todo.c" {
		t.Fatalf("%+v", c)
	}
	// Home Assistant on without its address: set-up needed, not an error.
	m.Configure(ctx, true, settings("ha", true))
	if err := m.Check(ctx); err == nil || !strings.Contains(err.Error(), "adresse") {
		t.Fatalf("check: %v", err)
	}
}

func TestValues(t *testing.T) {
	cases := []struct {
		id, state, class, unit, lang, want string
	}{
		{"sensor.t", "21.46", "temperature", "°C", "fr", "21,5 °C"},
		{"sensor.t", "21.0", "temperature", "°C", "en", "21 °C"},
		{"sensor.p", "850", "power", "W", "fr", "850 W"},
		{"sensor.e", "15320", "energy", "Wh", "fr", "15,3 kWh"},
		{"sensor.x", "unavailable", "", "", "fr", "—"},
		{"person.a", "not_home", "", "", "fr", "Absent"},
		{"person.a", "Bureau", "", "", "fr", "Bureau"},
		{"lock.front", "unlocked", "", "", "en", "Unlocked"},
		{"binary_sensor.m", "off", "motion", "", "fr", "Rien"},
	}
	for _, c := range cases {
		st := haState{EntityID: c.id, State: c.state, Attributes: map[string]any{"device_class": c.class, "unit_of_measurement": c.unit}}
		if got := entityItem(entityRef{ID: c.id}, st, c.lang).Value; got != c.want {
			t.Errorf("%s %s: %q, want %q", c.id, c.state, got, c.want)
		}
	}
}
