package art

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"
)

func TestBatchDeletePrefixCleanup(t *testing.T) {
	t.Parallel()

	tree := newTree()
	keys := []string{
		"device:0003",
		"device:0001",
		"device:0002",
		"device",
		"deviceX:0001",
		"other:0001",
	}
	for _, key := range keys {
		tree.Insert(Key(key), key)
	}

	deleted := tree.DeletePrefix(Key("device:"))
	if deleted != 3 {
		t.Fatalf("DeletePrefix deleted %d keys, want 3", deleted)
	}
	if tree.Size() != 3 {
		t.Fatalf("Size() = %d, want 3", tree.Size())
	}

	for _, key := range []string{"device:0001", "device:0002", "device:0003"} {
		if _, found := tree.Search(Key(key)); found {
			t.Fatalf("deleted key %q is still present", key)
		}
	}
	for _, key := range []string{"device", "deviceX:0001", "other:0001"} {
		value, found := tree.Search(Key(key))
		if !found || value != key {
			t.Fatalf("remaining key %q: found=%t, value=%v", key, found, value)
		}
	}

	want := []string{"device", "deviceX:0001", "other:0001"}
	if got := collectDeletePrefixTestKeys(tree, false); !reflect.DeepEqual(got, want) {
		t.Fatalf("ascending traversal = %v, want %v", got, want)
	}

	wantReverse := []string{"other:0001", "deviceX:0001", "device"}
	if got := collectDeletePrefixTestKeys(tree, true); !reflect.DeepEqual(got, wantReverse) {
		t.Fatalf("reverse traversal = %v, want %v", got, wantReverse)
	}
}

func TestBatchDeletePrefixExactKeyAndNullBytes(t *testing.T) {
	t.Parallel()

	tree := newTree()
	keys := []Key{
		Key("ab"),
		Key("abc"),
		Key("abd"),
		Key("ac"),
		Key{'a', 0, 'b'},
		Key{'a', 0, 'c'},
		Key{'a', 1, 'x'},
	}
	for _, key := range keys {
		tree.Insert(key, string(key))
	}

	if deleted := tree.DeletePrefix(Key("ab")); deleted != 3 {
		t.Fatalf("DeletePrefix(ab) deleted %d keys, want 3", deleted)
	}
	if deleted := tree.DeletePrefix(Key{'a', 0}); deleted != 2 {
		t.Fatalf("DeletePrefix(a, 0) deleted %d keys, want 2", deleted)
	}
	if tree.Size() != 2 {
		t.Fatalf("Size() = %d, want 2", tree.Size())
	}

	for _, key := range []Key{Key("ac"), {'a', 1, 'x'}} {
		if _, found := tree.Search(key); !found {
			t.Fatalf("remaining key %v was deleted", key)
		}
	}
	for _, key := range []Key{Key("ab"), Key("abc"), Key("abd"), {'a', 0, 'b'}, {'a', 0, 'c'}} {
		if _, found := tree.Search(key); found {
			t.Fatalf("deleted key %v is still present", key)
		}
	}
}

func TestBatchDeletePrefixEmptyAndMissing(t *testing.T) {
	t.Parallel()

	single := newTree()
	single.Insert(Key("only"), "only")
	if deleted := single.DeletePrefix(nil); deleted != 1 {
		t.Fatalf("DeletePrefix(nil) on a leaf root deleted %d keys, want 1", deleted)
	}
	if single.Size() != 0 || single.root != nil {
		t.Fatalf("single-key tree was not cleared: size=%d, root=%v", single.Size(), single.root)
	}

	tree := newTree()
	for _, key := range []string{"a", "b", "c"} {
		tree.Insert(Key(key), key)
	}

	version := tree.version
	if deleted := tree.DeletePrefix(Key("missing")); deleted != 0 {
		t.Fatalf("DeletePrefix(missing) deleted %d keys, want 0", deleted)
	}
	if tree.version != version {
		t.Fatalf("version changed on a missing prefix")
	}

	if deleted := tree.DeletePrefix(nil); deleted != 3 {
		t.Fatalf("DeletePrefix(nil) deleted %d keys, want 3", deleted)
	}
	if tree.Size() != 0 || tree.root != nil {
		t.Fatalf("tree was not cleared: size=%d, root=%v", tree.Size(), tree.root)
	}
}

func TestBatchDeletePrefixShrinksNodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		keyCount int
		wantKind Kind
	}{
		{name: "Node256 to Node48", keyCount: 49, wantKind: Node48},
		{name: "Node48 to Node16", keyCount: 17, wantKind: Node16},
		{name: "Node16 to Node4", keyCount: 5, wantKind: Node4},
		{name: "Node4 to Leaf", keyCount: 2, wantKind: Leaf},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tree := newTree()
			for i := 0; i < tt.keyCount; i++ {
				tree.Insert(Key{byte(i)}, i)
			}

			if deleted := tree.DeletePrefix(Key{0}); deleted != 1 {
				t.Fatalf("DeletePrefix deleted %d keys, want 1", deleted)
			}
			if tree.root.kind != tt.wantKind {
				t.Fatalf("root kind = %v, want %v", tree.root.kind, tt.wantKind)
			}
			if tree.Size() != tt.keyCount-1 {
				t.Fatalf("Size() = %d, want %d", tree.Size(), tt.keyCount-1)
			}
		})
	}
}

func TestBatchDeletePrefixPreservesTerminalChildOnShrink(t *testing.T) {
	t.Parallel()

	tree := newTree()
	tree.Insert(nil, "nil")
	for i := 0; i < 49; i++ {
		tree.Insert(Key{byte(i)}, i)
	}

	if deleted := tree.DeletePrefix(Key{0}); deleted != 1 {
		t.Fatalf("DeletePrefix deleted %d keys, want 1", deleted)
	}
	if tree.root.kind != Node48 {
		t.Fatalf("root kind = %v, want Node48", tree.root.kind)
	}
	if value, found := tree.Search(nil); !found || value != "nil" {
		t.Fatalf("terminal key was lost during shrink: found=%t, value=%v", found, value)
	}
}

func TestBatchDeletePrefixCompressesLongPrefix(t *testing.T) {
	t.Parallel()

	tree := newTree()
	keys := []string{
		"abcdefghijklmnop:1",
		"abcdefghijklmnop:2a",
		"abcdefghijklmnop:2b",
	}
	for _, key := range keys {
		tree.Insert(Key(key), key)
	}

	if deleted := tree.DeletePrefix(Key("abcdefghijklmnop:1")); deleted != 1 {
		t.Fatalf("DeletePrefix deleted %d keys, want 1", deleted)
	}

	for _, key := range keys[1:] {
		value, found := tree.Search(Key(key))
		if !found || value != key {
			t.Fatalf("remaining key %q: found=%t, value=%v", key, found, value)
		}
	}

	tree.Insert(Key("abcdefghijklmnop:0"), "zero")
	if value, found := tree.Search(Key("abcdefghijklmnop:0")); !found || value != "zero" {
		t.Fatalf("insert after compression: found=%t, value=%v", found, value)
	}

	want := []string{"abcdefghijklmnop:0", "abcdefghijklmnop:2a", "abcdefghijklmnop:2b"}
	if got := collectDeletePrefixTestKeys(tree, false); !reflect.DeepEqual(got, want) {
		t.Fatalf("ascending traversal = %v, want %v", got, want)
	}
}

func TestBatchDeletePrefixLargeSegment(t *testing.T) {
	t.Parallel()

	const keyCount = 30000

	tree := newTree()
	tree.Insert(Key("devic"), "devic")
	tree.Insert(Key("deviceX:00000"), "outside")
	for i := 0; i < keyCount; i++ {
		key := fmt.Sprintf("device:%05d", i)
		tree.Insert(Key(key), key)
	}

	if deleted := tree.DeletePrefix(Key("device:")); deleted != keyCount {
		t.Fatalf("DeletePrefix deleted %d keys, want %d", deleted, keyCount)
	}
	if tree.Size() != 2 {
		t.Fatalf("Size() = %d, want 2", tree.Size())
	}

	want := []string{"devic", "deviceX:00000"}
	if got := collectDeletePrefixTestKeys(tree, false); !reflect.DeepEqual(got, want) {
		t.Fatalf("ascending traversal = %v, want %v", got, want)
	}
	if value, found := tree.Minimum(); !found || value != "devic" {
		t.Fatalf("Minimum() = %v, %t; want devic, true", value, found)
	}
	if value, found := tree.Maximum(); !found || value != "outside" {
		t.Fatalf("Maximum() = %v, %t; want outside, true", value, found)
	}
}

func TestBatchDeletePrefixMatchesIndividualDeletes(t *testing.T) {
	t.Parallel()

	seed := uint32(42)
	nextRandom := func(limit int) int {
		seed = seed*1664525 + 1013904223

		return int(seed>>16) % limit
	}

	alphabet := []byte{0, 1, 'a', 'b', 'c'}
	keySet := make(map[string]Key)
	keySet[string(Key(nil))] = nil
	for len(keySet) < 64 {
		key := make(Key, nextRandom(7))
		for i := range key {
			key[i] = alphabet[nextRandom(len(alphabet))]
		}
		keySet[string(key)] = key
	}

	keys := make([]Key, 0, len(keySet))
	for _, key := range keySet {
		keys = append(keys, key)
	}
	sortDeletePrefixTestKeys(keys)

	prefixSet := make(map[string]Key)
	prefixSet[string(Key(nil))] = nil
	for _, key := range keys {
		for prefixLen := 0; prefixLen <= len(key); prefixLen++ {
			prefix := key[:prefixLen]
			prefixSet[string(prefix)] = prefix
		}
	}
	prefixSet["absent"] = Key("absent")
	prefixSet["a\x00b"] = Key{'a', 0, 'b'}

	for _, prefix := range prefixSet {
		tree := newTree()
		for _, key := range keys {
			tree.Insert(key, string(key))
		}

		var wantRemaining []Key
		wantDeleted := 0
		for _, key := range keys {
			if bytes.HasPrefix(key, prefix) {
				wantDeleted++
			} else {
				wantRemaining = append(wantRemaining, key)
			}
		}

		if deleted := tree.DeletePrefix(prefix); deleted != wantDeleted {
			t.Fatalf("DeletePrefix(%v) deleted %d keys, want %d", prefix, deleted, wantDeleted)
		}
		if tree.Size() != len(wantRemaining) {
			t.Fatalf("DeletePrefix(%v): Size() = %d, want %d", prefix, tree.Size(), len(wantRemaining))
		}

		for _, key := range keys {
			value, found := tree.Search(key)
			wantFound := !bytes.HasPrefix(key, prefix)
			if found != wantFound {
				t.Fatalf("DeletePrefix(%v): Search(%v) found=%t, want %t", prefix, key, found, wantFound)
			}
			if found && value != string(key) {
				t.Fatalf("DeletePrefix(%v): Search(%v) = %v, want %s", prefix, key, value, key)
			}
		}

		wantAscending := deletePrefixTestKeysToStrings(wantRemaining)
		if got := collectDeletePrefixTestKeys(tree, false); !reflect.DeepEqual(got, wantAscending) {
			t.Fatalf("DeletePrefix(%v): ascending traversal = %v, want %v", prefix, got, wantAscending)
		}
		wantDescending := reverseDeletePrefixTestStrings(wantAscending)
		if got := collectDeletePrefixTestKeys(tree, true); !reflect.DeepEqual(got, wantDescending) {
			t.Fatalf("DeletePrefix(%v): reverse traversal = %v, want %v", prefix, got, wantDescending)
		}

		if len(wantRemaining) == 0 {
			if _, found := tree.Minimum(); found {
				t.Fatalf("DeletePrefix(%v): Minimum found in an empty tree", prefix)
			}
			if _, found := tree.Maximum(); found {
				t.Fatalf("DeletePrefix(%v): Maximum found in an empty tree", prefix)
			}
		} else {
			minValue, found := tree.Minimum()
			if !found || minValue != string(wantRemaining[0]) {
				t.Fatalf("DeletePrefix(%v): Minimum() = %v, %t; want %s", prefix, minValue, found, wantRemaining[0])
			}
			maxValue, found := tree.Maximum()
			last := wantRemaining[len(wantRemaining)-1]
			if !found || maxValue != string(last) {
				t.Fatalf("DeletePrefix(%v): Maximum() = %v, %t; want %s", prefix, maxValue, found, last)
			}
		}
	}
}

func collectDeletePrefixTestKeys(tree *tree, reverse bool) []string {
	keys := make([]string, 0, tree.Size())
	callback := func(node Node) bool {
		keys = append(keys, string(node.Key()))

		return true
	}

	if reverse {
		tree.ForEach(callback, TraverseReverse)

		return keys
	}

	tree.ForEach(callback)

	return keys
}

func sortDeletePrefixTestKeys(keys []Key) {
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && bytes.Compare(keys[j], keys[j-1]) < 0; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
}

func deletePrefixTestKeysToStrings(keys []Key) []string {
	result := make([]string, len(keys))
	for i, key := range keys {
		result[i] = string(key)
	}

	return result
}

func reverseDeletePrefixTestStrings(values []string) []string {
	result := make([]string, len(values))
	for i, value := range values {
		result[len(values)-1-i] = value
	}

	return result
}
