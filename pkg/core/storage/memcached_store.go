package storage

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
)

// MemCachedStore is a wrapper around persistent store that caches all changes
// being made for them to be later flushed in one batch.
type MemCachedStore struct {
	MemoryStore

	private bool
	// plock protects Persist from double entrance.
	plock sync.Mutex
	// Persistent Store.
	ps Store
	// View holds an opened read-only transaction to the persistent Store in
	// case if created by the caller. It's the caller's responsibility to close
	// the View once the current instance of MemCachedStore is released.
	View IView
	// closeView denotes whether the attached View should be closed on
	// finalisation of this instance of MemCachedStore.
	//closeView bool
}

type (
	// KeyValue represents key-value pair.
	KeyValue struct {
		Key   []byte
		Value []byte
	}

	// KeyValueExists represents key-value pair with indicator whether the item
	// exists in the persistent storage.
	KeyValueExists struct {
		KeyValue

		Exists bool
	}

	// MemBatch represents a changeset to be persisted.
	MemBatch struct {
		Put     []KeyValueExists
		Deleted []KeyValueExists
	}
)

// NewMemCachedStore creates a new MemCachedStore object.
func NewMemCachedStore(lower Store) *MemCachedStore {
	return &MemCachedStore{
		MemoryStore: *NewMemoryStore(),
		ps:          lower,
	}
}

// Finalize releases RO DB view occupied by the current private instance of
// MemCachedStore.
func (s *MemCachedStore) Finalize() error {
	if s.View != nil {
		err := s.View.Close()
		if err != nil {
			return fmt.Errorf("failed to close DB view: %w", err)
		}
		s.View = nil
	}
	return nil
}

// NewPrivateMemCachedStore creates a new private (unlocked) MemCachedStore object.
// Private cached stores are closed after Persist. If lower is a MemCachedStore
// with an opened view, the view is shared with the new store (but is not owned
// by it).
func NewPrivateMemCachedStore(lower Store) *MemCachedStore {
	var view IView
	if cache, ok := lower.(*MemCachedStore); ok {
		view = cache.View
	}
	return &MemCachedStore{
		MemoryStore: *NewMemoryStore(),
		private:     true,
		ps:          lower,
		View:        view,
	}
}

// NewPrivateMemCachedStoreWithView is similar to NewPrivateMemCachedStore, but
// it opens a new read-only view of the lower persistent Store that is used for
// all read operations. The view must be released via Finalize.
func NewPrivateMemCachedStoreWithView(lower Store) *MemCachedStore {
	view, err := lower.BeginView()
	if err != nil {
		panic(fmt.Errorf("failed to initialize read transaction to lower persistent storage: %w", err))
	}
	s := NewPrivateMemCachedStore(lower)
	s.View = view
	return s
}

// lock write-locks non-private store.
func (s *MemCachedStore) lock() {
	if !s.private {
		s.mut.Lock()
	}
}

// unlock unlocks non-private store.
func (s *MemCachedStore) unlock() {
	if !s.private {
		s.mut.Unlock()
	}
}

// rlock read-locks non-private store.
func (s *MemCachedStore) rlock() {
	if !s.private {
		s.mut.RLock()
	}
}

// runlock drops read lock for non-private stores.
func (s *MemCachedStore) runlock() {
	if !s.private {
		s.mut.RUnlock()
	}
}

// BeginView implements the Store interface.
func (s *MemCachedStore) BeginView() (IView, error) {
	s.rlock()
	defer s.runlock()
	// TODO: @roman-khimov, here we need a mutex to avoid concurrent access to s.ps
	// (which may be changed by [persist]). Do we need to use s.plock instead? It's not
	// quite correct since s.plock is used for persist protection only, but at the same
	// time looks like s.rlock may be excessive.
	return s.ps.BeginView()
}

// Get offers get functionality over underlying DB.
func (s *MemCachedStore) Get(key []byte) ([]byte, error) {
	s.rlock()
	defer s.runlock()
	var (
		view = s.View
		err  error
	)
	if view == nil {
		view, err = s.ps.BeginView()
		if err != nil {
			return nil, err
		}
		defer view.Close()
	}
	return s.getInternal(view, key)
}

// GetWithView implements the Store interface. It is not designated for the
// external usage. Use Get instead.
func (s *MemCachedStore) GetWithView(view IView, key []byte) ([]byte, error) {
	s.rlock()
	defer s.runlock()
	return s.getInternal(view, key)
}

// getInternal is an internal unprotected version of Get and GetWithView. It's the
// caller's responsibility to hold s.mut.
func (s *MemCachedStore) getInternal(view IView, key []byte) ([]byte, error) {
	m := s.chooseMap(key)
	if val, ok := m[string(key)]; ok {
		if val == nil {
			return nil, ErrKeyNotFound
		}
		return val, nil
	}
	return s.ps.GetWithView(view, key)
}

// Put puts new KV pair into the store.
func (s *MemCachedStore) Put(key, value []byte) {
	newKey := string(key)
	vcopy := bytes.Clone(value)
	s.lock()
	put(s.chooseMap(key), newKey, vcopy)
	s.unlock()
}

// Delete drops KV pair from the store. Never returns an error.
func (s *MemCachedStore) Delete(key []byte) {
	newKey := string(key)
	s.lock()
	put(s.chooseMap(key), newKey, nil)
	s.unlock()
}

// GetBatch returns currently accumulated changeset.
func (s *MemCachedStore) GetBatch() *MemBatch {
	s.rlock()
	defer s.runlock()
	var (
		view = s.View
		err  error
	)
	if view == nil {
		view, err = s.ps.BeginView()
		if err != nil {
			panic(err)
		}
		defer view.Close()
	}
	var b MemBatch

	b.Put = make([]KeyValueExists, 0, len(s.mem)+len(s.stor))
	b.Deleted = make([]KeyValueExists, 0)
	for _, m := range []map[string][]byte{s.mem, s.stor} {
		for k, v := range m {
			key := []byte(k)
			_, err := s.ps.GetWithView(view, key)
			if v == nil {
				b.Deleted = append(b.Deleted, KeyValueExists{KeyValue: KeyValue{Key: key}, Exists: err == nil})
			} else {
				b.Put = append(b.Put, KeyValueExists{KeyValue: KeyValue{Key: key, Value: v}, Exists: err == nil})
			}
		}
	}
	return &b
}

// PutChangeSet implements the Store interface. Never returns an error.
func (s *MemCachedStore) PutChangeSet(puts map[string][]byte, stores map[string][]byte) error {
	s.lock()
	s.putChangeSet(puts, stores)
	s.unlock()
	return nil
}

// Seek offers the DB seek functionality. See Store comments for behaviour details.
func (s *MemCachedStore) Seek(rng SeekRange, cont func(k, v []byte) bool) {
	ps, memRes := s.prepareSeekMemSnapshot(rng)
	var (
		view = s.View
		err  error
	)
	if view == nil {
		view, err = ps.BeginView()
		if err != nil {
			panic(err)
		}
		defer view.Close()
	}
	performSeek(context.Background(), view, ps, memRes, rng, false, cont)
}

// SeekWithView implements the Store interface. It is not designated for the
// external usage. Use Seek instead.
func (s *MemCachedStore) SeekWithView(view IView, rng SeekRange, cont func(k, v []byte) bool) {
	ps, memRes := s.prepareSeekMemSnapshot(rng)
	performSeek(context.Background(), view, ps, memRes, rng, false, cont)
}

// GetStorageChanges returns all current storage changes. It can only be done for private
// MemCachedStore.
func (s *MemCachedStore) GetStorageChanges() map[string][]byte {
	if !s.private {
		panic("GetStorageChanges called on shared MemCachedStore")
	}
	return s.stor
}

// SeekAsync returns non-buffered channel with matching KeyValue pairs. Key and
// value slices may not be copied and may be modified. SeekAsync can guarantee
// that key-value items are sorted by key in ascending way.
func (s *MemCachedStore) SeekAsync(ctx context.Context, rng SeekRange, cutPrefix bool) chan KeyValue {
	res := make(chan KeyValue)
	ps, memRes := s.prepareSeekMemSnapshot(rng)
	var (
		view      = s.View
		closeView bool
		err       error
	)
	if view == nil {
		view, err = ps.BeginView()
		if err != nil {
			panic(err)
		}
		closeView = true
	}
	go func() {
		if closeView {
			defer view.Close()
		}
		performSeek(ctx, view, ps, memRes, rng, cutPrefix, func(k, v []byte) bool {
			select {
			case <-ctx.Done():
				return false
			case res <- KeyValue{Key: k, Value: v}:
				return true
			}
		})
		close(res)
	}()

	return res
}

// prepareSeekMemSnapshot prepares memory store snapshot of `stor`/`mem` in order
// not to hold the lock over MemCachedStore throughout the whole Seek operation.
// The results of prepareSeekMemSnapshot can be safely used as performSeek arguments.
func (s *MemCachedStore) prepareSeekMemSnapshot(rng SeekRange) (Store, []KeyValueExists) {
	var memRes []KeyValueExists
	sPrefix := string(rng.Prefix)
	lPrefix := len(sPrefix)
	sStart := string(rng.Start)
	isKeyOK := func(key string) bool {
		return strings.HasPrefix(key, sPrefix) && (rng.Start == nil || cmp.Compare(key[lPrefix:], sStart) >= 0)
	}
	if rng.Backwards {
		isKeyOK = func(key string) bool {
			return strings.HasPrefix(key, sPrefix) && (rng.Start == nil || cmp.Compare(key[lPrefix:], sStart) <= 0)
		}
	}
	s.rlock()
	m := s.chooseMap(rng.Prefix)
	for k, v := range m {
		if isKeyOK(k) {
			memRes = append(memRes, KeyValueExists{
				KeyValue: KeyValue{
					Key:   []byte(k),
					Value: v,
				},
				Exists: v != nil,
			})
		}
	}
	ps := s.ps
	s.runlock()
	return ps, memRes
}

// performSeek is internal representations of Seek* capable of seeking for the given key
// and supporting early stop using provided context. `ps` is a captured underlying
// persistent storage. `memRes` is a snapshot of suitable cached items prepared
// by prepareSeekMemSnapshot.
//
// `cutPrefix` denotes whether provided key needs to be cut off the resulting keys.
// `rng` specifies prefix items must match and point to start seeking from. Backwards
// seeking from some point is supported with corresponding `rng` field set.
func performSeek(ctx context.Context, view IView, ps Store, memRes []KeyValueExists, rng SeekRange, cutPrefix bool, cont func(k, v []byte) bool) {
	lPrefix := len(string(rng.Prefix))
	var cmpFunc = getCmpFunc(rng.Backwards)

	// Sort memRes items for further comparison with ps items.
	slices.SortFunc(memRes, func(a, b KeyValueExists) int {
		return cmpFunc(a.Key, b.Key)
	})

	var (
		done    bool
		iMem    int
		kvMem   KeyValueExists
		haveMem bool
	)
	if iMem < len(memRes) {
		kvMem = memRes[iMem]
		haveMem = true
		iMem++
	}
	// Merge results of seek operations in ascending order. It returns whether iterating
	// should be continued.
	mergeFunc := func(k, v []byte) bool {
		if done {
			return false
		}
		kvPs := KeyValue{
			Key:   bytes.Clone(k),
			Value: bytes.Clone(v),
		}
		for {
			select {
			case <-ctx.Done():
				done = true
				return false
			default:
				var isMem = haveMem && cmpFunc(kvMem.Key, kvPs.Key) < 0
				if isMem {
					if kvMem.Exists {
						if cutPrefix {
							kvMem.Key = kvMem.Key[lPrefix:]
						}
						if !cont(kvMem.Key, kvMem.Value) {
							done = true
							return false
						}
					}
					if iMem < len(memRes) {
						kvMem = memRes[iMem]
						haveMem = true
						iMem++
					} else {
						haveMem = false
					}
				} else {
					if !bytes.Equal(kvMem.Key, kvPs.Key) {
						if cutPrefix {
							kvPs.Key = kvPs.Key[lPrefix:]
						}
						if !cont(kvPs.Key, kvPs.Value) {
							done = true
							return false
						}
					}
					return true
				}
			}
		}
	}
	if rng.SearchDepth == 0 || rng.SearchDepth > 1 {
		if rng.SearchDepth > 1 {
			rng.SearchDepth--
		}
		ps.SeekWithView(view, rng, mergeFunc)
	}

	if !done && haveMem {
	loop:
		for i := iMem - 1; i < len(memRes); i++ {
			select {
			case <-ctx.Done():
				break loop
			default:
				kvMem = memRes[i]
				if kvMem.Exists {
					if cutPrefix {
						kvMem.Key = kvMem.Key[lPrefix:]
					}
					if !cont(kvMem.Key, kvMem.Value) {
						break loop
					}
				}
			}
		}
	}
}

// Persist flushes all the MemoryStore contents into the (supposedly) persistent
// store ps. MemCachedStore remains accessible for the most part of this action
// (any new changes will be cached in memory).
func (s *MemCachedStore) Persist() (int, error) {
	return s.persist(false)
}

// PersistSync flushes all the MemoryStore contents into the (supposedly) persistent
// store ps. It's different from Persist in that it blocks MemCachedStore completely
// while flushing things from memory to persistent store.
func (s *MemCachedStore) PersistSync() (int, error) {
	return s.persist(true)
}

// PersistPrivate flushes the content of every private into MemCachedStore s
// supposedly that s is an underlying persistent store of every private.
// MemCachedStore remains accessible for the most part of this action
// (any new changes will be cached in memory) as far as every private.
// However, PersistPrivate relies on fact that every private is a private
// wrapper around s and every private will be disposed after persist, so further
// usages of private is no-op.
func (s *MemCachedStore) PersistPrivate(private ...*MemCachedStore) int {
	var keys int
	for i, p := range private {
		if !p.private {
			panic(fmt.Sprintf("memcached store %d is not private", i)) // program bug
		} /* // Not an option anymore, lower store is changed by BC persisting routine every persist.
		if p.ps.(*MemCachedStore) != s {
			panic(fmt.Sprintf("persistent layer mismatch for memcached store %d", i)) // program bug
		}*/
		keys += len(p.mem) + len(p.stor)
	} /*
		// TODO: kludge;
		private[0].Finalize()
		for _, p := range private {
			_ = p.Finalize() // TODO: err
		}*/
	if keys == 0 {
		return 0
	}
	s.lock()
	for _, p := range private {
		s.putChangeSet(p.mem, p.stor)
		p.mem = nil
		p.stor = nil
	}
	s.unlock()

	return keys
}

func (s *MemCachedStore) persist(isSync bool) (int, error) {
	var err error
	var keys int

	if s.private {
		keys = len(s.mem) + len(s.stor)
		if keys == 0 {
			return 0, nil
		}
		err = s.ps.PutChangeSet(s.mem, s.stor)
		if err != nil {
			return 0, err
		}
		// For private stores it's OK to erase these maps since no one will use them after persist.
		s.mem = nil
		s.stor = nil
		return keys, nil
	}

	s.plock.Lock()
	defer s.plock.Unlock()
	s.mut.Lock()

	keys = len(s.mem) + len(s.stor)
	if keys == 0 {
		s.mut.Unlock()
		return 0, nil
	}

	// tempstore technically copies current s in lower layer while real s
	// starts using fresh new maps. This tempstore is only known here and
	// nothing ever changes it, therefore accesses to it (reads) can go
	// unprotected while writes are handled by s proper.
	var tempstore = &MemCachedStore{MemoryStore: MemoryStore{mem: s.mem, stor: s.stor}, ps: s.ps}
	s.ps = tempstore
	// here should be view.
	s.mem = make(map[string][]byte, len(s.mem))
	s.stor = make(map[string][]byte, len(s.stor))
	if !isSync {
		s.mut.Unlock()
	}
	err = tempstore.ps.PutChangeSet(tempstore.mem, tempstore.stor)

	if !isSync {
		s.mut.Lock()
	}
	//if err == nil {
	/*
			// tempstore.mem and tempstore.del are completely flushed now
			// to tempstore.ps, so all KV pairs are the same and this
			// substitution has no visible effects.
			s.ps = tempstore.ps // here we should use some flag to preserve copy (?) of KVs in case if pending read tx still needs it

		} else {
	*/
	// We're toast. We'll try to still keep proper state, but OOM
	// killer will get to us eventually.
	maps.Copy(tempstore.mem, s.mem)
	maps.Copy(tempstore.stor, s.stor)
	s.ps = tempstore.ps
	s.mem = tempstore.mem
	s.stor = tempstore.stor
	//}
	s.mut.Unlock()
	return keys, err
}

// Close implements Store interface, clears up memory and closes the lower layer
// Store.
func (s *MemCachedStore) Close() error {
	// It's always successful.
	_ = s.MemoryStore.Close()
	return s.ps.Close()
}
