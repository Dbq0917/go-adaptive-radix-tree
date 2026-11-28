package art

// deleteRecursively removes a node associated with the key from the tree.
func (tr *tree) deleteRecursively(nrp **nodeRef, key Key, keyOffset int) (Value, treeOpResult) {
	if tr == nil || *nrp == nil || len(key) == 0 {
		return nil, treeOpNoChange
	}

	nr := *nrp
	if nr.isLeaf() {
		return tr.handleLeafDeletion(nrp, key)
	}

	return tr.handleInternalNodeDeletion(nr, key, keyOffset)
}

// handleLeafDeletion removes a leaf node associated with the key from the tree.
func (tr *tree) handleLeafDeletion(nrp **nodeRef, key Key) (Value, treeOpResult) {
	if leaf := (*nrp).leaf(); leaf.match(key) {
		replaceRef(nrp, nil)

		return leaf.value, treeOpDeleted
	}

	return nil, treeOpNoChange
}

// handleInternalNodeDeletion removes a node associated with the key from the node.
func (tr *tree) handleInternalNodeDeletion(nr *nodeRef, key Key, keyOffset int) (Value, treeOpResult) {
	n := nr.node()

	if n.prefixLen > 0 {
		if mismatchIdx := nr.match(key, keyOffset); mismatchIdx != minInt(int(n.prefixLen), maxPrefixLen) {
			return nil, treeOpNoChange
		}

		keyOffset += int(n.prefixLen)
	}

	next := nr.findChildByKey(key, keyOffset)
	if *next == nil {
		return nil, treeOpNoChange
	}

	if (*next).isLeaf() {
		return tr.handleDeletionInChild(nr, *next, key, keyOffset)
	}

	return tr.deleteRecursively(next, key, keyOffset+1)
}

// handleDeletionInChild removes a leaf node from the child node.
func (tr *tree) handleDeletionInChild(curNR, nextNR *nodeRef, key Key, keyOffset int) (Value, treeOpResult) {
	leaf := (*nextNR).leaf()
	if !leaf.match(key) {
		return nil, treeOpNoChange
	}

	curNR.deleteChild(key.charAt(keyOffset))

	return leaf.value, treeOpDeleted
}

// deletePrefixRecursively descends the tree until the requested prefix is
// exhausted and returns the number of matching leaves. The boolean result
// indicates that the whole subtree at nrp can be removed by its parent.
func (tr *tree) deletePrefixRecursively(nrp **nodeRef, prefix Key, keyOffset int) (int, bool) {
	nr := *nrp
	if nr == nil {
		return 0, false
	}

	if nr.isLeaf() {
		if !nr.leaf().prefixMatch(prefix) {
			return 0, false
		}

		return 1, true
	}

	n := nr.node()
	nodePrefixLen := int(n.prefixLen)
	remaining := len(prefix) - keyOffset
	matchedLen := minInt(nodePrefixLen, remaining)

	if nr.matchDeep(prefix, keyOffset) < matchedLen {
		return 0, false
	}

	// The requested prefix ends inside this node's compressed path. Every key
	// below the node has that prefix, so the whole subtree can be removed.
	if remaining <= nodePrefixLen {
		return countSubtreeLeaves(nr), true
	}

	nextKeyOffset := keyOffset + nodePrefixLen
	next := nr.findChildByKey(prefix, nextKeyOffset)
	if *next == nil {
		return 0, false
	}

	deleted, removeChild := tr.deletePrefixRecursively(next, prefix, nextKeyOffset+1)
	if removeChild {
		nr.deleteChild(prefix.charAt(nextKeyOffset))
	}

	return deleted, false
}

// countSubtreeLeaves returns the number of leaves in the subtree rooted at nr.
func countSubtreeLeaves(nr *nodeRef) int {
	if nr == nil {
		return 0
	}

	if nr.isLeaf() {
		return 1
	}

	count := 0
	for _, child := range toNode(nr).allChildren() {
		count += countSubtreeLeaves(child)
	}

	return count
}
