// Package transfer is the port of download clients the administrator already runs,
// such as qBittorrent or Transmission (ADR 0024). The server hands over a magnet and
// waits; the client joins the network, not the server. Files are then read from a
// folder the administrator names, never from a path a program chooses. Both sides of
// the module protocol are here.
package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"protoflix/server/internal/modules/protocol"
)

// The calls a client module answers.
const (
	MethodAdd    = "transfer.add"
	MethodStatus = "transfer.status"
)

// File is relative to the client's download folder.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// Status is what the client says of a torrent.
type Status struct {
	Ref   string  `json:"ref,omitempty"`
	Name  string  `json:"name"`
	Size  int64   `json:"size"`
	Ratio float64 `json:"ratio"`
	Peers int     `json:"peers"`
	Rate  int64   `json:"rate"`
	// Missing: the client does not list this torrent.
	Missing bool `json:"missing,omitempty"`
	// Done: everything is on disk, in its final place, in Files.
	Done  bool   `json:"done"`
	Files []File `json:"files,omitempty"`
}

// Provider is a download client. Add may be called again for the same magnet.
type Provider interface {
	Add(ctx context.Context, magnet string) (Status, error)
	Status(ctx context.Context, ref string) (Status, error)
}

// Error is a refusal with a stable code.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// Codes.
const (
	CodeRefused     = "client_refused"     // this request will not work
	CodeUnavailable = "client_unavailable" // try again later
)

// CodeOf returns the code of a provider error ("" for other errors).
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

const (
	callLimit = 60 * time.Second // a wedged program must not hold a job
	maxRef    = 160              // kept with the download, after the client's name
	maxFiles  = 10000
	maxPath   = 4096
)

// Caller reaches the running program.
type Caller func(ctx context.Context, method string, params, result any) error

// Remote is the server's side.
type Remote struct{ Call Caller }

var _ Provider = Remote{}

func (r Remote) call(ctx context.Context, method string, params any) (Status, error) {
	limited, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	var st Status
	err := r.Call(limited, method, params, &st)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return Status{}, ctx.Err()
	default:
		var e *protocol.Error
		if errors.As(err, &e) && slices.Contains([]string{CodeRefused, CodeUnavailable}, e.Code) {
			return Status{}, &Error{Code: e.Code, Msg: protocol.Text(e.Message)}
		}
		return Status{}, &Error{Code: CodeUnavailable, Msg: "Le module du client de téléchargement ne répond pas."}
	}
	too := len(st.Ref) > maxRef || len(st.Files) > maxFiles
	for _, f := range st.Files {
		too = too || len(f.Path) > maxPath || f.Size < 0
	}
	if too {
		return Status{}, &Error{Code: CodeUnavailable, Msg: "Le module du client de téléchargement a donné une réponse trop longue."}
	}
	st.Name = protocol.Text(st.Name)
	st.Ratio = min(max(st.Ratio, 0), 1)
	return st, nil
}

// Add implements Provider.
func (r Remote) Add(ctx context.Context, magnet string) (Status, error) {
	return r.call(ctx, MethodAdd, addRequest{magnet})
}

// Status implements Provider.
func (r Remote) Status(ctx context.Context, ref string) (Status, error) {
	return r.call(ctx, MethodStatus, statusRequest{ref})
}

type addRequest struct {
	Magnet string `json:"magnet"`
}

type statusRequest struct {
	Ref string `json:"ref"`
}

// Handle answers the server's calls in a module, with the given provider.
func Handle(ctx context.Context, p Provider, method string, params json.RawMessage) (any, error) {
	switch method {
	case MethodAdd:
		var q addRequest
		if err := json.Unmarshal(params, &q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		st, err := p.Add(ctx, q.Magnet)
		return st, answer(err)
	case MethodStatus:
		var q statusRequest
		if err := json.Unmarshal(params, &q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		st, err := p.Status(ctx, q.Ref)
		return st, answer(err)
	}
	return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
}

func answer(err error) error {
	if err == nil {
		return nil
	}
	if c := CodeOf(err); c != "" {
		return protocol.Errorf(c, "%s", err.Error())
	}
	return protocol.Errorf(CodeUnavailable, "%s", err.Error())
}
