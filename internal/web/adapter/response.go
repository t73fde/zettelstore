//-----------------------------------------------------------------------------
// Copyright (c) 2020-present Detlef Stern
//
// This file is part of Zettelstore.
//
// Zettelstore is licensed under the latest version of the EUPL (European Union
// Public License). Please see file LICENSE.txt for your rights and obligations
// under this license.
//
// SPDX-License-Identifier: EUPL-1.2
// SPDX-FileCopyrightText: 2020-present Detlef Stern
//-----------------------------------------------------------------------------

package adapter

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"

	"t73f.de/r/zsc/webapi"

	"zettelstore.de/z/internal/box"
	"zettelstore.de/z/internal/usecase"
)

// HeaderConfig controls the HTTP headers of a response. The zero value is a
// strict default. It must not be modified while it is in use.
type HeaderConfig struct {
	ImageSources []string // additional img-src sources for HTML, e.g. "*"
	AllowFraming bool     // do not restrict framing, e.g. for debugging
}

// WriteData emits the given data to the response writer.
func (hc *HeaderConfig) WriteData(w http.ResponseWriter, data []byte, contentType string) error {
	if len(data) == 0 {
		hc.PrepareHeader(w, "", http.StatusNoContent)
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	hc.PrepareHeader(w, contentType, http.StatusOK)
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(data)
	return err
}

// PrepareHeader sets the HTTP header to defined values. It must be called
// before the status code is written.
func (hc *HeaderConfig) PrepareHeader(w http.ResponseWriter, contentType string, statusCode int) http.Header {
	h := w.Header()
	if contentType != "" {
		h.Set(webapi.HeaderContentType, contentType)
	}
	hc.setSecurityHeaders(h, statusCode)
	return h
}

func (hc *HeaderConfig) setSecurityHeaders(h http.Header, statusCode int) {
	// Responses without content. In case of 304, headers would update the
	// cached response, possibly with a wrong policy.
	if statusCode < http.StatusOK ||
		statusCode == http.StatusNoContent ||
		statusCode == http.StatusNotModified {
		return
	}

	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")

	// On error, mediaType is empty or the valid type without parameters.
	mediaType, _, _ := mime.ParseMediaType(h.Get(webapi.HeaderContentType))
	if mediaType == "text/html" || mediaType == "application/xhtml+xml" {
		h.Set("Permissions-Policy", "payment=()")
	}

	csp := hc.directives(mediaType)
	if !hc.AllowFraming {
		h.Set("X-Frame-Options", "sameorigin")
		csp = append(csp, "frame-ancestors 'self'")
	}
	if len(csp) > 0 {
		h.Set("Content-Security-Policy", strings.Join(csp, "; "))
	}
}

// directives returns the CSP directives specific for the media type.
func (hc *HeaderConfig) directives(mediaType string) []string {
	switch mediaType {
	case "text/html", "application/xhtml+xml":
		imgSrc := append([]string{"img-src 'self' data:"}, hc.ImageSources...)
		return []string{
			"default-src 'self'",
			strings.Join(imgSrc, " "),
			"style-src 'self' 'unsafe-inline'",
			// Change to 'self' if PDFs are embedded via <object>/<embed>.
			"object-src 'none'",
			"base-uri 'self'",
			"form-action 'self'",
		}
	case "image/svg+xml":
		return []string{"default-src 'none'", "style-src 'unsafe-inline'", "img-src data:", "sandbox"}
	case "text/javascript", "application/javascript":
		// Only relevant if the script is run as a worker.
		return []string{"default-src 'none'", "script-src 'self'", "connect-src 'self'"}
	case "application/pdf", "text/plain":
		// No content specific directives needed.
		return nil
	}
	if strings.HasPrefix(mediaType, "audio/") || strings.HasPrefix(mediaType, "video/") {
		return []string{"default-src 'none'", "media-src 'self'"}
	}
	return []string{"default-src 'none'"}
}

// ErrBadRequest is returned if the caller made an invalid HTTP request.
type ErrBadRequest struct {
	Text string
}

// NewErrBadRequest creates an new bad request error.
func NewErrBadRequest(text string) error { return ErrBadRequest{Text: text} }

func (err ErrBadRequest) Error() string { return err.Text }

// CodeMessageFromError returns an appropriate HTTP status code and text from a given error.
func CodeMessageFromError(err error) (int, string) {
	if eznf, isErr := errors.AsType[box.ErrZettelNotFound](err); isErr {
		return http.StatusNotFound, "Zettel not found: " + eznf.Zid.String()
	}
	if ena, isErr := errors.AsType[*box.ErrNotAllowed](err); isErr {
		msg := ena.Error()
		return http.StatusForbidden, strings.ToUpper(msg[:1]) + msg[1:]
	}
	if eiz, isErr := errors.AsType[box.ErrInvalidZid](err); isErr {
		return http.StatusBadRequest, fmt.Sprintf("Zettel-ID %q not appropriate in this context", eiz.Zid)
	}
	if etznf, isErr := errors.AsType[usecase.ErrTagZettelNotFound](err); isErr {
		return http.StatusNotFound, "Tag zettel not found: " + string(etznf.Tag)
	}
	if erznf, isErr := errors.AsType[usecase.ErrRoleZettelNotFound](err); isErr {
		return http.StatusNotFound, "Role zettel not found: " + string(erznf.Role)
	}
	if ebr, isErr := errors.AsType[ErrBadRequest](err); isErr {
		return http.StatusBadRequest, ebr.Text
	}
	if errors.Is(err, box.ErrStopped) {
		return http.StatusInternalServerError, fmt.Sprintf("Zettelstore not operational: %v", err)
	}
	if errors.Is(err, box.ErrConflict) {
		return http.StatusConflict, "Zettelstore operations conflicted"
	}
	if errors.Is(err, box.ErrCapacity) {
		return http.StatusInsufficientStorage, "Zettelstore reached one of its storage limits"
	}
	if ernf, isErr := errors.AsType[ErrResourceNotFound](err); isErr {
		return http.StatusNotFound, "Resource not found: " + ernf.Path
	}
	return http.StatusInternalServerError, err.Error()
}
