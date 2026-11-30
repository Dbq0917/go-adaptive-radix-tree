package art

import (
	"math/rand"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// iteratorKeys drains an iterator and returns the visited keys as strings.
func iteratorKeys(it Iterator) []string {
	keys := make([]string, 0)

	for it.HasNext() {
		node, err := it.Next()
		if err != nil {
			panic(err)
		}

		keys = append(keys, string(node.Key()))
	}

	return keys
}

func TestIteratorSeekAscending(t *testing.T) {
	t.Parallel()

	tree := New()
	keys := []string{"aa", "ab", "ac", "b", "ba", "bb", "c"}

	for _, key := range keys {
		tree.Insert(Key(key), key)
	}

	testCases := []struct {
		name  string
		seek  string
		first string
		rest  []string
	}{
		{name: "exact first key", seek: "aa", first: "aa", rest: []string{"ab", "ac", "b", "ba", "bb", "c"}},
		{name: "exact middle key", seek: "ba", first: "ba", rest: []string{"bb", "c"}},
		{name: "missing key lands next", seek: "aaa", first: "ab", rest: []string{"ac", "b", "ba", "bb", "c"}},
		{name: "missing between prefixes", seek: "ad", first: "b", rest: []string{"ba", "bb", "c"}},
		{name: "seek before all", seek: "", first: "aa", rest: []string{"ab", "ac", "b", "ba", "bb", "c"}},
		{name: "seek after all", seek: "d", first: "", rest: nil},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			it := tree.Iterator()
			it.Seek(Key(tc.seek))

			got := iteratorKeys(it)

			if tc.first == "" {
				assert.Empty(t, got)

				return
			}

			want := append([]string{tc.first}, tc.rest...)
			assert.Equal(t, want, got)
		})
	}
}

func TestIteratorSeekReverse(t *testing.T) {
	t.Parallel()

	tree := New()
	keys := []string{"aa", "ab", "ac", "b", "ba", "bb", "c"}

	for _, key := range keys {
		tree.Insert(Key(key), key)
	}

	testCases := []struct {
		name string
		seek string
		want []string
	}{
		{name: "exact last key", seek: "c", want: []string{"c", "bb", "ba", "b", "ac", "ab", "aa"}},
		{name: "exact middle key", seek: "ba", want: []string{"ba", "b", "ac", "ab", "aa"}},
		{name: "missing key lands previous", seek: "bc", want: []string{"bb", "ba", "b", "ac", "ab", "aa"}},
		{name: "seek before all", seek: "", want: []string{}},
		{name: "seek after all", seek: "d", want: []string{"c", "bb", "ba", "b", "ac", "ab", "aa"}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			it := tree.Iterator(TraverseReverse)
			it.Seek(Key(tc.seek))

			assert.Equal(t, tc.want, iteratorKeys(it))
		})
	}
}

func TestIteratorSeekCompressedPath(t *testing.T) {
	t.Parallel()

	tree := New()
	// long shared prefixes force compressed (lazy expanded) internal nodes
	keys := []string{
		"compressed:path:alpha",
		"compressed:path:beta",
		"compressed:path:gamma",
		"compressed:other:one",
		"compressed:other:two",
	}

	for _, key := range keys {
		tree.Insert(Key(key), key)
	}

	it := tree.Iterator()
	it.Seek(Key("compressed:path:b"))

	assert.Equal(t,
		[]string{"compressed:path:beta", "compressed:path:gamma"},
		iteratorKeys(it))

	// seek key diverges in the middle of a compressed prefix
	rit := tree.Iterator(TraverseReverse)
	rit.Seek(Key("compressed:pa"))

	assert.Equal(t, []string{"compressed:other:two", "compressed:other:one"}, iteratorKeys(rit))

	rit2 := tree.Iterator(TraverseReverse)
	rit2.Seek(Key("compressed:q"))

	assert.Equal(t,
		[]string{"compressed:path:gamma", "compressed:path:beta", "compressed:path:alpha",
			"compressed:other:two", "compressed:other:one"},
		iteratorKeys(rit2))
}

func TestIteratorSeekNullBytesAndEmptyKey(t *testing.T) {
	t.Parallel()

	tree := New()
	keys := [][]byte{
		{},
		{0x00},
		{0x00, 0x00},
		{0x00, 0x01},
		{0x01},
		{0x01, 0x00, 0xff},
	}

	for _, key := range keys {
		tree.Insert(key, string(key))
	}

	it := tree.Iterator()
	it.Seek(Key{0x00})

	assert.Equal(t, []string{"\x00", "\x00\x00", "\x00\x01", "\x01", "\x01\x00\xff"},
		iteratorKeys(it))

	all := tree.Iterator()
	all.Seek(nil)

	assert.Len(t, iteratorKeys(all), len(keys))

	rit := tree.Iterator(TraverseReverse)
	rit.Seek(Key{0x00, 0x01})

	assert.Equal(t, []string{"\x00\x01", "\x00\x00", "\x00", ""}, iteratorKeys(rit))
}

func TestIteratorSeekEmptyTree(t *testing.T) {
	t.Parallel()

	tree := New()

	it := tree.Iterator()
	it.Seek(Key("anything"))

	assert.False(t, it.HasNext())

	node, err := it.Next()
	assert.Nil(t, node)
	assert.Equal(t, ErrNoMoreNodes, err)

	rit := tree.Iterator(TraverseReverse)
	rit.Seek(Key("anything"))

	assert.False(t, rit.HasNext())
}

func TestIteratorSeekAcrossNodeKinds(t *testing.T) {
	t.Parallel()

	// each threshold forces the root to grow into the next node kind
	sizes := []int{node4Max, node4Max + 1, node16Max + 1, node48Max + 1}

	for _, size := range sizes {
		tree := New()

		inserted := make([]string, 0, size)

		for i := 0; i < size; i++ {
			key := Key{byte(i), 0x0a}
			tree.Insert(key, string(key))
			inserted = append(inserted, string(key))
		}

		sort.Strings(inserted)

		middle := Key{byte(size / 2), 0x0a}

		it := tree.Iterator()
		it.Seek(middle)

		got := iteratorKeys(it)

		idx := sort.SearchStrings(inserted, string(middle))
		assert.Equal(t, inserted[idx:], got)

		rit := tree.Iterator(TraverseReverse)
		rit.Seek(middle)

		wantReverse := make([]string, 0, idx+1)
		for i := idx; i >= 0; i-- {
			wantReverse = append(wantReverse, inserted[i])
		}

		assert.Equal(t, wantReverse, iteratorKeys(rit))
	}
}

func TestIteratorSeekRandomized(t *testing.T) {
	t.Parallel()

	rng := rand.New(rand.NewSource(1))

	for round := 0; round < 100; round++ {
		tree := New()
		keySet := map[string]struct{}{}

		for i, n := 0, rng.Intn(400)+1; i < n; i++ {
			key := randomSeekTestKey(rng)
			keySet[string(key)] = struct{}{}
			tree.Insert(key, string(key))
		}

		sortedKeys := make([]string, 0, len(keySet))
		for key := range keySet {
			sortedKeys = append(sortedKeys, key)
		}

		sort.Strings(sortedKeys)

		probes := make([]string, 0, len(sortedKeys)+8)
		probes = append(probes, "", "\x00", "\xff", "\xff\xff\xff")
		probes = append(probes, sortedKeys...)

		for i := 0; i < 8; i++ {
			probes = append(probes, string(randomSeekTestKey(rng)))
		}

		for _, probe := range probes {
			ascIdx := sort.SearchStrings(sortedKeys, probe)

			ascIt := tree.Iterator()
			ascIt.Seek(Key(probe))

			wantAsc := make([]string, 0)
			if ascIdx < len(sortedKeys) {
				wantAsc = sortedKeys[ascIdx:]
			}

			assert.Equal(t, wantAsc, iteratorKeys(ascIt))

			descIdx := sort.SearchStrings(sortedKeys, probe+"\x00") - 1

			revIt := tree.Iterator(TraverseReverse)
			revIt.Seek(Key(probe))

			wantRev := make([]string, 0)
			for i := descIdx; i >= 0; i-- {
				wantRev = append(wantRev, sortedKeys[i])
			}

			assert.Equal(t, wantRev, iteratorKeys(revIt))
		}
	}
}

func TestIteratorSeekKeepsConcurrentModificationCheck(t *testing.T) {
	t.Parallel()

	tree := New()
	tree.Insert(Key("1"), 1)
	tree.Insert(Key("2"), 2)

	it := tree.Iterator()
	it.Seek(Key("1"))

	// structural change after Seek must still be reported on the next call
	tree.Insert(Key("3"), 3)

	node, err := it.Next()
	assert.Nil(t, node)
	assert.Equal(t, ErrConcurrentModification, err)
}

func TestIteratorSeekPagination(t *testing.T) {
	t.Parallel()

	tree := New()

	const total = 1000

	for i := 0; i < total; i++ {
		key := Key{byte(i >> 8), byte(i)}
		tree.Insert(key, i)
	}

	pageSize := 200

	var lastKey Key

	seen := 0

	for {
		it := tree.Iterator()
		// every page seeks at the last key of the previous one (lower bound)
		// and skips the boundary key to continue strictly after it
		it.Seek(lastKey)

		page := 0

		for page < pageSize && it.HasNext() {
			node, err := it.Next()
			require.NoError(t, err)

			if lastKey != nil && compareKeys(node.Key(), lastKey) == 0 {
				continue // skip the boundary key re-emitted by the lower bound seek
			}

			if lastKey != nil {
				assert.Equal(t, 1, compareKeys(node.Key(), lastKey))
			}

			lastKey = append(lastKey[:0], node.Key()...)
			page++
			seen++
		}

		if page < pageSize {
			break
		}
	}

	assert.Equal(t, total, seen)
}

// randomSeekTestKey builds short keys biased towards zero and 0xff bytes to
// stress prefix compression, end-of-key markers and node48/256 boundaries.
func randomSeekTestKey(rng *rand.Rand) Key {
	key := make(Key, rng.Intn(6))

	for i := range key {
		switch rng.Intn(4) {
		case 0:
			key[i] = byte('a' + rng.Intn(3))
		case 1:
			key[i] = 0x00
		case 2:
			key[i] = 0xff
		default:
			key[i] = byte(rng.Intn(8))
		}
	}

	return key
}
