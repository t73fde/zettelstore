//-----------------------------------------------------------------------------
// Copyright (c) 2023-present Detlef Stern
//
// This file is part of Zettelstore.
//
// Zettelstore is licensed under the latest version of the EUPL (European Union
// Public License). Please see file LICENSE.txt for your rights and obligations
// under this license.
//
// SPDX-License-Identifier: EUPL-1.2
// SPDX-FileCopyrightText: 2023-present Detlef Stern
//-----------------------------------------------------------------------------

package query

import (
	"container/heap"
	"context"
	"iter"
	"log/slog"
	"math"
	"slices"
	"strings"

	"t73f.de/r/zero/roster"
	"t73f.de/r/zsc/domain/id"
	"t73f.de/r/zsc/domain/meta"
	"t73f.de/r/zsc/webapi"
)

// ContextSpec contains all specification values for calculating a context.
type ContextSpec struct {
	directionSpec
	maxCost  int
	maxCount int
	minCount int
	full     bool
}

// ContextPort is the collection of box methods needed by this directive.
type ContextPort interface {
	FindMeta(context.Context, id.Zid) *meta.Meta
	SelectMeta(context.Context, []*meta.Meta, *Query) ([]*meta.Meta, error)
}

// Print the spec on the given print environment.
func (spec *ContextSpec) Print(pe *PrintEnv) {
	pe.printSpace()
	pe.writeString(webapi.ContextDirective)
	if spec.full {
		pe.printSpace()
		pe.writeString(webapi.FullDirective)
	}
	spec.directionSpec.print(pe)
	pe.printPosInt(webapi.CostDirective, spec.maxCost)
	pe.printPosInt(webapi.MaxDirective, spec.maxCount)
	pe.printPosInt(webapi.MinDirective, spec.minCount)
}

// Execute the specification.
func (spec *ContextSpec) Execute(
	ctx context.Context,
	logger *slog.Logger,
	startList []*meta.Meta,
	port ContextPort,
) ([]*meta.Meta, error) {
	maxCost := float64(spec.maxCost)
	if maxCost <= 0 {
		maxCost = 17
	}
	maxCount := spec.maxCount
	if maxCount <= 0 {
		maxCount = 200
	}
	isDirected := spec.isDirected
	minCount := max(spec.minCount, len(startList))
	tasks := newContextQueue(startList, spec.startDir(), maxCost, maxCount, minCount, port)
	result := make([]*meta.Meta, 0, max(minCount, 16))
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m, cost, level, dir, isNew := tasks.next()
		if m == nil {
			break
		}
		if level == 1 {
			cost = min(cost, 4.0)
		}
		if isNew {
			result = append(result, m)
		}

		for key, val := range m.RestAny() {
			tasks.addPair(ctx, key, val, cost, level, dir, isDirected)
		}
		if spec.full {
			tasks.addTags(ctx, logger, m.GetFields(meta.KeyTags), cost, level, dir)
		}
	}
	return result, nil
}

type ztlCtxItem struct {
	cost  float64
	meta  *meta.Meta
	level uint
	dir   ctxDir
}
type ztlCtxQueue []ztlCtxItem

func (q ztlCtxQueue) Len() int { return len(q) }
func (q ztlCtxQueue) Less(i, j int) bool {
	levelI, levelJ := q[i].level, q[j].level
	if levelI == 0 {
		if levelJ == 0 {
			return q[i].meta.Zid < q[j].meta.Zid
		}
		return true
	}
	if levelI == 1 {
		if levelJ == 0 {
			return false
		}
		if levelJ == 1 {
			costI, costJ := q[i].cost, q[j].cost
			if costI == costJ {
				return q[i].meta.Zid < q[j].meta.Zid
			}
			return costI < costJ
		}
		return true
	}
	if levelJ == 0 || levelJ == 1 {
		return false
	}
	costI, costJ := q[i].cost, q[j].cost
	if costI == costJ {
		return q[i].meta.Zid < q[j].meta.Zid
	}
	return costI < costJ
}
func (q ztlCtxQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *ztlCtxQueue) Push(x any)   { *q = append(*q, x.(ztlCtxItem)) }
func (q *ztlCtxQueue) Pop() any {
	old := *q
	n := len(old)
	item := old[n-1]
	old[n-1].meta = nil // avoid memory leak
	*q = old[0 : n-1]
	return item
}

type contextTask struct {
	port     ContextPort
	expanded map[id.Zid]ctxDir // zid in map -> already seen, with direction
	queue    ztlCtxQueue
	maxCost  float64
	maxCount int
	minCount int
	tagMetas map[string][]*meta.Meta
	tagZids  map[string]roster.Roster[id.Zid] // just the zids of tagMetas
	metaZid  map[id.Zid]*meta.Meta            // maps zid to meta for all meta retrieved with tags
}

func newContextQueue(
	startList []*meta.Meta,
	startDir ctxDir,
	maxCost float64,
	maxCount, minCount int,
	port ContextPort,
) *contextTask {
	result := &contextTask{
		port:     port,
		expanded: make(map[id.Zid]ctxDir),
		maxCost:  maxCost,
		maxCount: maxCount,
		minCount: minCount,
		tagMetas: make(map[string][]*meta.Meta),
		tagZids:  make(map[string]roster.Roster[id.Zid]),
		metaZid:  make(map[id.Zid]*meta.Meta),
	}

	queue := make(ztlCtxQueue, 0, len(startList))
	for _, m := range startList {
		queue = append(queue, ztlCtxItem{cost: 1, meta: m, dir: startDir})
	}
	heap.Init(&queue)
	result.queue = queue
	return result
}

func (ct *contextTask) addPair(
	ctx context.Context,
	key string,
	value meta.Value,
	curCost float64,
	level uint,
	dir ctxDir,
	isDirected bool,
) {
	if key == meta.KeyBack {
		// "back" is subset of "backward"
		return
	}
	isRefSet := key == meta.KeyBackward || key == meta.KeyForward
	edge := dirForward
	if key == meta.KeyBackward || (!isRefSet && meta.Inverse(key) != "") {
		edge = dirBackward
	}
	if dir&edge == 0 {
		return
	}
	newDir := dir
	if isDirected {
		newDir = edge
	}
	edgeCost := contextCost(key)
	if isRefSet {
		ct.addIDSet(ctx, curCost, edgeCost, level, newDir, value)
		return
	}
	if t := meta.Type(key); t == meta.TypeID {
		ct.addID(ctx, curCost+edgeCost, level, newDir, value)
	} else if t == meta.TypeIDSet {
		ct.addIDSet(ctx, curCost, edgeCost, level, newDir, value)
	}
}

var keyCosts = map[string]float64{
	meta.KeyFolge:         0.2,
	meta.KeyPrecursor:     0.2,
	meta.KeySequel:        0.4,
	meta.KeyPrequel:       0.4,
	meta.KeySuccessor:     0.8,
	meta.KeyPredecessor:   0.8,
	meta.KeySeeAlso:       0.8,
	meta.KeySubordinate:   1.2,
	meta.KeySuperordinate: 1.2,
}

func contextCost(key string) float64 {
	if cost, found := keyCosts[key]; found {
		return cost
	}
	if strings.HasSuffix(key, "-zid") {
		return 2.0
	}
	return 4.0
}

func (ct *contextTask) addID(
	ctx context.Context,
	newCost float64,
	level uint,
	dir ctxDir,
	value meta.Value,
) {
	if zid, errParse := id.Parse(string(value)); errParse == nil {
		if m := ct.port.FindMeta(ctx, zid); m != nil {
			ct.addMeta(m, newCost, level, dir)
		}
	}
}

func (ct *contextTask) addMeta(m *meta.Meta, newCost float64, level uint, dir ctxDir) {
	if m != nil && !ct.isExpanded(m.Zid, dir) {
		heap.Push(&ct.queue, ztlCtxItem{cost: newCost, meta: m, level: level + 1, dir: dir})
	}
}

// isExpanded reports whether the zettel was already expanded in all
// directions of dir.
func (ct *contextTask) isExpanded(zid id.Zid, dir ctxDir) bool {
	dirs, found := ct.expanded[zid]
	return found && dirs&dir == dir
}

func (ct *contextTask) addIDSet(
	ctx context.Context,
	curCost, edgeCost float64,
	level uint,
	dir ctxDir,
	value meta.Value,
) {
	elems := value.AsSlice()
	refCost := curCost + edgeCost*setRefCostFactor(len(elems))
	for _, val := range elems {
		ct.addID(ctx, refCost, level, dir, meta.Value(val))
	}
}

// setRefCostFactor returns the factor by which the cost of a reference is
// multiplied, if the reference is part of a set with numReferences elements.
func setRefCostFactor(numReferences int) float64 {
	nRefs := float64(numReferences)
	return nRefs * math.Log2(nRefs+1)
}

func (ct *contextTask) addTags(
	ctx context.Context,
	logger *slog.Logger,
	tagSeq iter.Seq[string],
	baseCost float64,
	level uint,
	dir ctxDir,
) {
	tags := slices.Collect(tagSeq)
	var zidSet roster.Roster[id.Zid]
	for _, tag := range tags {
		zs := ct.updateTagData(ctx, logger, tag)
		zidSet.Or(zs)
	}

	for zid := range zidSet.Values() {
		minEdgeCost := math.MaxFloat64
		costFactor := 1.1
		for _, tag := range tags {
			if tagZids := ct.tagZids[tag]; tagZids.Contains(zid) {
				minEdgeCost = min(minEdgeCost, tagCost(tagZids.Count()))
				costFactor /= 1.1
			}
		}
		ct.addMeta(ct.metaZid[zid], baseCost+minEdgeCost*costFactor, level, dir)
	}
}

func (ct *contextTask) updateTagData(
	ctx context.Context,
	logger *slog.Logger,
	tag string,
) (zids roster.Roster[id.Zid]) {
	if _, found := ct.tagMetas[tag]; found {
		return ct.tagZids[tag]
	}
	q := Parse(meta.KeyTags + webapi.SearchOperatorHas + tag +
		" " + webapi.OrderDirective + " " + webapi.ReverseDirective + " " + meta.KeyID)
	ml, err := ct.port.SelectMeta(ctx, nil, q)
	if err != nil {
		logger.DebugContext(ctx, "Error in SelectMeta ignored", "error", err, "query", q)
		ml = nil
	}
	ct.tagMetas[tag] = ml
	zids.Grow(len(ml))
	for _, m := range ml {
		zid := m.Zid
		zids.Insert(zid)
		if _, found := ct.metaZid[zid]; !found {
			ct.metaZid[zid] = m
		}
	}
	ct.tagZids[tag] = zids
	return zids
}

// tagCost returns the additional cost of following a tag that is shared by numTags zettel.
func tagCost(numTags int) float64 {
	nTags := float64(numTags)
	return nTags*math.Log2(nTags+1) - 1
}

// next returns the next zettel to expand. isNew is true, if the zettel was
// not returned before and must be added to the result.
func (ct *contextTask) next() (m *meta.Meta, cost float64, level uint, dir ctxDir, isNew bool) {
	for len(ct.queue) > 0 {
		item := heap.Pop(&ct.queue).(ztlCtxItem)
		zid := item.meta.Zid
		dirs, found := ct.expanded[zid]
		if found && dirs&item.dir == item.dir {
			continue
		}
		if ct.hasEnough(item.cost, item.level) {
			break
		}
		ct.expanded[zid] = dirs | item.dir
		return item.meta, item.cost, item.level, item.dir, !found
	}
	return nil, -1, 0, 0, false
}

func (ct *contextTask) hasEnough(cost float64, level uint) bool {
	cntResult := len(ct.expanded)
	if minCount := ct.minCount; 0 < minCount && minCount > cntResult {
		return false
	}
	if maxCount := ct.maxCount; 0 < maxCount && maxCount <= cntResult {
		return true
	}
	if level <= 1 {
		// Cost limit does not apply to start zettel and their direct neighbours.
		return false
	}
	maxCost := ct.maxCost
	return maxCost == 0.0 || maxCost <= cost
}
