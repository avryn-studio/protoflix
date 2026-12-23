package app

import (
	"maps"
	"testing"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/notify"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/requests"
)

func TestRequestNotifications(t *testing.T) {
	who, item := id.New(), id.New()
	r := requests.Request{Ref: catalog.WorkRef{Kind: catalog.Series, TMDB: "7", Season: 2}, Title: "Dark", Year: 2017, State: requests.Refused}
	n := requestNews(requests.News{Kind: requests.NewRequest, Request: r, From: "Léa", Key: "k"})
	if n.Account != nil || n.Kind != notify.RequestNew || n.Params["from"] != "Léa" || !maps.Equal(n.Outside, map[string]string{"title": "Dark", "year": "2017", "season": "2"}) {
		t.Errorf("new: %+v", n)
	}
	n = requestNews(requests.News{Kind: requests.Answered, Account: who, Request: r, Key: "k"})
	if n.Account == nil || *n.Account != who || n.Kind != notify.RequestRefused || n.Outside != nil {
		t.Errorf("refused: %+v", n)
	}
	r.State, r.Ref.Season, r.Year = requests.Accepted, catalog.WholeWork, 0
	if n = requestNews(requests.News{Kind: requests.Answered, Account: who, Request: r, Key: "k"}); n.Kind != notify.RequestAccepted || !maps.Equal(n.Params, map[string]string{"title": "Dark"}) {
		t.Errorf("accepted: %+v", n)
	}
	if n = requestNews(requests.News{Kind: requests.TitleArrived, Account: who, Request: r, Item: item, Key: "k"}); n.Kind != notify.TitleArrived || n.Params["item"] != id.Encode(id.Item, item) || n.Outside != nil {
		t.Errorf("arrived: %+v", n)
	}
}
