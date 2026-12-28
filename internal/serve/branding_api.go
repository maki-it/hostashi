// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/branding"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/store"
)

// brandingStore keeps the operator's brand (ADR-0104).
type brandingStore interface {
	Branding(ctx context.Context) (branding.Brand, error)
	SetBranding(ctx context.Context, b branding.Settings) error
	BrandingLogo(ctx context.Context) (branding.Logo, error)
	SetBrandingLogo(ctx context.Context, l branding.Logo) error
	AuditChange(ctx context.Context, userID *int64, action, target string, detail map[string]string, diff store.Diff) error
}

// maxLogoForm leaves room for the multipart headers around the file.
const maxLogoForm = branding.MaxLogoBytes + 64<<10

type brandingJSON struct {
	Name       string           `json:"name"`             // empty: Hostashi
	Color      string           `json:"color"`            // "#rrggbb", empty: Hostashi's colors
	SupportURL string           `json:"supportUrl"`       // https: or mailto:
	ImprintURL string           `json:"imprintUrl"`       // https:
	PrivacyURL string           `json:"privacyUrl"`       // https:
	HideDocs   bool             `json:"hideDocs"`         // the docs link shows for admins only
	Logo       string           `json:"logo"`             // address of the logo below the panel's own, empty without one
	Colors     *branding.Colors `json:"colors,omitempty"` // what the panel draws for color, shifted until it reads well
}

type brandingLogoRequest struct {
	File openapi.File `json:"file"`
}

func toBrandingJSON(b branding.Brand) brandingJSON {
	out := brandingJSON{
		Name: b.Name, Color: b.Color, SupportURL: b.SupportURL, ImprintURL: b.ImprintURL, PrivacyURL: b.PrivacyURL, HideDocs: b.HideDocs, Logo: b.LogoPath(),
	}

	if b.Color != "" {
		c := branding.Derive(b.Color)
		out.Colors = &c
	}

	return out
}

func brandingMap(b branding.Settings) map[string]string {
	return map[string]string{
		"name": b.Name, "color": b.Color, "supportUrl": b.SupportURL, "imprintUrl": b.ImprintURL, "privacyUrl": b.PrivacyURL, "hideDocs": strconv.FormatBool(b.HideDocs),
	}
}

// brandOf reads the brand for index.html. Hostashi's own look is better
// than no panel, so an error only goes to the log.
func brandOf(st brandingStore, log *slog.Logger) func(context.Context) branding.Brand {
	return func(ctx context.Context) branding.Brand {
		b, err := st.Branding(ctx)
		if err != nil {
			log.ErrorContext(ctx, "read branding", "err", err)

			return branding.Brand{}
		}

		return b
	}
}

// registerBranding adds the settings of the brand for admins and the two
// public files the login page needs: the logo and the stylesheet.
func registerBranding(mux *routeMux, a authn, st brandingStore, log *slog.Logger) {
	fail := func(w http.ResponseWriter, r *http.Request, what string, err error) {
		log.ErrorContext(r.Context(), what, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}

	answer := func(w http.ResponseWriter, r *http.Request) {
		b, err := st.Branding(r.Context())
		if err != nil {
			fail(w, r, "read branding", err)

			return
		}

		writeJSON(w, http.StatusOK, toBrandingJSON(b))
	}

	mux.Op("GET /api/v1/settings/branding", openapi.Operation{
		ID: "getBranding", Tag: "settings", Summary: "The own name, logo, color and links of the panel", Out: brandingJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.sessionAllow(w, r, authz.SettingsRead); ok {
			answer(w, r)
		}
	})

	// The body replaces all five values; an empty one is Hostashi's own.
	mux.Op("PUT /api/v1/settings/branding", openapi.Operation{
		ID: "setBranding", Tag: "settings", Summary: "Set the own name, color and links of the panel", In: branding.Settings{}, Out: brandingJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.SettingsWrite)
		if !ok {
			return
		}

		var in branding.Settings
		if !decodeJSON(w, r, &in) {
			return
		}

		next, err := branding.Clean(in)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", err.Error())

			return
		}

		was, err := st.Branding(r.Context())
		if err != nil {
			fail(w, r, "read branding", err)

			return
		}

		if err := st.SetBranding(r.Context(), next); err != nil {
			fail(w, r, "store branding", err)

			return
		}

		auditBranding(r, st, u, brandingMap(next), store.DiffOf(brandingMap(was.Settings), brandingMap(next)))
		answer(w, r)
	})

	setLogo := func(w http.ResponseWriter, r *http.Request, u store.User, l branding.Logo) {
		was, err := st.Branding(r.Context())
		if err != nil {
			fail(w, r, "read branding", err)

			return
		}

		if err := st.SetBrandingLogo(r.Context(), l); err != nil {
			fail(w, r, "store logo", err)

			return
		}

		logo := map[string]string{"logo": l.SHA256}
		auditBranding(r, st, u, logo, store.DiffOf(map[string]string{"logo": was.LogoSHA256}, logo))
		answer(w, r)
	}

	mux.Op("PUT /api/v1/settings/branding/logo", openapi.Operation{
		ID: "setBrandingLogo", Tag: "settings", Summary: "Upload the own logo of the panel, a PNG or SVG file up to 512 KiB",
		In: brandingLogoRequest{}, InContentType: "multipart/form-data", Out: brandingJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.SettingsWrite)
		if !ok {
			return
		}

		data, ok := logoForm(w, r)
		if !ok {
			return
		}

		l, err := branding.ParseLogo(data)

		switch {
		case errors.Is(err, branding.ErrInvalid):
			writeError(w, http.StatusUnprocessableEntity, "logo_rejected", err.Error())
		case err != nil:
			fail(w, r, "read logo", err)
		default:
			setLogo(w, r, u, l)
		}
	})

	mux.Op("DELETE /api/v1/settings/branding/logo", openapi.Operation{
		ID: "deleteBrandingLogo", Tag: "settings", Summary: "Remove the own logo of the panel", Out: brandingJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if u, ok := a.sessionAllow(w, r, authz.SettingsWrite); ok {
			setLogo(w, r, u, branding.Logo{})
		}
	})

	// Public and for browsers only, so outside /api/v1 and its document.
	mux.HandleFunc("GET /api/branding/logo", func(w http.ResponseWriter, r *http.Request) {
		l, err := st.BrandingLogo(r.Context())
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "no own logo")

			return
		}

		if err != nil {
			fail(w, r, "read logo", err)

			return
		}

		w.Header().Set("Content-Security-Policy", branding.LogoCSP)
		w.Header().Set("Content-Disposition", "inline")
		serveBrandFile(w, r, l.Type, l.SHA256[:16], l.Data)
	})

	mux.HandleFunc("GET /api/branding/theme.css", func(w http.ResponseWriter, r *http.Request) {
		b, err := st.Branding(r.Context())
		if err != nil {
			fail(w, r, "read branding", err)

			return
		}

		if b.Color == "" {
			writeError(w, http.StatusNotFound, "not_found", "no own color")

			return
		}

		serveBrandFile(w, r, "text/css; charset=utf-8", b.Color[1:], []byte(branding.ThemeCSS(b.Color)))
	})
}

// serveBrandFile lets the browser keep a file whose address names its
// version; any other address is not kept.
func serveBrandFile(w http.ResponseWriter, r *http.Request, typ, version string, data []byte) {
	w.Header().Set("Content-Type", typ)

	if r.URL.Query().Get("v") == version {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}

	_, _ = w.Write(data)
}

func auditBranding(r *http.Request, st brandingStore, u store.User, detail map[string]string, diff store.Diff) {
	uid := u.ID
	detail["ip"] = clientIP(r)
	_ = st.AuditChange(r.Context(), &uid, "settings.branding", "", detail, diff)
}

// logoForm reads the field "file" of a multipart form.
func logoForm(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "multipart/form-data" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "send multipart/form-data with the field file")

		return nil, false
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxLogoForm)

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid multipart body")

		return nil, false
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", `"file" is required: a PNG or SVG file`)

			return nil, false
		}

		if err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the logo is larger than 512 KiB or not valid multipart")

			return nil, false
		}

		if part.FormName() != "file" {
			continue
		}

		data, err := io.ReadAll(part)
		if err != nil || len(data) > branding.MaxLogoBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the logo is larger than 512 KiB")

			return nil, false
		}

		return data, true
	}
}
