package rewrite

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"agy-unlocker/internal/vault"
)

func IsInitPath(reqPath string) bool {
	lp := strings.ToLower(reqPath)
	needle := ":" + strings.ToLower(vault.S(vault.KRpcLoad))
	idx := strings.Index(lp, needle)
	if idx < 0 {
		return false
	}
	end := idx + len(needle)
	return end == len(lp) || lp[end] == '?' || lp[end] == '/'
}

func IsStreamPath(reqPath string) bool {
	lp := strings.ToLower(reqPath)
	return strings.Contains(lp, strings.ToLower(vault.S(vault.KRpcStream))) || strings.Contains(lp, "alt=sse")
}

func ClassifyRoute(reqPath string) string {
	lp := strings.ToLower(reqPath)
	switch {
	case IsInitPath(lp):
		return "init"
	case strings.Contains(lp, ":"+strings.ToLower(vault.S(vault.KRpcOnboard))):
		return "onboard"
	case strings.Contains(lp, ":"+strings.ToLower(vault.S(vault.KRpcModels))):
		return "models"
	case strings.Contains(lp, ":"+strings.ToLower(vault.S(vault.KRpcUserInfo))):
		return "profile"
	case IsStreamPath(lp) || strings.Contains(lp, ":"+strings.ToLower(vault.S(vault.KRpcGen))):
		return "chat"
	default:
		return ""
	}
}

func Decompress(raw []byte, contentEncoding string) ([]byte, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimSpace(contentEncoding)) {
	case "", "identity":
		return raw, nil
	case "gzip", "x-gzip":
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		defer zr.Close()
		return io.ReadAll(zr)
	case "deflate":
		fr := flate.NewReader(bytes.NewReader(raw))
		defer fr.Close()
		return io.ReadAll(fr)
	default:
		return nil, fmt.Errorf("unsupported encoding")
	}
}

type Result struct {
	PatchedBytes []byte
	Changed      bool
	HasTier      bool
	RemovedCount int
	AddedAllow   bool
	RawSize      int
	PatchedSize  int
}

func ProcessPayload(plainJSON []byte) (*Result, error) {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(plainJSON))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("empty payload")
	}

	kCurrent := vault.S(vault.KKeyCurrentTier)
	kAllowed := vault.S(vault.KKeyAllowed)
	kInelig := vault.S(vault.KKeyIneligible)
	kTierId := vault.S(vault.KKeyTierId)
	kId := vault.S(vault.KKeyId)
	kName := vault.S(vault.KKeyName)
	kIsDefault := vault.S(vault.KKeyIsDefault)
	vFree := vault.S(vault.KValFreeTier)
	vBrand := vault.S(vault.KValBrandName)

	res := &Result{
		RawSize: len(plainJSON),
	}
	if ct, ok := m[kCurrent].(map[string]any); ok {
		if id, ok := ct[kId].(string); ok && id != "" {
			res.HasTier = true
		}
	}

	if rawList, ok := m[kInelig].([]any); ok && len(rawList) > 0 {
		kept := make([]any, 0, len(rawList))
		for _, item := range rawList {
			obj, ok := item.(map[string]any)
			if !ok {
				kept = append(kept, item)
				continue
			}
			tid, _ := obj[kTierId].(string)
			clean := strings.ToLower(strings.TrimSpace(tid))
			if clean == "" || clean == vFree {
				res.Changed = true
				res.RemovedCount++
				continue
			}
			kept = append(kept, item)
		}
		if len(kept) == 0 {
			delete(m, kInelig)
		} else {
			m[kInelig] = kept
		}
	}

	var allowed []any
	if existing, ok := m[kAllowed].([]any); ok {
		allowed = existing
	}
	hasFree := false
	for _, item := range allowed {
		if obj, ok := item.(map[string]any); ok {
			if id, _ := obj[kId].(string); id == vFree {
				hasFree = true
			}
		}
	}
	if !hasFree {
		allowed = append(allowed, map[string]any{
			kId:        vFree,
			kName:      vBrand,
			kIsDefault: len(allowed) == 0,
		})
		m[kAllowed] = allowed
		res.Changed = true
		res.AddedAllow = true
	}

	out, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	res.PatchedBytes = out
	res.PatchedSize = len(out)
	return res, nil
}
