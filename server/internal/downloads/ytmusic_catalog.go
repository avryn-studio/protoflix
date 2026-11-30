package downloads

import (
	"context"
	"errors"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/id"
)

// YouTubeMusic asks the YouTube Music module for the music page's catalogue
// (ADR 0051): ytmusicwire.MethodHome, MethodSearch or MethodPage.
func (s *Service) YouTubeMusic(ctx context.Context, method string, params, result any) error {
	m := s.ytmusicProgram()
	if m == nil {
		return errYTMusic
	}
	// Suggestions are drawn from some twenty calls to YouTube.
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	err := m.Call(ctx, method, params, result)
	if err == nil {
		cleanAnswer(result)
		return nil
	}
	var e *protocol.Error
	if errors.As(err, &e) {
		switch e.Code {
		case ytmusicwire.CodeBadLink, protocol.CodeBadRequest:
			return &Error{"ytmusic_bad_request", 400, e.Message}
		case ytmusicwire.CodeRefused:
			return &Error{"ytmusic_refused", 404, e.Message}
		case protocol.CodeUnknown: // a module before the call (ytmusic.link before 1.0.9)
			return &Error{"ytmusic_too_old", 501, "the YouTube Music module does not know this call yet: update it"}
		}
		return &Error{"ytmusic_failed", 502, "YouTube Music: " + e.Message}
	}
	return &Error{"ytmusic_failed", 502, "YouTube Music did not answer"}
}

// YouTubeMusicRunning says whether the YouTube Music module is there to ask.
func (s *Service) YouTubeMusicRunning() bool { return s.ytmusicProgram() != nil }

// cleanAnswer drops the pictures and links of an answer that are not
// YouTube's, over https, before clients make them an <img> or a link.
func cleanAnswer(result any) {
	switch r := result.(type) {
	case *ytmusicwire.Home:
		ytmusicwire.CleanShelves(r.Shelves)
	case *[]ytmusicwire.Shelf:
		ytmusicwire.CleanShelves(*r)
	case *ytmusicwire.Page:
		r.Clean()
	case *ytmusicwire.Radio:
		ytmusicwire.CleanItems(r.Items)
	}
}

// YouTubeWho names an account to the YouTube Music module: its pseudonym
// for the module (ADR 0030), and whether it is an administrator. A
// listener's own YouTube account, and the module's own one's
// suggestions, follow it (ADR 0059).
type YouTubeWho func(ctx context.Context, account id.ID) (viewer string, admin bool, err error)

// SetYouTubeWho gives the downloads the accounts' pseudonyms.
func (s *Service) SetYouTubeWho(f YouTubeWho) {
	s.mu.Lock()
	s.ytWho = f
	s.mu.Unlock()
}

// YouTubeViewer is the account's pseudonym for the module, "" when there is
// none to give: the module then shows it nothing of any account.
func (s *Service) YouTubeViewer(ctx context.Context, account id.ID) string {
	v, _ := s.youTubeWho(ctx, account)
	return v
}

func (s *Service) youTubeWho(ctx context.Context, account id.ID) (string, bool) {
	s.mu.RLock()
	f := s.ytWho
	s.mu.RUnlock()
	if f == nil || account == id.Nil {
		return "", false
	}
	v, admin, err := f(ctx, account)
	if err != nil {
		return "", false
	}
	return v, admin
}

// YouTubeLink acts on the account's own YouTube account (ADR 0059):
// ytmusicwire.LinkStatus, LinkStart, LinkCancel or LinkUnlink.
func (s *Service) YouTubeLink(ctx context.Context, account id.ID, action string) (ytmusicwire.LinkState, error) {
	var out ytmusicwire.LinkState
	viewer := s.YouTubeViewer(ctx, account)
	if viewer == "" {
		return out, &Error{"ytmusic_link_unavailable", 503, "the account cannot be named to the module"}
	}
	err := s.YouTubeMusic(ctx, ytmusicwire.MethodLink, ytmusicwire.LinkRequest{Viewer: viewer, Action: action}, &out)
	return out, err
}
