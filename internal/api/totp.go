package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image/png"
	"net/http"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"runova/internal/auth"
	"runova/internal/store"
)

func (s *server) totpStatus(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.TOTP(r.Context(), auth.FromContext(r.Context()).ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": err == nil && t.Enabled()})
}

func (s *server) checkTOTP(ctx context.Context, record store.TOTP, code string) (int64, error) {
	if len(code) != 6 {
		return 0, store.ErrConflict
	}
	if s.box == nil {
		return 0, errors.New("authenticator key unavailable")
	}
	key, err := s.box.Open(record.Secret)
	if err != nil {
		return 0, err
	}
	now := s.now()
	for _, offset := range []time.Duration{0, -30 * time.Second, 30 * time.Second} {
		at := now.Add(offset)
		match, err := totp.ValidateCustom(code, string(key), at, totp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err != nil {
			return 0, store.ErrConflict
		}
		if match {
			return at.Unix() / 30, nil
		}
	}
	return 0, store.ErrConflict
}

func (s *server) totpLimit(w http.ResponseWriter, r *http.Request, u store.User) bool {
	_, locked, err := s.reserveAttempt(r.Context(), "totp:"+u.Username, "authenticator")
	if err != nil {
		serverError(w, r, err)
		return false
	}
	if locked {
		writeError(w, http.StatusTooManyRequests, "Terlalu banyak percobaan kode. Coba lagi dalam 15 menit.")
		return false
	}
	return true
}

func (s *server) totpSettings(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if action != "setup" && action != "enable" && action != "disable" {
		writeError(w, http.StatusNotFound, "Tidak ditemukan")
		return
	}
	var in struct{ Password, Code string }
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	u := auth.FromContext(ctx)
	if !s.totpLimit(w, r, u) {
		return
	}
	_, hash, err := s.store.UserByUsername(ctx, u.Username)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if !auth.CheckPassword(hash, in.Password) {
		writeError(w, http.StatusBadRequest, "Password saat ini salah")
		return
	}
	if action == "setup" {
		s.setupTOTP(w, r, u)
		return
	}
	t, err := s.store.TOTP(ctx, u.ID)
	if errors.Is(err, store.ErrNotFound) || err == nil && (action == "enable" && t.ExpiresAt <= s.now().Unix() || action == "disable" && !t.Enabled()) {
		writeError(w, http.StatusConflict, "Pengaturan Authenticator sudah berubah. Buka kembali menu 2FA.")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	step, err := s.checkTOTP(ctx, t, in.Code)
	if err == nil {
		if action == "enable" {
			err = s.store.EnableTOTP(ctx, u.ID, t.Secret, s.now().Unix(), step)
		} else {
			err = s.store.DisableTOTP(ctx, u.ID, t.Secret, step)
		}
	}
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusBadRequest, "Kode tidak valid, sudah dipakai, atau pengaturan kedaluwarsa")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	if err := s.throttle.Reset(ctx, "totp:"+u.Username, "authenticator"); err != nil {
		serverError(w, r, err)
		return
	}
	s.stopDBX(ctx, u.ID)
	if err := s.sessions.Login(w, r, u.ID); err != nil {
		serverError(w, r, err)
		return
	}
	s.record(r, u, "auth.totp."+action, u.Username, "")
	writeJSON(w, http.StatusOK, okBody)
}

func (s *server) setupTOTP(w http.ResponseWriter, r *http.Request, u store.User) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Runova", AccountName: u.Username})
	if err != nil {
		serverError(w, r, err)
		return
	}
	sealed, err := s.box.Seal([]byte(key.Secret()))
	if err != nil {
		serverError(w, r, err)
		return
	}
	im, err := key.Image(220, 220)
	if err != nil {
		serverError(w, r, err)
		return
	}
	var image bytes.Buffer
	if err = png.Encode(&image, im); err != nil {
		serverError(w, r, err)
		return
	}
	err = s.store.BeginTOTP(r.Context(), u.ID, sealed, s.now().Add(10*time.Minute).Unix())
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "Authenticator sudah aktif")
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"secret": key.Secret(), "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(image.Bytes())})
}
