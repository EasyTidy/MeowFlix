package ui

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/EasyTidy/MeowFlix/internal/private"
	"github.com/EasyTidy/MeowFlix/internal/winhello"
)

// EventPrivate is pushed on GET /api/events when the private-library lock
// state changes. The payload is PrivateEvent; shells use it to return to the
// safe page as soon as the library locks.
const EventPrivate = "private"

// PrivateEvent is the payload of the "private" event.
type PrivateEvent struct {
	Type   string `json:"type"`
	Locked bool   `json:"locked"`
}

// privateRoutes registers the local-only private-library API. These routes
// are deliberately not part of agentRoutes, so the LAN listener answers 404
// and a remote AI can never unlock the library.
func (h *handler) privateRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/private/status", h.privateStatus)
	mux.HandleFunc("POST /api/private/unlock", h.privateUnlock)
	mux.HandleFunc("POST /api/private/lock", h.privateLock)
	mux.HandleFunc("POST /api/private/password", h.privatePassword)
	mux.HandleFunc("POST /api/private/hello", h.privateHello)
	mux.HandleFunc("POST /api/private/reset", h.privateReset)
}

type privateUnlockReq struct {
	Method   string `json:"method"`
	Password string `json:"password"`
}

type privatePasswordReq struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

type privateHelloReq struct {
	Enabled bool `json:"enabled"`
}

func (h *handler) privateStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.b.PrivateStatus())
}

func (h *handler) privateUnlock(w http.ResponseWriter, r *http.Request) {
	var req privateUnlockReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrCode(w, r, http.StatusBadRequest, "bad_request", errors.New("invalid request"))
		return
	}
	switch req.Method {
	case "password":
		if err := h.b.PrivateUnlock("password", req.Password); err != nil {
			h.writePrivateErr(w, r, err)
			return
		}
	case "hello":
		// Do not show a system prompt when Hello cannot unlock anyway.
		st := h.b.PrivateStatus()
		if !st.Enabled {
			h.writePrivateErr(w, r, private.ErrLocked)
			return
		}
		if !st.HelloEnabled {
			h.writePrivateErr(w, r, private.ErrHelloUnavailable)
			return
		}
		// Windows Hello verification must succeed locally before the backend
		// grants the unlock; a failed prompt never reaches UnlockHello.
		if err := winhello.VerifyFunc(); err != nil {
			h.writeHelloErr(w, r, err)
			return
		}
		if err := h.b.PrivateUnlock("hello", ""); err != nil {
			h.writePrivateErr(w, r, err)
			return
		}
	default:
		writeErrCode(w, r, http.StatusBadRequest, "bad_request",
			errors.New("unlock method must be password or hello"))
		return
	}
	h.publishPrivate(false)
	writeJSON(w, http.StatusOK, h.b.PrivateStatus())
}

func (h *handler) privateLock(w http.ResponseWriter, r *http.Request) {
	if err := h.b.PrivateLock(); err != nil {
		h.writePrivateErr(w, r, err)
		return
	}
	h.publishPrivate(true)
	writeJSON(w, http.StatusOK, h.b.PrivateStatus())
}

func (h *handler) privatePassword(w http.ResponseWriter, r *http.Request) {
	var req privatePasswordReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrCode(w, r, http.StatusBadRequest, "bad_request", errors.New("invalid request"))
		return
	}
	if err := h.b.PrivateSetPassword(req.OldPassword, req.NewPassword); err != nil {
		h.writePrivateErr(w, r, err)
		return
	}
	// Setting a password locks the library (see private.Manager.SetPassword).
	st := h.b.PrivateStatus()
	if st.Locked {
		h.publishPrivate(true)
	}
	writeJSON(w, http.StatusOK, st)
}

func (h *handler) privateHello(w http.ResponseWriter, r *http.Request) {
	var req privateHelloReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErrCode(w, r, http.StatusBadRequest, "bad_request", errors.New("invalid request"))
		return
	}
	if req.Enabled {
		// Enabling Windows Hello requires a real local verification first, so
		// the flag cannot be turned on by a request alone.
		if err := winhello.VerifyFunc(); err != nil {
			h.writeHelloErr(w, r, err)
			return
		}
	}
	if err := h.b.PrivateSetHello(req.Enabled); err != nil {
		h.writePrivateErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.b.PrivateStatus())
}

func (h *handler) privateReset(w http.ResponseWriter, r *http.Request) {
	if err := h.b.PrivateReset(); err != nil {
		if errors.Is(err, private.ErrLocked) {
			writeErrCode(w, r, http.StatusForbidden, "private_locked",
				errors.New("private library is locked: unlock before resetting"))
			return
		}
		h.writePrivateErr(w, r, err)
		return
	}
	h.publishPrivate(true)
	writeJSON(w, http.StatusOK, h.b.PrivateStatus())
}

// publishPrivate broadcasts a lock-state change to the local UI shells.
func (h *handler) publishPrivate(locked bool) {
	h.eventsHub.Publish(EventPrivate, PrivateEvent{Type: "private", Locked: locked})
}

// writeHelloErr maps a Windows Hello verification failure. An unavailable
// prompt is 409 hello_unavailable (the UI hides the button); a canceled or
// failed prompt gets its own code so the UI shows Hello-specific copy instead
// of "wrong password" (the password stays available).
func (h *handler) writeHelloErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, winhello.ErrUnavailable):
		writeErrCode(w, r, http.StatusConflict, "hello_unavailable", err)
	case errors.Is(err, winhello.ErrCanceled):
		writeErrCode(w, r, http.StatusUnauthorized, "hello_canceled", err)
	default:
		writeErrCode(w, r, http.StatusUnauthorized, "hello_failed", err)
	}
}

// writePrivateErr maps the private.Manager sentinel errors to the API codes
// the settings page branches on.
func (h *handler) writePrivateErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, private.ErrInvalidPassword):
		writeErrCode(w, r, http.StatusUnauthorized, "unlock_failed", err)
	case errors.Is(err, private.ErrRateLimited):
		writeErrCode(w, r, http.StatusTooManyRequests, "rate_limited", err)
	case errors.Is(err, private.ErrWeakPassword), errors.Is(err, private.ErrNoPassword):
		writeErrCode(w, r, http.StatusBadRequest, "bad_request", err)
	case errors.Is(err, private.ErrHelloUnavailable):
		writeErrCode(w, r, http.StatusConflict, "hello_unavailable", err)
	case errors.Is(err, private.ErrLocked):
		writeErrCode(w, r, http.StatusForbidden, "private_locked", err)
	default:
		writeErrCode(w, r, http.StatusInternalServerError, "internal", err)
	}
}
