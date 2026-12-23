package httpapi

import (
	"net/http"
	"os"
	"strconv"
	"strings"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

type catalogAPI struct {
	*authAPI
	svc   *catalog.Service
	cache *catalog.ArtworkCache
}

func (a *catalogAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/items", a.authed(a.handleList))
	mux.HandleFunc("GET /api/v1/items/facets", a.authed(a.handleFacets))
	mux.HandleFunc("GET /api/v1/items/{itemId}/previews/{versionId}/{sheet}", a.lent(pathItem, a.handlePreviewSheet))
	mux.HandleFunc("GET /api/v1/people/{personId}", a.authed(a.handlePerson))
	mux.HandleFunc("GET /api/v1/people/{personId}/photo", a.authed(a.handlePersonPhoto))
	mux.HandleFunc("GET /api/v1/collections", a.authed(a.handleCollections))
	mux.HandleFunc("GET /api/v1/collections/{collectionId}", a.authed(a.handleCollection))
	mux.HandleFunc("GET /api/v1/collections/{collectionId}/artwork/{kind}", a.authed(a.handleCollectionArtwork))
	mux.HandleFunc("GET /api/v1/collections/{collectionId}/parts/{partId}/poster", a.authed(a.handleSagaPartPoster))
	mux.HandleFunc("GET /api/v1/items/{itemId}", a.lent(pathItem, a.handleGet))
	mux.HandleFunc("GET /api/v1/items/{itemId}/trailers/{trailerId}/file", a.authed(a.handleTrailerFile))
	mux.HandleFunc("GET /api/v1/items/{itemId}/children", a.lent(pathItem, a.handleChildren))
	mux.HandleFunc("GET /api/v1/artwork/{artworkId}", a.authed(a.handleArtwork))
	mux.HandleFunc("GET /api/v1/admin/catalog/review", a.authed(a.handleReview))
	mux.HandleFunc("POST /api/v1/admin/items/{itemId}/match", a.authed(a.handleMatch))
	mux.HandleFunc("GET /api/v1/admin/metadata/search", a.authed(a.handleProviderSearch))
	mux.HandleFunc("GET /api/v1/admin/metadata/image", a.authed(a.handleProviderImage))
	mux.HandleFunc("GET /api/v1/admin/items/{itemId}/images", a.authed(a.handleItemImages))
	mux.HandleFunc("PUT /api/v1/admin/items/{itemId}/artwork/{kind}", a.authed(a.handleChooseArtwork))
	mux.HandleFunc("DELETE /api/v1/admin/items/{itemId}/artwork/{kind}", a.authed(a.handleResetArtwork))
	mux.HandleFunc("DELETE /api/v1/admin/catalog/review/{itemId}", a.authed(a.handleDismiss))
	mux.HandleFunc("PATCH /api/v1/admin/items/{itemId}", a.authed(a.handleCorrect))
	mux.HandleFunc("PUT /api/v1/admin/items/{itemId}/card", a.authed(a.handleCard(false)))
	mux.HandleFunc("DELETE /api/v1/admin/items/{itemId}/card", a.authed(a.handleCard(true)))
	mux.HandleFunc("DELETE /api/v1/admin/items/{itemId}", a.authed(a.handleDelete))
	mux.HandleFunc("GET /api/v1/search", a.authed(a.handleSearch))
	mux.HandleFunc("GET /api/v1/me/continue", a.authed(a.handleContinue))
	mux.HandleFunc("GET /api/v1/me/list", a.authed(a.handleMyList))
	mux.HandleFunc("PUT /api/v1/me/list/{itemId}", a.authed(a.handleListAdd))
	mux.HandleFunc("DELETE /api/v1/me/list/{itemId}", a.authed(a.handleListRemove))
	mux.HandleFunc("GET /api/v1/me/wishes", a.authed(a.handleWishes))
	mux.HandleFunc("PUT /api/v1/me/wishes", a.authed(a.handleWishAdd))
	mux.HandleFunc("DELETE /api/v1/me/wishes/{wishId}", a.authed(a.handleWishRemove))
	mux.HandleFunc("GET /api/v1/me/history", a.authed(a.handleHistory))
	mux.HandleFunc("DELETE /api/v1/me/history", a.authed(a.handleClearHistory))
	mux.HandleFunc("DELETE /api/v1/me/history/{entryId}", a.authed(a.handleRemoveFromHistory))
}

// limitOf reads an optional limit; ok is false once it has answered.
func limitOf(w http.ResponseWriter, r *http.Request) (int, bool) {
	s := r.URL.Query().Get("limit")
	if s == "" {
		return 0, true
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 200 {
		writeProblem(w, r, badRequest("limit must be between 1 and 200"))
		return 0, false
	}
	return n, true
}

func (a *catalogAPI) handleContinue(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit, ok := limitOf(w, r)
	if !ok {
		return
	}
	list, err := a.svc.Continue(r.Context(), p, limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *catalogAPI) handleMyList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit, ok := limitOf(w, r)
	if !ok {
		return
	}
	page, err := a.svc.MyList(r.Context(), p, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *catalogAPI) handleListAdd(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	if err := a.svc.AddToList(r.Context(), p, itemID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *catalogAPI) handleListRemove(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	if err := a.svc.RemoveFromList(r.Context(), p, itemID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *catalogAPI) handleWishes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.Wishes(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

// handleWishAdd keeps a saga's missing work in the account's wishes.
func (a *catalogAPI) handleWishAdd(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		CollectionID string `json:"collection_id"`
		PartID       string `json:"part_id"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	cid, err := id.Decode(id.Collection, in.CollectionID)
	if err != nil || in.PartID == "" || len(in.PartID) > 32 {
		writeProblem(w, r, badRequest("collection_id and part_id are required"))
		return
	}
	if err := a.svc.AddWish(r.Context(), p, cid, in.PartID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *catalogAPI) handleWishRemove(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := a.svc.RemoveWish(r.Context(), p, r.PathValue("wishId")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *catalogAPI) handleHistory(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit, ok := limitOf(w, r)
	if !ok {
		return
	}
	page, err := a.svc.History(r.Context(), p, r.URL.Query().Get("cursor"), limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *catalogAPI) handleClearHistory(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := a.svc.ClearHistory(r.Context(), p); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *catalogAPI) handleRemoveFromHistory(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	entryID, ok := pathID(w, r, "entryId", id.HistoryEntry)
	if !ok {
		return
	}
	if err := a.svc.RemoveFromHistory(r.Context(), p, entryID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *catalogAPI) handleSearch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v := r.URL.Query()
	limit := 0
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 200 {
			writeProblem(w, r, badRequest("limit must be between 1 and 200"))
			return
		}
		limit = n
	}
	page, err := a.svc.Search(r.Context(), p, v.Get("q"), v.Get("cursor"), limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *catalogAPI) handleCorrect(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	var in catalog.Correction
	if !decodeJSON(w, r, &in) {
		return
	}
	d, err := a.svc.Correct(r.Context(), p, itemID, in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// handleCard makes a work held twice the one its card shows, or goes back
// to the automatic choice (admin, V2).
func (a *catalogAPI) handleCard(auto bool) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		itemID, ok := pathID(w, r, "itemId", id.Item)
		if !ok {
			return
		}
		if err := a.svc.ChooseCard(r.Context(), p, itemID, auto); err != nil {
			a.writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleDelete removes a film from the disk (admin), confirmed by
// X-Confirm-Delete: item.
func (a *catalogAPI) handleDelete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	if err := a.svc.Delete(r.Context(), p, itemID, r.Header.Get("X-Confirm-Delete")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *catalogAPI) handleArtwork(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	artID, ok := pathID(w, r, "artworkId", id.Artwork)
	if !ok {
		return
	}
	width, valid := catalog.ParseWidth(r.URL.Query().Get("w"))
	if !valid {
		writeProblem(w, r, badRequest("w: 360, 720, 1440 or 2880"))
		return
	}
	img, err := a.svc.ArtworkAt(r.Context(), p, a.cache, artID, width)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.serveImage(w, r, img)
}

func (a *catalogAPI) handleProviderSearch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v := r.URL.Query()
	year := 0
	if s := v.Get("year"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1880 || n > 2200 {
			writeProblem(w, r, badRequest("year: 1880 to 2200"))
			return
		}
		year = n
	}
	list, err := a.svc.SearchProvider(r.Context(), p, catalog.Kind(v.Get("kind")), v.Get("q"), year)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *catalogAPI) handleProviderImage(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v := r.URL.Query()
	width, valid := catalog.ParseWidth(v.Get("w"))
	if !valid {
		writeProblem(w, r, badRequest("w: 360, 720, 1440 or 2880"))
		return
	}
	img, err := a.svc.ProviderImage(r.Context(), p, a.cache, v.Get("provider"), v.Get("path"), v.Get("kind"), width)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.serveImage(w, r, img)
}

func (a *catalogAPI) handleItemImages(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	list, err := a.svc.ItemImages(r.Context(), p, itemID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *catalogAPI) handleChooseArtwork(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	var in struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	d, err := a.svc.ChooseArtwork(r.Context(), p, itemID, r.PathValue("kind"), in.Path)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *catalogAPI) handleResetArtwork(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	d, err := a.svc.ResetArtwork(r.Context(), p, itemID, r.PathValue("kind"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *catalogAPI) handleDismiss(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	d, err := a.svc.Dismiss(r.Context(), p, itemID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// serveImage answers with an image already checked for rights.
func (a *catalogAPI) serveImage(w http.ResponseWriter, r *http.Request, img catalog.Image) {
	f, err := os.Open(img.Path)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	// Private: the image is served after a rights check. It never changes
	// for a given id, so clients may keep it.
	w.Header().Set("Content-Type", img.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=604800, immutable")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (a *catalogAPI) handleReview(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	entries, err := a.svc.Review(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": entries})
}

func (a *catalogAPI) handleMatch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	var in struct {
		Provider   string `json:"provider"`
		ExternalID string `json:"external_id"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Provider != "tmdb" || in.ExternalID == "" || len(in.ExternalID) > 32 {
		writeProblem(w, r, badRequest("provider must be tmdb and external_id a TMDB id"))
		return
	}
	d, err := a.svc.Choose(r.Context(), p, itemID, in.Provider, in.ExternalID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// listFilters reads what narrows a list; ok is false once it has answered.
func listFilters(w http.ResponseWriter, r *http.Request) (q catalog.Query, ok bool) {
	v := r.URL.Query()
	q = catalog.Query{Kind: catalog.Kind(v.Get("kind")), Genre: v.Get("genre"), Quality: v.Get("quality"), Text: v.Get("q")}
	for name, year := range map[string]*int{"year_min": &q.YearMin, "year_max": &q.YearMax} {
		if s := v.Get(name); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || n < 1 || n > 9999 {
				writeProblem(w, r, badRequest(name+" must be a year"))
				return q, false
			}
			*year = n
		}
	}
	if s := v.Get("library_id"); s != "" {
		parts := strings.Split(s, ",")
		if len(parts) > 20 {
			writeProblem(w, r, badRequest("library_id: 20 at most"))
			return q, false
		}
		for _, part := range parts {
			lib, err := id.Decode(id.Library, part)
			if err != nil {
				writeProblem(w, r, badRequest("malformed library_id"))
				return q, false
			}
			q.Libraries = append(q.Libraries, lib)
		}
	}
	// origin: mine, shared, or a link's id (ADR 0050).
	if s := v.Get("origin"); s != "" {
		if s != catalog.OriginMine && s != catalog.OriginShared {
			if _, err := id.Decode(id.Link, s); err != nil {
				writeProblem(w, r, badRequest("origin: mine, shared or a link id"))
				return q, false
			}
		}
		q.Origin = s
	}
	if s := v.Get("person_id"); s != "" {
		pid, err := id.Decode(id.Person, s)
		if err != nil {
			writeProblem(w, r, badRequest("malformed person_id"))
			return q, false
		}
		q.Person = &pid
	}
	if s := v.Get("collection_id"); s != "" {
		cid, err := id.Decode(id.Collection, s)
		if err != nil {
			writeProblem(w, r, badRequest("malformed collection_id"))
			return q, false
		}
		q.Saga = &cid
	}
	return q, true
}

func (a *catalogAPI) handlePreviewSheet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	versionID, ok := pathID(w, r, "versionId", id.Version)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("sheet"))
	if err != nil {
		writeProblem(w, r, badRequest("sheet: a number from 1"))
		return
	}
	img, err := a.svc.PreviewSheet(r.Context(), p, itemID, versionID, n)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.serveImage(w, r, img)
}

func (a *catalogAPI) handlePerson(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	personID, ok := pathID(w, r, "personId", id.Person)
	if !ok {
		return
	}
	person, err := a.svc.GetPerson(r.Context(), p, personID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, person)
}

func (a *catalogAPI) handlePersonPhoto(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	personID, ok := pathID(w, r, "personId", id.Person)
	if !ok {
		return
	}
	width, valid := catalog.ParseWidth(r.URL.Query().Get("w"))
	if !valid {
		writeProblem(w, r, badRequest("w: 360, 720, 1440 or 2880"))
		return
	}
	img, err := a.svc.PersonPhoto(r.Context(), p, a.cache, personID, width)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.serveImage(w, r, img)
}

func (a *catalogAPI) handleCollections(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	q, ok := listFilters(w, r)
	if !ok {
		return
	}
	list, err := a.svc.Collections(r.Context(), p, catalog.Query{Libraries: q.Libraries})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *catalogAPI) handleCollection(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	collectionID, ok := pathID(w, r, "collectionId", id.Collection)
	if !ok {
		return
	}
	c, err := a.svc.GetCollection(r.Context(), p, collectionID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (a *catalogAPI) handleCollectionArtwork(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	collectionID, ok := pathID(w, r, "collectionId", id.Collection)
	if !ok {
		return
	}
	width, valid := catalog.ParseWidth(r.URL.Query().Get("w"))
	if !valid {
		writeProblem(w, r, badRequest("w: 360, 720, 1440 or 2880"))
		return
	}
	img, err := a.svc.CollectionArtwork(r.Context(), p, a.cache, collectionID, r.PathValue("kind"), width)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.serveImage(w, r, img)
}

func (a *catalogAPI) handleSagaPartPoster(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	collectionID, ok := pathID(w, r, "collectionId", id.Collection)
	if !ok {
		return
	}
	width, valid := catalog.ParseWidth(r.URL.Query().Get("w"))
	if !valid {
		writeProblem(w, r, badRequest("w: 360, 720, 1440 or 2880"))
		return
	}
	img, err := a.svc.SagaPartPoster(r.Context(), p, a.cache, collectionID, r.PathValue("partId"), width)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.serveImage(w, r, img)
}

func (a *catalogAPI) handleFacets(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	q, ok := listFilters(w, r)
	if !ok {
		return
	}
	facets, err := a.svc.Facets(r.Context(), p, q)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, facets)
}

func (a *catalogAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	q, ok := listFilters(w, r)
	if !ok {
		return
	}
	v := r.URL.Query()
	q.Sort, q.Cursor = v.Get("sort"), v.Get("cursor")
	if s := v.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 200 {
			writeProblem(w, r, badRequest("limit must be between 1 and 200"))
			return
		}
		q.Limit = n
	}
	page, err := a.svc.List(r.Context(), p, q)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *catalogAPI) handleGet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	d, err := a.svc.Get(r.Context(), p, itemID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *catalogAPI) handleChildren(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	page, err := a.svc.Children(r.Context(), p, itemID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}
