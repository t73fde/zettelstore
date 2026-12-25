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

import (
	"container/heap"
	"context"

	"t73f.de/r/zero/roster"
	"t73f.de/r/zsc/domain/id"
	"t73f.de/r/zsc/domain/meta"
	"t73f.de/r/zsc/webapi"
)

// ThreadSpec contains all information for a thread directive.
type ThreadSpec struct {
	directionSpec
	isFolge  bool
	isSequel bool
	maxCount int
}

// Print the spec on the given print environment.
func (spec *ThreadSpec) Print(pe *PrintEnv) {
	pe.printSpace()
	if spec.isFolge {
		if spec.isSequel {
			pe.writeString(webapi.ThreadDirective)
		} else {
			pe.writeString(webapi.FolgeDirective)
		}
	} else if spec.isSequel {
		pe.writeString(webapi.SequelDirective)
	}
	spec.directionSpec.print(pe)
	pe.printPosInt(webapi.MaxDirective, spec.maxCount)
}

// ThreadPort is the collection of box methods needed by this directive.
type ThreadPort interface {
	FindMeta(context.Context, id.Zid) *meta.Meta
}

// Execute the specification.
func (spec *ThreadSpec) Execute(
	ctx context.Context,
	startList []*meta.Meta,
	port ThreadPort,
) ([]*meta.Meta, error) {
	tasks := newThreadQueue(startList, spec.maxCount, port)
	result := make([]*meta.Meta, 0, 16)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m, level, dir := tasks.next()
		if m == nil {
			break
		}
		result = append(result, m)

		for key, val := range m.RestAny() {
			tasks.addPair(ctx, key, val, level, dir, spec)
		}
	}
	return result, nil
}

type ztlThreadItem struct {
	meta  *meta.Meta
	level uint
	dir   int8 // <0: backward, >0: forward, =0: not directed
}
type ztlThreadQueue []ztlThreadItem

func (q ztlThreadQueue) Len() int { return len(q) }
func (q ztlThreadQueue) Less(i, j int) bool {
	if levelI, levelJ := q[i].level, q[j].level; levelI < levelJ {
		return true
	} else if levelI == levelJ {
		return q[i].meta.Zid < q[j].meta.Zid
	}
	return false
}
func (q ztlThreadQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *ztlThreadQueue) Push(x any)   { *q = append(*q, x.(ztlThreadItem)) }
func (q *ztlThreadQueue) Pop() any {
	old := *q
	n := len(old)
	item := old[n-1]
	old[n-1].meta = nil // avoid memory leak
	*q = old[0 : n-1]
	return item
}

type threadTask struct {
	port     ThreadPort
	seen     roster.Roster[id.Zid]
	queue    ztlThreadQueue
	maxCount int
}

func newThreadQueue(startSeq []*meta.Meta, maxCount int, port ThreadPort) *threadTask {
	result := &threadTask{
		port:     port,
		seen:     roster.Roster[id.Zid]{},
		maxCount: maxCount,
	}

	queue := make(ztlThreadQueue, 0, len(startSeq))
	for _, m := range startSeq {
		queue = append(queue, ztlThreadItem{meta: m})
	}
	heap.Init(&queue)
	result.queue = queue
	return result
}

func (ct *threadTask) next() (*meta.Meta, uint, int) {
	for len(ct.queue) > 0 {
		item := heap.Pop(&ct.queue).(ztlThreadItem)
		m := item.meta
		zid := m.Zid
		if ct.seen.Contains(zid) {
			continue
		}
		level := item.level
		if ct.hasEnough(level) {
			break
		}
		ct.seen.Insert(zid)
		return m, item.level, int(item.dir)
	}
	return nil, 0, 0
}

func (ct *threadTask) hasEnough(level uint) bool {
	maxCount := ct.maxCount
	if level <= 1 || ct.maxCount <= 0 {
		// Always add direct descendants of the initial zettel
		return false
	}
	return maxCount <= ct.seen.Count()
}

func (ct *threadTask) addPair(ctx context.Context, key string, value meta.Value, level uint, dir int, spec *ThreadSpec) {
	isFolge, isSequel, isBackward, isForward := spec.isFolge, spec.isSequel, spec.isBackward, spec.isForward
	nextDir := int8(0)
	switch key {
	case meta.KeyPrecursor:
		if !isFolge || !isBackward || dir > 0 {
			return
		}
		nextDir = -1
	case meta.KeyFolge:
		if !isFolge || !isForward || dir < 0 {
			return
		}
		nextDir = 1
	case meta.KeyPrequel:
		if !isSequel || !isBackward || dir > 0 {
			return
		}
		nextDir = -1
	case meta.KeySequel:
		if !isSequel || !isForward || dir < 0 {
			return
		}
		nextDir = 1
	default:
		return
	}
	if !spec.isDirected {
		nextDir = 0
	}
	elems := value.AsSlice()
	for _, val := range elems {
		if zid, errParse := id.Parse(val); errParse == nil {
			if m := ct.port.FindMeta(ctx, zid); m != nil {
				if !ct.seen.Contains(m.Zid) {
					heap.Push(&ct.queue, ztlThreadItem{meta: m, level: level + 1, dir: nextDir})
				}
			}
		}
	}
}
