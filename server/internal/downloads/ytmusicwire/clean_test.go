package ytmusicwire

import "testing"

func TestItemClean(t *testing.T) {
	for _, c := range []struct {
		in        Item
		img, link bool
	}{
		{Item{Image: "https://lh3.googleusercontent.com/abc=w544", Link: "https://music.youtube.com/watch?v=abcdefghijk"}, true, true},
		{Item{Image: "https://i.ytimg.com/vi/x/hqdefault.jpg", Link: "https://music.youtube.com/browse/MPREb_x"}, true, true},
		{Item{Image: "https://yt3.ggpht.com/a", Link: "https://www.youtube.com/playlist?list=PL1"}, true, true},
		{Item{Image: "http://i.ytimg.com/vi/x/a.jpg", Link: "http://music.youtube.com/watch?v=x"}, false, false},
		{Item{Image: "https://evil.example/a.png", Link: "https://evil.example/"}, false, false},
		{Item{Image: "https://ytimg.com.evil.example/a", Link: "javascript:alert(1)"}, false, false},
		{Item{Image: "https://i.ytimg.com:8080/a", Link: "https://youtu.be/x"}, false, true},
	} {
		it := c.in
		it.Clean()
		if (it.Image != "") != c.img || (it.Link != "") != c.link {
			t.Errorf("%+v cleaned to %+v", c.in, it)
		}
	}
	p := Page{Item: Item{Image: "https://evil.example/a"}, Tracks: []Item{{Link: "https://evil.example/"}},
		Shelves: []Shelf{{Items: []Item{{Image: "https://evil.example/b"}}}}}
	p.Clean()
	if p.Image != "" || p.Tracks[0].Link != "" || p.Shelves[0].Items[0].Image != "" {
		t.Errorf("page not cleaned: %+v", p)
	}
}
