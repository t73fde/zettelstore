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
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"t73f.de/r/zero/roster"
	"t73f.de/r/zsc/domain/id"
	"t73f.de/r/zsc/domain/meta"

	"zettelstore.de/z/internal/auth"
	"zettelstore.de/z/internal/box"
	"zettelstore.de/z/internal/config"
	"zettelstore.de/z/internal/logging"
)

type configService struct {
	srvConfig
	mxService sync.RWMutex
	orig      *meta.Meta
	manager   box.Manager
}

// Predefined Metadata keys for runtime configuration
// See: https://zettelstore.de/manual/h/00001004020000
const (
	keyDefaultCopyright   = "default-copyright"
	keyDefaultLicense     = "default-license"
	keyDefaultVisibility  = "default-visibility"
	keyExpertMode         = "expert-mode"
	keyMarkdownDialect    = "markdown-dialect"
	keyMaxTransclusions   = "max-transclusions"
	keyMinZidSearchDigits = "min-zid-search-digits"
	keySiteName           = "site-name"
	keyZettelFileSyntax   = "zettel-file-syntax"
)

const (
	defaultHTMLInsecurity     = config.NoHTML
	defaultMaxTransclusions   = 1024
	defaultMinZidSearchDigits = 4
	defaultSiteName           = "Zettelstore"
)

var errUnknownVisibility = errors.New("unknown visibility")

func (cs *configService) Initialize(levelVar *slog.LevelVar, logger *slog.Logger) {
	cs.logLevelVar = levelVar
	cs.logger = logger
	cs.descr = descriptionMap{
		keyDefaultCopyright: {"Default copyright", parseString, true},
		keyDefaultLicense:   {"Default license", parseString, true},
		keyDefaultVisibility: {
			"Default zettel visibility",
			func(val string) (any, error) {
				vis := meta.Value(val).AsVisibility()
				if vis == meta.VisibilityUnknown {
					return nil, errUnknownVisibility
				}
				return vis, nil
			},
			true,
		},
		keyExpertMode:          {"Expert mode", parseBool, true},
		config.KeyFooterZettel: {"Footer Zettel", parseInvalidZid, true},
		config.KeyHomeZettel:   {"Home zettel", parseZid, true},
		ConfigInsecureHTML: {
			"Insecure HTML",
			cs.noFrozen(func(val string) (any, error) {
				switch val {
				case ConfigSyntaxHTML:
					return config.SyntaxHTML, nil
				case ConfigMarkdownHTML:
					return config.MarkdownHTML, nil
				case ConfigZmkHTML:
					return config.ZettelmarkupHTML, nil
				}
				return config.NoHTML, nil
			}),
			true,
		},
		meta.KeyLang: {"Language", parseString, true},
		keyMarkdownDialect: {
			"Default markdown dialect",
			func(val string) (any, error) {
				if strings.TrimSpace(val) == meta.ValueSyntaxEMark {
					return val, nil
				}
				return meta.ValueSyntaxCMark, nil
			}, true,
		},
		keyMaxTransclusions: {"Maximum number of transclusions", parseInt, true},
		keyMinZidSearchDigits: {
			"Minimum Zid search digits",
			func(val string) (any, error) {
				i, err := strconv.Atoi(val)
				if err == nil && 1 <= i && i <= 14 {
					return i, nil
				}
				return defaultMinZidSearchDigits, nil
			},
			true,
		},
		ConfigSxMaxNesting: {"Maximum nesting of Sx calls", parseInt, true},
		keySiteName:        {"Site name", parseString, true},
		keyZettelFileSyntax: {
			"Zettel file syntax",
			func(val string) (any, error) {
				return roster.Collect(strings.FieldsSeq(val)), nil
			},
			true,
		},
		config.KeyListsMenuZettel:      {"Lists menu", parseZid, true},
		config.KeyShowBackLinks:        {"Show back links", parseString, true},
		config.KeyShowFolgeLinks:       {"Show folge links", parseString, true},
		config.KeyShowSequelLinks:      {"Show sequel links", parseString, true},
		config.KeyShowSubordinateLinks: {"Show subordinate links", parseString, true},
		config.KeyShowSuccessorLinks:   {"Show successor links", parseString, true},
	}
	cs.next = interfaceMap{
		keyDefaultCopyright:            "",
		keyDefaultLicense:              "",
		keyDefaultVisibility:           meta.VisibilityLogin,
		keyExpertMode:                  false,
		config.KeyFooterZettel:         id.Invalid,
		config.KeyHomeZettel:           id.ZidDefaultHome,
		ConfigInsecureHTML:             defaultHTMLInsecurity,
		meta.KeyLang:                   meta.ValueLangEN,
		keyMarkdownDialect:             meta.ValueSyntaxCMark,
		keyMaxTransclusions:            defaultMaxTransclusions,
		keyMinZidSearchDigits:          defaultMinZidSearchDigits,
		keySiteName:                    defaultSiteName,
		ConfigSxMaxNesting:             32 * 1024,
		keyZettelFileSyntax:            roster.New[string](),
		config.KeyListsMenuZettel:      id.ZidTOCListsMenu,
		config.KeyShowBackLinks:        "",
		config.KeyShowFolgeLinks:       "",
		config.KeyShowSequelLinks:      "",
		config.KeyShowSubordinateLinks: "",
		config.KeyShowSuccessorLinks:   "",
	}
}

func (cs *configService) GetLogger() *slog.Logger { return cs.logger }
func (cs *configService) GetLevel() slog.Level    { return cs.logLevelVar.Level() }
func (cs *configService) SetLevel(l slog.Level)   { cs.logLevelVar.Set(l) }

func (cs *configService) Start(*Kernel) error {
	cs.logger.Info("Start Service")
	data := meta.New(id.ZidConfiguration)
	for _, kv := range cs.GetNextConfigList() {
		data.Set(kv.Key, meta.Value(kv.Value))
	}
	cs.mxService.Lock()
	cs.orig = data
	cs.mxService.Unlock()
	return nil
}

func (cs *configService) IsStarted() bool {
	cs.mxService.RLock()
	defer cs.mxService.RUnlock()
	return cs.orig != nil
}

func (cs *configService) Stop(*Kernel) {
	cs.logger.Info("Stop Service")
	cs.mxService.Lock()
	cs.orig = nil
	cs.manager = nil
	cs.mxService.Unlock()
}

func (*configService) GetStatistics() []KeyValue { return nil }

func (cs *configService) setBox(mgr box.Manager) {
	cs.mxService.Lock()
	cs.manager = mgr
	cs.mxService.Unlock()
	mgr.RegisterObserver(cs.observe)
	cs.observe(box.UpdateInfo{Box: mgr, Reason: box.OnZettel, Zid: id.ZidConfiguration})
}

func (cs *configService) doUpdate(p box.BaseBox) error {
	if p == nil {
		return nil
	}
	z, err := p.GetZettel(box.NoEnrichContext(context.Background()), id.ZidConfiguration)
	logging.LogTrace(cs.logger, "got config meta", logging.Err(err))
	if err != nil {
		return err
	}
	m := z.Meta
	cs.mxService.Lock()
	for key := range cs.orig.AllUser() {
		var setErr error
		if val, ok := m.Get(key); ok {
			setErr = cs.SetConfig(key, string(val))
		} else if defVal, defFound := cs.orig.Get(key); defFound {
			setErr = cs.SetConfig(key, string(defVal))
		}
		if err == nil && setErr != nil && setErr != errAlreadyFrozen {
			err = fmt.Errorf("%w (key=%q)", setErr, key)
		}
	}
	cs.mxService.Unlock()
	cs.SwitchNextToCur() // Poor man's restart
	return err
}

func (cs *configService) observe(ci box.UpdateInfo) {
	if (ci.Reason != box.OnZettel && ci.Reason != box.OnDelete) || ci.Zid == id.ZidConfiguration {
		cs.logger.Debug("observe", "reason", ci.Reason, "zid", ci.Zid)
		go func() {
			cs.mxService.RLock()
			mgr := cs.manager
			cs.mxService.RUnlock()
			var err error
			if mgr != nil {
				err = cs.doUpdate(mgr)
			} else {
				err = cs.doUpdate(ci.Box)
			}
			if err != nil {
				cs.logger.Error("update config", "err", err)
			}
		}()
	}
}

// --- config.Config

func (cs *configService) Get(ctx context.Context, m *meta.Meta, key string) string {
	if m != nil {
		if val, found := m.Get(key); found {
			return string(val)
		}
	}
	if user := auth.GetCurrentUser(ctx); user != nil {
		if val, found := user.Get(key); found {
			return string(val)
		}
	}
	result := cs.GetCurConfig(key)
	if result == nil {
		return ""
	}
	switch val := result.(type) {
	case string:
		return val
	case bool:
		if val {
			return meta.ValueTrue
		}
		return meta.ValueFalse
	case id.Zid:
		return val.String()
	case int:
		return strconv.Itoa(val)
	case []string:
		return strings.Join(val, " ")
	case meta.Visibility:
		return val.String()
	case fmt.Stringer:
		return val.String()
	case fmt.GoStringer:
		return val.GoString()
	}
	return fmt.Sprintf("%v", result)
}

// AddDefaultValues enriches the given meta data with its default values.
func (cs *configService) AddDefaultValues(ctx context.Context, m *meta.Meta) *meta.Meta {
	if cs == nil {
		return m
	}
	result := m
	cs.mxService.RLock()
	if _, found := m.Get(meta.KeyCopyright); !found {
		result = updateMeta(result, m, meta.KeyCopyright, cs.GetCurConfig(keyDefaultCopyright).(string))
	}
	if _, found := m.Get(meta.KeyLang); !found {
		result = updateMeta(result, m, meta.KeyLang, cs.Get(ctx, nil, meta.KeyLang))
	}
	if _, found := m.Get(meta.KeyLicense); !found {
		result = updateMeta(result, m, meta.KeyLicense, cs.GetCurConfig(keyDefaultLicense).(string))
	}
	if _, found := m.Get(meta.KeyVisibility); !found {
		result = updateMeta(result, m, meta.KeyVisibility, cs.GetCurConfig(keyDefaultVisibility).(meta.Visibility).String())
	}
	cs.mxService.RUnlock()
	return result
}
func updateMeta(result, m *meta.Meta, key string, val string) *meta.Meta {
	if result == m {
		result = m.Clone()
	}
	result.Set(key, meta.Value(val))
	return result
}

func (cs *configService) HTMLInsecurity() config.HTMLInsecurity {
	if htmlInSec, ok := cs.GetCurConfig(ConfigInsecureHTML).(config.HTMLInsecurity); ok {
		return htmlInSec
	}
	return defaultHTMLInsecurity
}

// SiteName returns the current value of the "site-name" key.
func (cs *configService) SiteName() string {
	if siteName, ok := cs.GetCurConfig(keySiteName).(string); ok {
		return siteName
	}
	return defaultSiteName
}

// MaxTransclusions return the maximum number of indirect transclusions.
func (cs *configService) MaxTransclusions() int {
	if mt, ok := cs.GetCurConfig(keyMaxTransclusions).(int); ok {
		return mt
	}
	return defaultMaxTransclusions
}

// MinZidSearchDigits return the minimum number of digits to include a number
// into the search for a zettel identifier.
func (cs *configService) MinZidSearchDigits() int {
	if mt, ok := cs.GetCurConfig(keyMinZidSearchDigits).(int); ok {
		return mt
	}
	return defaultMinZidSearchDigits
}

// IsZettelFileSyntax returns true, if zettel with given syntax should be stored in a .zettel file.
func (cs *configService) IsZettelFileSyntax(syntax string) bool {
	if zfs := cs.GetCurConfig(keyZettelFileSyntax); zfs != nil {
		if syntaxSet, ok := zfs.(roster.Roster[string]); ok {
			if syntaxSet.Contains(syntax) {
				return true
			}
			return syntaxSet.Contains("*")
		}
	}
	return false
}

// MarkdownDialect returns the default markdown dialect to be used for syntax "md" and "markdown".
func (cs *configService) MarkdownDialect() string {
	if mode, ok := cs.GetCurConfig(keyMarkdownDialect).(string); ok {
		return mode
	}
	return meta.ValueSyntaxCMark
}

// --- config.AuthConfig

// IsSimpleMode returns true if system runs in simple-mode.
func (*configService) IsSimpleMode() bool {
	isSimple, ok := Main.core.GetCurConfig(CoreSimpleMode).(bool)
	return !ok || isSimple
}

// IsExpertMode returns the current value of the "expert-mode" key.
func (cs *configService) IsExpertMode() bool {
	isExpert, ok := cs.GetCurConfig(keyExpertMode).(bool)
	return ok && isExpert
}

// GetVisibility returns the visibility value, or "login" if none is given.
func (cs *configService) GetVisibility(m *meta.Meta) meta.Visibility {
	if val, ok := m.Get(meta.KeyVisibility); ok {
		if vis := val.AsVisibility(); vis != meta.VisibilityUnknown {
			return vis
		}
	}

	vis := cs.GetCurConfig(keyDefaultVisibility).(meta.Visibility)
	if vis != meta.VisibilityUnknown {
		return vis
	}
	cs.mxService.RLock()
	val, _ := cs.orig.Get(keyDefaultVisibility)
	vis = val.AsVisibility()
	cs.mxService.RUnlock()
	return vis
}
