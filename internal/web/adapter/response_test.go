//-----------------------------------------------------------------------------
// Copyright (c) 2026-present Detlef Stern
//
// This file is part of Zettelstore.
//
// Zettelstore is licensed under the latest version of the EUPL (European Union
// Public License). Please see file LICENSE.txt for your rights and obligations
// under this license.
//
// SPDX-License-Identifier: EUPL-1.2
// SPDX-FileCopyrightText: 2026-present Detlef Stern
//-----------------------------------------------------------------------------

package adapter_test

import (
	"net/http/httptest"
	"testing"

	"zettelstore.de/z/internal/web/adapter"
)

func TestWriteData(t *testing.T) {
	testcases := []struct {
		data, contentType string
		status            int
		csp               string
	}{
		{"{}", "application/json", 200, "default-src 'none'; frame-ancestors 'self'"},
		{"%PDF", "application/pdf", 200, "frame-ancestors 'self'"},
		{"", "text/html", 204, ""},
	}
	var hc adapter.HeaderConfig
	for _, tc := range testcases {
		rec := httptest.NewRecorder()
		if err := hc.WriteData(rec, []byte(tc.data), tc.contentType); err != nil {
			t.Fatal(err)
		}
		if rec.Code != tc.status {
			t.Errorf("%q: expected status %d, but got %d", tc.contentType, tc.status, rec.Code)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != tc.csp {
			t.Errorf("%q: expected CSP %q, but got %q", tc.contentType, tc.csp, got)
		}
	}
}
