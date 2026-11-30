package art

// prefixCmp compares a seek key against the compressed prefix of an internal
// node. keyOffset points at the first prefix byte position in the key.
// It returns a negative value when the seek key is lexicographically smaller
// than every key in the node's subtree, zero when it fully matches the prefix,
// and a positive value when it is greater than the prefix.
func prefixCmp(nr *nodeRef, key Key, keyOffset int) int {
	n := nr.node()
	prefixLen := minInt(int(n.prefixLen), maxPrefixLen)

	// compare the seek key against the bytes stored in the node's prefix
	limit := minInt(prefixLen, len(key)-keyOffset)
	for i := 0; i < limit; i++ {
		if key[keyOffset+i] != n.prefix[i] {
			return int(key[keyOffset+i]) - int(n.prefix[i])
		}
	}

	// the seek key is a strict prefix of the stored prefix,
	// hence smaller than every key in the subtree
	if limit < prefixLen {
		return -1
	}

	return 0
}

// Seek repositions the iterator at the first node whose key is not smaller
// than the given key. In reverse mode it positions the iterator at the last
// node whose key is not greater than the given key. After Seek, the iterator
// continues in its configured order and keeps using the same version, so a
// structural modification is still reported by Next as
// ErrConcurrentModification.
func (it *iterator) Seek(key Key) {
	it.nextNode = nil
	it.state = &state{}

	if it.tree == nil || it.tree.root == nil {
		return
	}

	root := it.tree.root
	if root.isLeaf() {
		if it.leafReached(root.leaf().key, key) {
			it.nextNode = root
		}

		return
	}

	current := root
	keyOffset := 0

	for {
		if current.isLeaf() {
			if it.leafReached(current.leaf().key, key) {
				it.nextNode = current
			} else {
				it.backtrack()
			}

			return
		}

		n := current.node()
		if n.prefixLen > 0 {
			cmp := prefixCmp(current, key, keyOffset)
			if cmp != 0 {
				// The seek key diverges inside the compressed path, so every
				// key in this subtree is either greater (cmp < 0) or smaller
				// (cmp > 0) than the seek key. Only the matching traversal
				// direction has a boundary inside the subtree; the opposite
				// direction has to backtrack to a sibling.
				if (cmp < 0) == !it.reverse {
					it.pushExtremePath(current, cmp < 0)

					return
				}

				it.backtrack()

				return
			}

			keyOffset += int(n.prefixLen)
		}

		kc := key.charAt(keyOffset)

		if kc.invalid {
			// The seek key ends exactly at this node. The zero-byte child
			// stores the matching leaf when it exists. When it is missing,
			// the smallest regular child is the lower bound (ascending mode),
			// while there is nothing left to visit in reverse mode.
			children := toNode(current).allChildren()

			zeroChild := children[len(children)-1]
			if zeroChild != nil {
				it.pushSeekContext(current, len(children)-1)

				// the zero-byte child stores the leaf matching the seek key
				// exactly and is the boundary in both traversal directions
				it.pushExtremePath(zeroChild, true)
			} else if it.reverse {
				it.backtrack()
			} else {
				// no exact-prefix leaf: the smallest regular child is the
				// lower bound; prime the context so the slot is not emitted
				// again while backtracking
				firstSlot := boundaryChildSlot(current, children, true)
				it.pushSeekContext(current, firstSlot)
				it.pushExtremePath(children[firstSlot], true)
			}

			return
		}

		exactSlot := toNode(current).index(kc)
		if exactSlot != indexNotFound {
			child := toNode(current).allChildren()[exactSlot]
			if child != nil {
				it.pushSeekContext(current, exactSlot)
				current = child
				keyOffset++

				continue
			}
		}

		// no exact child: fall to the closest sibling in the seek direction
		slot := neighborChild(current, kc, it.reverse)
		if slot == indexNotFound {
			if it.reverse {
				// nothing smaller here: the zero-byte child is still smaller
				// than any regular byte, try it before backtracking
				children := toNode(current).allChildren()

				zeroChild := children[len(children)-1]
				if zeroChild != nil {
					it.pushSeekContext(current, len(children)-1)
					it.pushExtremePath(zeroChild, !it.reverse)

					return
				}
			}

			it.backtrack()

			return
		}

		children := toNode(current).allChildren()
		it.pushSeekContext(current, slot)
		it.pushExtremePath(children[slot], !it.reverse)

		return
	}
}

// leafReached reports whether a leaf encountered while seeking is the boundary
// node for the seek key: lower bound in ascending mode, upper bound in reverse
// mode.
func (it *iterator) leafReached(leafKey, key Key) bool {
	cmp := compareKeys(leafKey, key)
	if it.reverse {
		return cmp <= 0
	}

	return cmp >= 0
}

// pushSeekContext pushes an iterator context primed at the given child slot.
func (it *iterator) pushSeekContext(nr *nodeRef, slot int) {
	children := toNode(nr).allChildren()
	it.state.push(&iteratorContext{
		nextChildFn: newSeekTraverseFunc(nr, it.reverse, slot),
		children:    children,
	})
}

// pushExtremePath walks from nr down to its minimum (ascending mode) or
// maximum (reverse mode) leaf, pushing primed iterator contexts for every
// internal node on the path and parking the iterator on the boundary leaf.
func (it *iterator) pushExtremePath(nr *nodeRef, takeMinimum bool) {
	current := nr

	for current != nil && !current.isLeaf() {
		children := toNode(current).allChildren()

		slot := boundaryChildSlot(current, children, takeMinimum)

		// prime the context at the boundary slot: the slot is parked on
		// nextNode, so backtracking resumes from the following slot only
		it.pushSeekContext(current, slot)
		current = children[slot]
	}

	if current != nil {
		it.nextNode = current
	} else {
		it.backtrack()
	}
}

// boundaryChildSlot returns the child slot holding the minimum subtree
// (takeMinimum is true) or the maximum subtree. Node48 stores its children in
// insertion order, so its boundary has to be located through the present bits
// rather than by slot position.
func boundaryChildSlot(nr *nodeRef, children []*nodeRef, takeMinimum bool) int {
	if nr.kind == Node48 {
		n48 := nr.node48()

		if takeMinimum {
			if children[node48Max] != nil {
				return node48Max
			}

			for ch := 0; ch < node256Max; ch++ {
				if n48.hasChild(ch) {
					return int(n48.keys[ch])
				}
			}

			return node48Max
		}

		for ch := node256Max - 1; ch >= 0; ch-- {
			if n48.hasChild(ch) {
				return int(n48.keys[ch])
			}
		}

		return node48Max
	}

	return boundarySlot(children, takeMinimum)
}

// boundarySlot returns the slot of the minimum child (takeMinimum is true) or
// the maximum child of a node4, node16 or node256, whose slot order matches
// the key byte order.
func boundarySlot(children []*nodeRef, takeMinimum bool) int {
	last := len(children) - 1

	if takeMinimum {
		if children[last] != nil {
			return last
		}

		for idx := 0; idx < last; idx++ {
			if children[idx] != nil {
				return idx
			}
		}

		return last
	}

	// the zero-byte child occupies the last slot but sorts before every
	// regular byte, so it can never be the maximum child
	for idx := last - 1; idx >= 0; idx-- {
		if children[idx] != nil {
			return idx
		}
	}

	return last
}

// backtrack discards exhausted seek contexts until one still has a child to
// visit and parks the iterator on that child's boundary leaf. It leaves the
// iterator exhausted when every context on the stack is consumed.
func (it *iterator) backtrack() {
	for {
		ctx, ok := it.state.current()
		if !ok {
			it.nextNode = nil

			return
		}

		nextNode, hasMore := ctx.next()
		if !hasMore {
			it.state.discard()

			continue
		}

		it.pushExtremePath(nextNode, !it.reverse)

		return
	}
}

// compareKeys compares two keys lexicographically and returns -1, 0 or 1.
func compareKeys(a, b Key) int {
	limit := minInt(len(a), len(b))
	for i := 0; i < limit; i++ {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}

			return 1
		}
	}

	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	default:
		return 0
	}
}
