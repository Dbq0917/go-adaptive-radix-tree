package art

import "testing"

// BenchmarkIteratorSeek measures positioning an iterator at a deep key with
// Seek, which walks directly to the boundary leaf instead of replaying every
// preceding Next call.
func BenchmarkIteratorSeek(b *testing.B) {
	tree := New()

	const total = 600000

	keys := make([]Key, total)

	for i := 0; i < total; i++ {
		key := Key{byte(i >> 16), byte(i >> 8), byte(i)}
		keys[i] = key

		tree.Insert(key, i)
	}

	target := keys[total-total/100]

	b.ResetTimer()

	for n := 0; n < b.N; n++ {
		it := tree.Iterator()
		it.Seek(target)

		if !it.HasNext() {
			b.Fatal("iterator exhausted")
		}

		node, err := it.Next()
		if err != nil || string(node.Key()) != string(target) {
			b.Fatalf("unexpected node key=%x err=%v", node.Key(), err)
		}
	}
}

// BenchmarkIteratorLinearScan reproduces the previous pagination behaviour:
// a fresh iterator has to walk through every preceding leaf to reach the
// target key. It exists to contrast with BenchmarkIteratorSeek.
func BenchmarkIteratorLinearScan(b *testing.B) {
	tree := New()

	const total = 600000

	keys := make([]Key, total)

	for i := 0; i < total; i++ {
		key := Key{byte(i >> 16), byte(i >> 8), byte(i)}
		keys[i] = key

		tree.Insert(key, i)
	}

	target := keys[total-total/100]

	b.ResetTimer()

	for n := 0; n < b.N; n++ {
		it := tree.Iterator()

		found := false

		for it.HasNext() {
			node, err := it.Next()
			if err != nil {
				b.Fatal(err)
			}

			if string(node.Key()) == string(target) {
				found = true

				break
			}
		}

		if !found {
			b.Fatal("target key not reached")
		}
	}
}
