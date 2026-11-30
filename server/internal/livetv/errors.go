package livetv

import "time"

// Error is a live TV domain error with a stable API code. It implements
// httpapi.CodedError (ErrorCode, HTTPStatus) without importing net/http.
type Error struct {
	Code    string
	Status  int
	Message string
	// Retry, when set, is sent as Retry-After.
	Retry time.Duration
	// Fields lists invalid input fields (validation_failed).
	Fields map[string]string
}

func (e *Error) Error() string             { return e.Message }
func (e *Error) ErrorCode() string         { return e.Code }
func (e *Error) HTTPStatus() int           { return e.Status }
func (e *Error) RetryAfter() time.Duration { return e.Retry }

// Is matches on the code, so errors.Is(err, ErrTunerBusy) works on copies.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

func (e *Error) with(msg string) *Error {
	c := *e
	c.Message = msg
	return &c
}

// HTTP statuses, as plain ints (no net/http import in the domain).
const (
	statusBadRequest    = 400
	statusForbidden     = 403
	statusNotFound      = 404
	statusConflict      = 409
	statusUnprocessable = 422
	statusBadGateway    = 502
	statusUnavailable   = 503
)

var (
	ErrForbidden    = &Error{Code: "forbidden", Status: statusForbidden, Message: "réservé aux administrateurs"}
	ErrNotFound     = &Error{Code: "not_found", Status: statusNotFound, Message: "introuvable"}
	ErrRemoteDenied = &Error{Code: "remote_access_denied", Status: statusForbidden, Message: "ce compte ne peut pas regarder la TV hors du réseau de la maison"}

	// ErrTunerBusy: every multiposte stream of the box is in use.
	ErrTunerBusy = &Error{Code: "tv_tuner_busy", Status: statusUnavailable, Retry: 30 * time.Second,
		Message: "toutes les chaînes simultanées de la Freebox sont déjà regardées ; réessayez quand une se libère"}
	ErrStreamFailed = &Error{Code: "tv_stream_failed", Status: statusBadGateway,
		Message: "la chaîne n'a pas pu être lue (absente du multiposte, ou flux indisponible)"}
	// ErrStreamNoData: the box sent nothing; usually a firewall dropping the
	// multiposte's UDP packets before they reach ffmpeg.
	ErrStreamNoData = &Error{Code: "tv_stream_no_data", Status: statusBadGateway,
		Message: "la Freebox n'envoie aucune image : le pare-feu de la machine du serveur bloque probablement la réception (UDP) pour ffmpeg"}
	// ErrModuleDisabled: the administrator has switched this source off (ADR 0022).
	ErrModuleDisabled = &Error{Code: "module_disabled", Status: statusForbidden, Message: "ce module de TV est désactivé"}
	ErrTVUnavailable  = &Error{Code: "tv_unavailable", Status: statusUnavailable,
		Message: "la lecture TV n'est pas disponible sur ce serveur (FFmpeg introuvable)"}

	ErrFreeboxUnreachable = &Error{Code: "freebox_unreachable", Status: statusBadGateway, Retry: 10 * time.Second,
		Message: "la Freebox ne répond pas sur le réseau du serveur"}
	ErrFreeboxNotPaired = &Error{Code: "freebox_not_paired", Status: statusConflict,
		Message: "le serveur n'est pas associé à une Freebox"}
	ErrFreeboxPairingPending = &Error{Code: "freebox_pairing_pending", Status: statusConflict,
		Message: "une demande d'association attend déjà sa validation sur la Freebox"}
	ErrFreeboxPairingDenied = &Error{Code: "freebox_pairing_denied", Status: statusForbidden,
		Message: "l'association a été refusée sur la Freebox"}
	ErrFreeboxAppsDenied = &Error{Code: "freebox_apps_denied", Status: statusForbidden,
		Message: "la Freebox refuse les nouvelles applications ; autorisez-les dans Freebox OS (Paramètres > Gestion des accès)"}
	ErrFreeboxRights = &Error{Code: "freebox_insufficient_rights", Status: statusForbidden,
		Message: "ProtoFlix n'a pas ce droit sur la Freebox ; accordez-le dans Freebox OS (Gestion des accès > Applications)"}
	ErrFreeboxTokenLost = &Error{Code: "freebox_token_unreadable", Status: statusConflict,
		Message: "le jeton de la Freebox n'est plus lisible (clé du serveur changée) ; associez de nouveau le serveur"}

	ErrValidation = &Error{Code: "validation_failed", Status: statusUnprocessable, Message: "données invalides"}
	ErrGuideFetch = &Error{Code: "tv_guide_unavailable", Status: statusBadGateway, Message: "le guide XMLTV n'a pas pu être lu"}
)

func invalid(field, msg string) *Error {
	e := *ErrValidation
	e.Fields = map[string]string{field: msg}
	return &e
}
