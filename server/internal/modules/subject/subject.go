// Package subject gives each module its own pseudonym for an account (ADR 0030):
// stable, so the module can keep data per person, and unrelated from one module
// to the next, so two modules cannot tell they serve the same person. Nobody can
// go back from it to the account: the key never leaves the server.
package subject

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
)

// Of is the pseudonym of an account under a module's key.
func Of(key []byte, account id.ID) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("protoflix.subject\x00"))
	mac.Write(account.Bytes())
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:24])
}

// SettingKey is where a module's key is kept, sealed. The leading "_" keeps it
// apart from the module's own settings, whose keys start with a letter.
func SettingKey(moduleID string) string { return "module." + moduleID + "._subject" }

// Keys keeps the modules' keys, made on first use. Read each time, never kept in
// memory: once a module is purged, its next pseudonyms are new ones at once.
type Keys struct {
	store  modules.Store
	sealer modules.Sealer

	mu sync.Mutex // one key made for a module, not two
	// round counts the accounts gone since the start: a module that saw another
	// round has something new to forget.
	round atomic.Uint64
}

// Round says whether there is something new to forget.
func (k *Keys) Round() uint64 { return k.round.Load() }

// NewKeys returns the keys kept in the settings.
func NewKeys(store modules.Store, sealer modules.Sealer) *Keys {
	return &Keys{store: store, sealer: sealer}
}

// Of is an account's pseudonym for a module.
func (k *Keys) Of(ctx context.Context, moduleID string, account id.ID) (string, error) {
	if account == id.Nil {
		return "", errors.New("subject: no account")
	}
	key, err := k.key(ctx, moduleID)
	if err != nil {
		return "", err
	}
	return Of(key, account), nil
}

func (k *Keys) key(ctx context.Context, moduleID string) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	name := SettingKey(moduleID)
	vals, err := k.store.Settings(ctx, name)
	if err != nil {
		return nil, err
	}
	if raw, ok := vals[name]; ok {
		var sealed []byte
		if err := json.Unmarshal(raw, &sealed); err != nil {
			return nil, err
		}
		return k.sealer.Open(sealed, ad(name))
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	sealed, err := k.sealer.Seal(key, ad(name))
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(sealed)
	if err := k.store.Put(ctx, map[string]json.RawMessage{name: raw}, nil, time.Now().UTC()); err != nil {
		return nil, err
	}
	return key, nil
}

func ad(name string) []byte { return []byte("subject.key:" + name) }

// ForgetKey is where the pseudonyms a module must forget wait for it: a module
// may be stopped when an account goes.
func ForgetKey(moduleID string) string { return "module." + moduleID + "._forget" }

// maxPending bounds the waiting list of a module that never answers.
const maxPending = 1000

// ForgetAccount puts the account's pseudonym on the list of every module that
// has one: each may keep data under it, and is asked to drop them.
func (k *Keys) ForgetAccount(ctx context.Context, account id.ID) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	all, err := k.store.Settings(ctx, "module.")
	if err != nil {
		return err
	}
	writes := map[string]json.RawMessage{}
	for name, raw := range all {
		moduleID, ok := strings.CutSuffix(strings.TrimPrefix(name, "module."), "._subject")
		if !ok || moduleID == "" {
			continue
		}
		var sealed []byte
		if err := json.Unmarshal(raw, &sealed); err != nil {
			return err
		}
		key, err := k.sealer.Open(sealed, ad(name))
		if err != nil {
			return err
		}
		list := pendingIn(all[ForgetKey(moduleID)])
		if s := Of(key, account); !slices.Contains(list, s) {
			list = append(list, s)
		}
		if len(list) > maxPending {
			list = list[len(list)-maxPending:]
		}
		writes[ForgetKey(moduleID)], _ = json.Marshal(list)
	}
	if len(writes) == 0 {
		return nil
	}
	if err := k.store.Put(ctx, writes, nil, time.Now().UTC()); err != nil {
		return err
	}
	k.round.Add(1)
	return nil
}

func pendingIn(raw json.RawMessage) []string {
	var list []string
	if raw != nil {
		_ = json.Unmarshal(raw, &list)
	}
	return list
}

// Pending lists what a module must still forget.
func (k *Keys) Pending(ctx context.Context, moduleID string) ([]string, error) {
	vals, err := k.store.Settings(ctx, ForgetKey(moduleID))
	if err != nil {
		return nil, err
	}
	return pendingIn(vals[ForgetKey(moduleID)]), nil
}

// Forgotten takes off the list what the module has dropped.
func (k *Keys) Forgotten(ctx context.Context, moduleID string, done []string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	name := ForgetKey(moduleID)
	vals, err := k.store.Settings(ctx, name)
	if err != nil {
		return err
	}
	left := slices.DeleteFunc(pendingIn(vals[name]), func(s string) bool { return slices.Contains(done, s) })
	var raw json.RawMessage
	if len(left) > 0 {
		raw, _ = json.Marshal(left)
	}
	return k.store.Put(ctx, map[string]json.RawMessage{name: raw}, nil, time.Now().UTC())
}
