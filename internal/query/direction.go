//-----------------------------------------------------------------------------
// Copyright (c) 2025-present Detlef Stern
//
// This file is part of Zettelstore.
//
// Zettelstore is licensed under the latest version of the EUPL (European Union
// Public License). Please see file LICENSE.txt for your rights and obligations
// under this license.
//
// SPDX-License-Identifier: EUPL-1.2
// SPDX-FileCopyrightText: 2025-present Detlef Stern
//-----------------------------------------------------------------------------

package query

import "t73f.de/r/zsc/webapi"

type directionSpec struct {
	isDirected bool
	isForward  bool
	isBackward bool
}

func (ds *directionSpec) cleanupAfterParse() {
	if !ds.isForward && !ds.isBackward {
		ds.isForward, ds.isBackward = true, true
	} else if ds.isForward && ds.isBackward {
		ds.isDirected = true
	}
}

func (ds directionSpec) print(pe *PrintEnv) {
	switch {
	case ds.isDirected:
		pe.printSpace()
		pe.writeString(webapi.DirectedDirective)
	case ds.isForward:
		if !ds.isBackward {
			pe.printSpace()
			pe.writeString(webapi.ForwardDirective)
		}
	case ds.isBackward:
		pe.printSpace()
		pe.writeString(webapi.BackwardDirective)
	}
}

// ctxDir is the set of edge directions that may be followed from a zettel.
type ctxDir uint8

const (
	dirBackward ctxDir = 1 << iota
	dirForward
)

// startDir returns the directions allowed for the start zettel.
func (ds *directionSpec) startDir() (dir ctxDir) {
	if ds.isBackward {
		dir |= dirBackward
	}
	if ds.isForward {
		dir |= dirForward
	}
	return dir
}
