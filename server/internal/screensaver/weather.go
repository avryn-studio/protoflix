package screensaver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/outbound"
)

// Open-Meteo: free, without an account.
const (
	geoHost      = "geocoding-api.open-meteo.com"
	forecastHost = "api.open-meteo.com"
	weatherTTL   = 15 * time.Minute
	weatherRetry = time.Minute // after an error, before asking again
	hoursShown   = 4
)

// WeatherCard is the « weather » card.
type WeatherCard struct {
	Kind  string        `json:"kind"`
	Place string        `json:"place"`
	Now   Conditions    `json:"now"`
	Today *WeatherToday `json:"today,omitempty"`
	Hours []WeatherHour `json:"hours,omitempty"`
}

// Conditions now.
type Conditions struct {
	TempC float64 `json:"temp_c"`
	Code  int     `json:"code"`
	IsDay *bool   `json:"is_day,omitempty"`
}

// WeatherToday sums up the day.
type WeatherToday struct {
	MinC    *float64 `json:"min_c,omitempty"`
	MaxC    *float64 `json:"max_c,omitempty"`
	RainMm  *float64 `json:"rain_mm,omitempty"`
	Sunrise string   `json:"sunrise,omitempty"`
	Sunset  string   `json:"sunset,omitempty"`
}

// WeatherHour is a coming hour.
type WeatherHour struct {
	At    string  `json:"at"`
	TempC float64 `json:"temp_c"`
	Code  int     `json:"code"`
}

// place is a city found by the geocoding, kept for as long as the server runs.
type place struct {
	Name     string
	Lat, Lon float64 // already rounded to 0.1°
}

type weather struct {
	http                *outbound.Client
	geoURL, forecastURL string
	now                 func() time.Time

	mu       sync.Mutex
	places   map[string]place // city setting → place
	last     *WeatherCard
	lastKey  string
	lastAt   time.Time
	failedAt time.Time
	failKey  string
	failErr  error
}

func newWeather(o Options) *weather {
	w := &weather{http: o.Weather, geoURL: o.GeoURL, forecastURL: o.ForecastURL, now: o.Now, places: map[string]place{}}
	if w.http == nil {
		w.http = outbound.New(outbound.Options{Hosts: []string{geoHost, forecastHost}, Timeout: 10 * time.Second, MaxBody: 1 << 20})
	}
	if w.geoURL == "" {
		w.geoURL = "https://" + geoHost + "/v1/search"
	}
	if w.forecastURL == "" {
		w.forecastURL = "https://" + forecastHost + "/v1/forecast"
	}
	return w
}

// forget drops the cached forecast (module off or weather off).
func (w *weather) forget() {
	w.mu.Lock()
	w.last, w.lastKey, w.failKey, w.failErr = nil, "", "", nil
	w.mu.Unlock()
}

// card returns the weather of the city, from the cache when it is recent.
func (w *weather) card(ctx context.Context, city string) (*WeatherCard, error) {
	w.mu.Lock()
	defer w.mu.Unlock() // one call at a time: two TVs asking together make one request
	now := w.now()
	key := strings.ToLower(city)
	if w.last != nil && w.lastKey == key && now.Sub(w.lastAt) < weatherTTL {
		return w.last, nil
	}
	if w.failKey == key && now.Sub(w.failedAt) < weatherRetry {
		return nil, w.failErr
	}
	c, err := w.fetch(ctx, city)
	if err != nil {
		w.failKey, w.failedAt, w.failErr = key, now, err
		return nil, err
	}
	w.last, w.lastKey, w.lastAt, w.failKey = c, key, now, ""
	return c, nil
}

// place finds the city, once.
func (w *weather) place(ctx context.Context, city string) (place, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.placeLocked(ctx, city)
}

func (w *weather) placeLocked(ctx context.Context, city string) (place, error) {
	key := strings.ToLower(city)
	if p, ok := w.places[key]; ok {
		return p, nil
	}
	name, hints := splitCity(city)
	q := url.Values{"name": {name}, "count": {"20"}, "language": {"fr"}, "format": {"json"}}
	var out struct {
		Results []struct {
			Name      string   `json:"name"`
			Latitude  float64  `json:"latitude"`
			Longitude float64  `json:"longitude"`
			Country   string   `json:"country"`
			Admin1    string   `json:"admin1"`
			Admin2    string   `json:"admin2"`
			Admin3    string   `json:"admin3"`
			Postcodes []string `json:"postcodes"`
		} `json:"results"`
	}
	if err := w.getJSON(ctx, w.geoURL+"?"+q.Encode(), &out); err != nil {
		return place{}, err
	}
	for _, r := range out.Results {
		where := strings.ToLower(strings.Join(append([]string{r.Country, r.Admin1, r.Admin2, r.Admin3}, r.Postcodes...), " "))
		ok := true
		for _, h := range hints {
			ok = ok && strings.Contains(where, h)
		}
		if !ok {
			continue
		}
		p := place{Name: clip(r.Name, 60), Lat: round1(r.Latitude), Lon: round1(r.Longitude)}
		w.places[key] = p
		return p, nil
	}
	return place{}, fmt.Errorf("ville introuvable : %s", city)
}

func (w *weather) fetch(ctx context.Context, city string) (*WeatherCard, error) {
	p, err := w.placeLocked(ctx, city)
	if err != nil {
		return nil, err
	}
	q := url.Values{
		"latitude":      {strconv.FormatFloat(p.Lat, 'f', 1, 64)},
		"longitude":     {strconv.FormatFloat(p.Lon, 'f', 1, 64)},
		"current":       {"temperature_2m,weather_code,is_day"},
		"hourly":        {"temperature_2m,weather_code"},
		"daily":         {"temperature_2m_min,temperature_2m_max,precipitation_sum,sunrise,sunset"},
		"timezone":      {"auto"},
		"forecast_days": {"2"},
	}
	var f forecast
	if err := w.getJSON(ctx, w.forecastURL+"?"+q.Encode(), &f); err != nil {
		return nil, err
	}
	return f.card(p.Name)
}

func (w *weather) getJSON(ctx context.Context, u string, v any) error {
	resp, err := w.http.Get(ctx, u, nil)
	if err != nil {
		return err
	}
	if resp.Status != 200 {
		return fmt.Errorf("Open-Meteo a répondu %d", resp.Status)
	}
	if err := json.Unmarshal(resp.Body, v); err != nil {
		return fmt.Errorf("Open-Meteo : réponse illisible : %w", err)
	}
	return nil
}

// forecast is Open-Meteo's answer. Times are the place's own (timezone=auto),
// written "2026-11-10T14:15": compared as text, they need no time zone.
type forecast struct {
	Current *struct {
		Time        string   `json:"time"`
		Temperature *float64 `json:"temperature_2m"`
		Code        *int     `json:"weather_code"`
		IsDay       *int     `json:"is_day"`
	} `json:"current"`
	Hourly struct {
		Time        []string   `json:"time"`
		Temperature []*float64 `json:"temperature_2m"`
		Code        []*int     `json:"weather_code"`
	} `json:"hourly"`
	Daily struct {
		Min     []*float64 `json:"temperature_2m_min"`
		Max     []*float64 `json:"temperature_2m_max"`
		Rain    []*float64 `json:"precipitation_sum"`
		Sunrise []string   `json:"sunrise"`
		Sunset  []string   `json:"sunset"`
	} `json:"daily"`
}

func (f forecast) card(name string) (*WeatherCard, error) {
	if f.Current == nil || f.Current.Temperature == nil || f.Current.Code == nil || !wmo(*f.Current.Code) {
		return nil, errors.New("Open-Meteo : pas de conditions actuelles")
	}
	c := &WeatherCard{Kind: "weather", Place: name, Now: Conditions{TempC: round1(*f.Current.Temperature), Code: *f.Current.Code}}
	if f.Current.IsDay != nil {
		day := *f.Current.IsDay == 1
		c.Now.IsDay = &day
	}
	t := &WeatherToday{}
	t.MinC, t.MaxC = first(f.Daily.Min), first(f.Daily.Max)
	if r := first(f.Daily.Rain); r != nil && *r >= 0 {
		t.RainMm = r
	}
	if len(f.Daily.Sunrise) > 0 {
		t.Sunrise = clock(f.Daily.Sunrise[0])
	}
	if len(f.Daily.Sunset) > 0 {
		t.Sunset = clock(f.Daily.Sunset[0])
	}
	if t.MinC != nil || t.MaxC != nil || t.RainMm != nil || t.Sunrise != "" || t.Sunset != "" {
		c.Today = t
	}
	// The coming hours, every three hours: 15:00, 18:00, 21:00…
	for i, at := range f.Hourly.Time {
		if len(c.Hours) == hoursShown {
			break
		}
		hm := clock(at)
		if at <= f.Current.Time || hm == "" || hm[3:] != "00" || (int(hm[0]-'0')*10+int(hm[1]-'0'))%3 != 0 {
			continue
		}
		if i >= len(f.Hourly.Temperature) || i >= len(f.Hourly.Code) || f.Hourly.Temperature[i] == nil || f.Hourly.Code[i] == nil || !wmo(*f.Hourly.Code[i]) {
			continue
		}
		c.Hours = append(c.Hours, WeatherHour{At: hm, TempC: round1(*f.Hourly.Temperature[i]), Code: *f.Hourly.Code[i]})
	}
	return c, nil
}

// splitCity separates the name from what tells it apart: « Valence, Espagne »,
// « Laguiole (12210 Aveyron) ». Each word of the rest must be in the country,
// the regions or the postcodes of the place found.
func splitCity(city string) (string, []string) {
	i := strings.IndexAny(city, ",(")
	if i < 0 {
		return strings.TrimSpace(city), nil
	}
	rest := strings.ToLower(strings.NewReplacer("(", " ", ")", " ", ",", " ").Replace(city[i:]))
	return strings.TrimSpace(city[:i]), strings.Fields(rest)
}

// clock takes HH:MM out of "2026-11-10T07:41".
func clock(t string) string {
	_, hm, ok := strings.Cut(t, "T")
	if !ok || len(hm) < 5 || !hhmm.MatchString(hm[:5]) {
		return ""
	}
	return hm[:5]
}

func first(v []*float64) *float64 {
	if len(v) == 0 || v[0] == nil {
		return nil
	}
	r := round1(*v[0])
	return &r
}

func wmo(code int) bool { return code >= 0 && code <= 99 }

func round1(x float64) float64 { return math.Round(x*10) / 10 }
