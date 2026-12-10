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

package query

import (
	"cmp"
	"strconv"

	"t73f.de/r/zsc/domain/meta"
)

type sortFunc func(i, j *meta.Meta) int

func buildSortFunc(order []sortOrder) sortFunc {
	hasID := false
	sortFuncs := make([]sortFunc, 0, len(order)+1)
	for _, o := range order {
		sortFuncs = append(sortFuncs, o.buildSortfunc())
		if o.key == meta.KeyID {
			hasID = true
			break
		}
	}
	if !hasID {
		sortFuncs = append(sortFuncs, defaultMetaSort)
	}
	if len(sortFuncs) == 1 {
		return sortFuncs[0]
	}
	return func(i, j *meta.Meta) int {
		for _, sf := range sortFuncs {
			if result := sf(i, j); result != 0 {
				return result
			}
		}
		return 0
	}
}

func (so *sortOrder) buildSortfunc() sortFunc {
	key := so.key
	keyType := meta.Type(key)
	if key == meta.KeyID || keyType == meta.TypeCredential {
		if so.descending {
			return defaultMetaSort
		}
		return func(i, j *meta.Meta) int { return cmp.Compare(i.Zid, j.Zid) }
	}
	if keyType == meta.TypeTimestamp {
		return createSortFunc(getTime, compareTimestamp, key, so.descending)
	}
	if keyType == meta.TypeNumber {
		return createSortFunc(getNum, cmp.Compare[int64], key, so.descending)
	}
	return createSortFunc((*meta.Meta).Get, cmp.Compare[meta.Value], key, so.descending)
}

func defaultMetaSort(i, j *meta.Meta) int { return cmp.Compare(j.Zid, i.Zid) }

func createSortFunc[T any](
	get func(*meta.Meta, string) (T, bool),
	compare func(T, T) int,
	key string, descending bool,
) sortFunc {
	base := func(i, j *meta.Meta) int {
		iVal, iOk := get(i, key)
		jVal, jOk := get(j, key)
		switch {
		case iOk && jOk:
			return compare(iVal, jVal)
		case iOk:
			return 1
		case jOk:
			return -1
		}
		return 0
	}
	if descending {
		return func(i, j *meta.Meta) int { return base(j, i) }
	}
	return base
}

func getNum(m *meta.Meta, key string) (int64, bool) {
	if s, ok := m.Get(key); ok {
		if i, err := strconv.ParseInt(string(s), 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}

func getTime(m *meta.Meta, key string) (meta.Value, bool) {
	if val, ok := m.Get(key); ok && val.IsTimestamp() {
		return val, true
	}
	return "", false
}

func compareTimestamp(iVal, jVal meta.Value) int {
	if len(iVal) == 14 && len(jVal) == 14 {
		return cmp.Compare(iVal, jVal)
	}
	return cmp.Compare(meta.ExpandTimestamp(iVal), meta.ExpandTimestamp(jVal))
}
