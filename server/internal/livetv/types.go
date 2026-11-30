// Package livetv serves live TV: sources (the Freebox first), channels, the
// programme guide, live streams repackaged for browsers, and the box's own
// recordings.
//
// Rights are checked here, on every call, from the identity.Principal:
// administration is admin-only; watching follows the account's remote
// access policy. Network calls (Freebox, XMLTV) and FFmpeg never run inside
// a database transaction.
package livetv

import (
	"time"

	"protoflix/server/internal/platform/id"
)

// Freebox source states.
const (
	StateAbsent   = "absent"   // no box answers on the server's LAN
	StateDetected = "detected" // a box answers; not paired
	StatePending  = "pending"  // waiting for the owner on the box's screen
	StateLinked   = "linked"   // paired
	StateDenied   = "denied"   // the owner refused, or the token was revoked
)

// Source kinds and the states of a playlist.
const (
	KindFreebox = "freebox"
	KindM3U     = "m3u"

	StateActive   = "active"   // playlist switched on
	StateDisabled = "disabled" // playlist switched off (kept, not shown)
)

// Channel scopes.
const (
	ScopeAll = "all"
	ScopeTNT = "tnt" // channel numbers 1 to 27: the national free DTT line-up
)

// tntMax is the last number of the national DTT line-up.
const tntMax = 27

// Source is the server's Freebox, as stored. The app token is sealed with
// secretbox; it is never returned by the API.
type Source struct {
	ID             id.ID
	Kind           string // KindFreebox or KindM3U
	Name           string // playlists: the admin's label
	URL            string // playlists: where the M3U is
	AllowLocal     bool   // playlists: may reach the local network (explicit admin choice)
	Host           string
	Model          string
	BoxUID         string
	State          string
	Scope          string
	EPG            bool
	PVR            bool
	XMLTVURL       string
	MaxStreams     int
	AppTokenSealed []byte
	LastSyncAt     time.Time // last channel import
	LastGuideAt    time.Time // last guide import
	LastError      string    // last background failure, for the admin
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Channel is a channel imported from a source.
type Channel struct {
	ID        id.ID
	SourceID  id.ID
	Number    int
	Name      string
	Service   string // stable key at the source (Freebox service id)
	Logo      string // playlists: logo URL (tvg-logo)
	Group     string // playlists: group-title
	GuideID   string // playlists: tvg-id, the XMLTV channel id
	Variants  []Variant
	UpdatedAt time.Time
}

// Variant is one stream of a channel.
type Variant struct {
	Quality string `json:"quality"`
	URL     string `json:"url"`
}

// Programme is one guide entry.
type Programme struct {
	ID          id.ID
	ChannelID   id.ID
	Start       time.Time
	End         time.Time
	Title       string
	Subtitle    string
	Description string
	Category    string
	Icon        string
}

// FreeboxStatus is the admin view of the Freebox.
type FreeboxStatus struct {
	State         string     `json:"state"`
	Host          string     `json:"host"`
	Model         string     `json:"model,omitempty"`
	Channels      int        `json:"channels"`
	ChannelsAll   int        `json:"channels_all"`
	ChannelsTNT   int        `json:"channels_tnt"`
	Scope         string     `json:"scope"`
	EPG           bool       `json:"epg"`
	PVR           bool       `json:"pvr"`
	XMLTVURL      string     `json:"xmltv_url"`
	MaxStreams    int        `json:"max_streams"`
	ActiveStreams int        `json:"active_streams"`
	LastSyncAt    *time.Time `json:"last_sync_at,omitempty"`
	LastGuideAt   *time.Time `json:"last_guide_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	// NotMultiposte names channels of the subscription that the box does not
	// share with other devices (known after the last import).
	NotMultiposte []string `json:"not_multiposte,omitempty"`
	// PairingExpiresAt is set while State is pending.
	PairingExpiresAt *time.Time `json:"pairing_expires_at,omitempty"`
}

// FreeboxUpdate changes the admin settings; nil fields stay.
type FreeboxUpdate struct {
	Scope      *string `json:"scope,omitempty"`
	EPG        *bool   `json:"epg,omitempty"`
	PVR        *bool   `json:"pvr,omitempty"`
	XMLTVURL   *string `json:"xmltv_url,omitempty"`
	MaxStreams *int    `json:"max_streams,omitempty"`
}

// ChannelView is a channel as viewers see it, with what is on now and next.
type ChannelView struct {
	ID      string `json:"id"`
	Number  int    `json:"number"`
	Name    string `json:"name"`
	Quality string `json:"quality"` // best variant this viewer gets
	Source  string `json:"source"`  // "freebox"
	// Category groups channels the way Free numbers them.
	Category string `json:"category"`
	// Group and SourceName: for playlist channels, their group and list.
	Group      string `json:"group,omitempty"`
	SourceName string `json:"source_name,omitempty"`
	// Logo is the URL of the channel's logo (white on transparent), if any.
	Logo string         `json:"logo,omitempty"`
	Now  *ProgrammeView `json:"now,omitempty"`
	Next *ProgrammeView `json:"next,omitempty"`
}

// ProgrammeView is a guide entry as returned by the API.
type ProgrammeView struct {
	ID          string    `json:"id"`
	ChannelID   string    `json:"channel_id"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	Title       string    `json:"title"`
	Subtitle    string    `json:"subtitle,omitempty"`
	Description string    `json:"description,omitempty"`
	Category    string    `json:"category,omitempty"`
	Icon        string    `json:"icon,omitempty"`
	// Image is Icon through the server, to load instead of it.
	Image string `json:"image,omitempty"`
}

// RecordingView is a box recording as returned by the API.
type RecordingView struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Subtitle string    `json:"subtitle,omitempty"`
	Channel  string    `json:"channel"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Size     int64     `json:"size"`
	State    string    `json:"state"`
}

// WatchInfo tells a player where the live stream is.
type WatchInfo struct {
	ChannelID string `json:"channel_id"`
	Playlist  string `json:"playlist"` // relative URL of the HLS playlist
	Quality   string `json:"quality"`
}
