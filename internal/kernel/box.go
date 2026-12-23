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

package kernel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"sync"

	"zettelstore.de/z/internal/box"
	"zettelstore.de/z/internal/index"
)

type boxService struct {
	srvConfig
	mxService     sync.RWMutex
	manager       box.Manager
	createManager CreateBoxManagerFunc
	indexer       index.Indexer
	createIndexer CreateIndexerFunc
}

func (bs *boxService) Initialize(levelVar *slog.LevelVar, logger *slog.Logger) {
	bs.logLevelVar = levelVar
	bs.logger = logger
	bs.descr = descriptionMap{
		BoxDefaultDirType: {
			"Default directory box type",
			bs.noFrozen(func(val string) (any, error) {
				switch val {
				case BoxDirTypeNotify, BoxDirTypeSimple:
					return val, nil
				}
				return nil, errors.New("invalid directory type")
			}),
			true,
		},
		BoxURIs: {
			"Box URI",
			func(val string) (any, error) {
				uVal, err := url.Parse(val)
				if err != nil {
					return nil, err
				}
				switch uVal.Scheme {
				case "":
					uVal.Scheme = box.SchemeDirBox
				case box.SchemeCompBox, box.SchemeConstBox:
					return nil, fmt.Errorf("box scheme %q not allowed here", uVal.Scheme)

				case box.SchemeDirBox, box.SchemeFileBox, box.SchemeMemoryBox:
					// Very valid schemes here
				default:
					return nil, fmt.Errorf("unknown box scheme: %s", uVal.Scheme)
				}
				return uVal, nil
			},
			true,
		},
	}
	bs.next = interfaceMap{
		BoxDefaultDirType: BoxDirTypeNotify,
	}
}

func (bs *boxService) GetLogger() *slog.Logger { return bs.logger }
func (bs *boxService) GetLevel() slog.Level    { return bs.logLevelVar.Level() }
func (bs *boxService) SetLevel(l slog.Level)   { bs.logLevelVar.Set(l) }

func (bs *boxService) Start(kern *Kernel) error {
	boxURIs := make([]*url.URL, 0, 4)
	for i := 1; ; i++ {
		u := bs.GetNextConfig(BoxURIs + strconv.Itoa(i))
		if u == nil {
			break
		}
		boxURIs = append(boxURIs, u.(*url.URL))
	}
	bs.mxService.Lock()
	defer bs.mxService.Unlock()

	idx := bs.createIndexer(&kern.cfg, func(error) { kern.stopService(BoxService) })
	mgr, err := bs.createManager(boxURIs, kern.auth.manager, idx, &kern.cfg)
	if err != nil {
		bs.logger.Error("Unable to create manager")
		return err
	}

	bs.logger.Info("Start Index")
	idx.Start()
	bs.logger.Info("Start Manager", "location", mgr.Location())
	if err = mgr.Start(context.Background()); err != nil {
		bs.logger.Error("Unable to start manager")
		bs.logger.Info("Stop Index")
		idx.Stop()
		return err
	}
	kern.cfg.setBox(mgr)
	bs.manager = mgr
	bs.indexer = idx
	return nil
}

func (bs *boxService) IsStarted() bool {
	bs.mxService.RLock()
	defer bs.mxService.RUnlock()
	return bs.manager != nil
}

func (bs *boxService) Stop(*Kernel) {
	bs.mxService.RLock()
	mgr := bs.manager
	idx := bs.indexer
	bs.mxService.RUnlock()

	bs.logger.Info("Stop Manager")
	mgr.Stop(context.Background())
	bs.logger.Info("Stop Indexer")
	idx.Stop()

	bs.mxService.Lock()
	bs.manager = nil
	bs.indexer = nil
	bs.mxService.Unlock()
}

func (bs *boxService) GetStatistics() []KeyValue {
	bs.mxService.RLock()
	mgr := bs.manager
	idx := bs.indexer
	bs.mxService.RUnlock()
	if mgr == nil || idx == nil {
		return nil
	}
	var bxst box.Stats
	mgr.ReadStats(&bxst)
	idxst := index.Stats{
		Failure:        "n/a",
		RebuildFailure: "n/a",
	}
	idx.ReadStats(&idxst)

	result := make([]KeyValue, 0, 22+len(idxst.WordCount))
	result = append(result, []KeyValue{
		{Key: "Read-only", Value: strconv.FormatBool(bxst.ReadOnly)},
		{Key: "Managed boxes", Value: strconv.Itoa(bxst.NumManagedBoxes)},
		{Key: "Zettel (total)", Value: strconv.Itoa(bxst.ZettelTotal)},

		{Key: "Ready", Value: fmt.Sprint(idxst.Ready)},
		{Key: "Building", Value: fmt.Sprint(idxst.Building)},
		{Key: "Build duration", Value: idxst.BuildDuration.String()},
		{Key: "Build number", Value: strconv.FormatUint(idxst.NumRebuild, 10)},
		{Key: "Build failed", Value: strconv.Itoa(idxst.BuildFailed)},
		{Key: "Failure", Value: idxst.Failure},
		{Key: "Rebuild failure", Value: idxst.RebuildFailure},
		{Key: "Zettel", Value: strconv.Itoa(idxst.NumZettel)},
		{Key: "Dropped zettel", Value: strconv.FormatUint(idxst.DroppedZettel, 10)},
		{Key: "Words / Fragments", Value: strconv.Itoa(idxst.NumWords)},
		{Key: "Long Word Store", Value: strconv.Itoa(idxst.Vocabulary)},
		{Key: "URLs", Value: strconv.Itoa(idxst.NumURLs)},
		{Key: "Updated zettel", Value: strconv.FormatUint(idxst.UpdatedZettel, 10)},
		{Key: "Removed zettel", Value: strconv.FormatUint(idxst.RemovedZettel, 10)},
		{Key: "Enrichments", Value: strconv.FormatUint(idxst.EnrichCount, 10)},
		{Key: "Failed enrichments", Value: strconv.FormatUint(idxst.EnrichMissed, 10)},
	}...)

	sizes := slices.Collect(maps.Keys(idxst.WordCount))
	slices.Sort(sizes)
	smallCount, totalCount := 0, 0
	for _, size := range sizes {
		count := idxst.WordCount[size]
		if size <= 14 {
			smallCount += count
		}
		totalCount += count
		result = append(result, KeyValue{
			Key:   "Word size " + strconv.Itoa(int(size)),
			Value: strconv.Itoa(count),
		})
	}
	result = append(result, []KeyValue{
		{Key: "All words", Value: strconv.Itoa(totalCount)},
		{Key: "Small words", Value: strconv.Itoa(smallCount)},
		{Key: "Long words", Value: strconv.Itoa(totalCount - smallCount)},
	}...)
	return result
}

func (bs *boxService) dumpIndex(w io.Writer) {
	bs.mxService.RLock()
	idx := bs.indexer
	bs.mxService.RUnlock()
	if idx != nil {
		idx.Dump(w)
	}
}

func (bs *boxService) Refresh() error {
	bs.mxService.RLock()
	mgr := bs.manager
	bs.mxService.RUnlock()
	if mgr != nil {
		return bs.manager.Refresh(context.Background())
	}
	return nil
}
