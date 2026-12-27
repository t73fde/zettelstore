//-----------------------------------------------------------------------------
// Copyright (c) 2021-present Detlef Stern
//
// This file is part of Zettelstore.
//
// Zettelstore is licensed under the latest version of the EUPL (European Union
// Public License). Please see file LICENSE.txt for your rights and obligations
// under this license.
//
// SPDX-License-Identifier: EUPL-1.2
// SPDX-FileCopyrightText: 2021-present Detlef Stern
//-----------------------------------------------------------------------------

// Package webapi provides handlers for web api requests.
package webapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"t73f.de/r/zsc/domain/meta"
	"t73f.de/r/zsc/webapi"

	"zettelstore.de/z/internal/auth"
	"zettelstore.de/z/internal/config"
	"zettelstore.de/z/internal/kernel"
	"zettelstore.de/z/internal/web/adapter"
	"zettelstore.de/z/internal/web/server"
)

// WebAPI holds all data and methods for delivering WebAPI call results.
type WebAPI struct {
	logger   *slog.Logger
	b        server.Builder
	authz    auth.AuthzManager
	token    auth.TokenManager
	rtConfig config.Config
	policy   auth.Policy

	tokenLifetime time.Duration

	hc adapter.HeaderConfig
}

// New creates a new API object.
func New(
	logger *slog.Logger,
	b server.Builder,
	authz auth.AuthzManager,
	token auth.TokenManager,
	rtConfig config.Config,
	pol auth.Policy,
) *WebAPI {
	debug := kernel.Main.GetConfig(kernel.CoreService, kernel.CoreDebug).(bool)
	a := &WebAPI{
		logger:   logger,
		b:        b,
		authz:    authz,
		token:    token,
		rtConfig: rtConfig,
		policy:   pol,

		tokenLifetime: kernel.Main.GetConfig(kernel.WebService, kernel.WebTokenLifetimeAPI).(time.Duration),

		hc: adapter.HeaderConfig{
			ImageSources: []string{"*"},
			AllowFraming: debug,
		},
	}
	return a
}

// NewURLBuilder creates a new URL builder object with the given key.
func (a *WebAPI) NewURLBuilder(key byte) *webapi.URLBuilder { return a.b.NewURLBuilder(key) }

func (a *WebAPI) getAuthData(ctx context.Context) *auth.UserData {
	return auth.GetAuthData(ctx)
}
func (a *WebAPI) withAuth() bool { return a.authz.WithAuth() }
func (a *WebAPI) getToken(ident *meta.Meta) ([]byte, error) {
	return a.token.GetToken(ident, a.tokenLifetime, auth.KindAPI)
}

func (a *WebAPI) reportUsecaseError(w http.ResponseWriter, err error) {
	code, text := adapter.CodeMessageFromError(err)
	if code == http.StatusInternalServerError {
		a.logger.Error(text, "err", err)
		http.Error(w, http.StatusText(code), code)
		return
	}
	// TODO: must call PrepareHeader somehow
	http.Error(w, text, code)
}

func (a *WebAPI) getRights(ctx context.Context, m *meta.Meta) (result webapi.ZettelRights) {
	pol := a.policy
	user := auth.GetCurrentUser(ctx)
	if pol.CanCreate(user, m) {
		result |= webapi.ZettelCanCreate
	}
	if pol.CanRead(user, m) {
		result |= webapi.ZettelCanRead
	}
	if pol.CanWrite(user, m, m) {
		result |= webapi.ZettelCanWrite
	}
	if pol.CanDelete(user, m) {
		result |= webapi.ZettelCanDelete
	}
	if result == 0 {
		return webapi.ZettelCanNone
	}
	return result
}
