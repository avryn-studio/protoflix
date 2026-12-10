package library

import (
	"context"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/platform/id"
)

// catalogEventEvery bounds the events of one library: a scan is many changes,
// and each event has clients read their lists again.
const catalogEventEvery = 5 * time.Second

// CatalogChanged tells those who may see a library that what it lists has
// changed. The first change goes out at once; those that follow within the
// period become one event at its end.
//
// The event only names the library: the client reads again, under its own rights
// and age limit, so nothing about a work reaches an account that may not see it.
func (s *Service) CatalogChanged(libraryID id.ID) {
	if s.changeHeard != nil {
		s.changeHeard(libraryID)
	}
	if s.bus == nil {
		return
	}
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	if s.changePending[libraryID] {
		return
	}
	wait := time.Until(s.changeLast[libraryID].Add(s.changeEvery))
	if wait <= 0 {
		s.changeLast[libraryID] = time.Now()
		go s.publishCatalog(libraryID)
		return
	}
	s.changePending[libraryID] = true
	time.AfterFunc(wait, func() {
		s.changeMu.Lock()
		delete(s.changePending, libraryID)
		s.changeLast[libraryID] = time.Now()
		s.changeMu.Unlock()
		s.publishCatalog(libraryID)
	})
}

// OnCatalogChange gives who is told of every change at once, before the event goes
// out and without its bound: what keeps counts of the catalogue forgets them there.
func (s *Service) OnCatalogChange(f func(libraryID id.ID)) { s.changeHeard = f }

// publishCatalog sends the event and, for administrators, the counts it changed.
func (s *Service) publishCatalog(libraryID id.ID) {
	if owner, err := s.store.OwnerOf(context.Background(), libraryID); err == nil && owner != nil {
		// Someone's own library: for them alone, not for administrators.
		s.bus.Publish("catalog", "changed", map[string]string{"library_id": id.Encode(id.Library, libraryID)}, events.Audience{Account: owner})
		return
	}
	s.bus.Publish("catalog", "changed", map[string]string{"library_id": id.Encode(id.Library, libraryID)}, events.Audience{Library: &libraryID})
	ctx := context.Background()
	if lib, err := s.store.GetLibrary(ctx, libraryID); err == nil { // else: deleted meanwhile
		s.publish(ctx, lib)
	}
}
