package art

// traverseAction is an action to be taken during tree traversal.
type traverseAction int

const (
	traverseStop     traverseAction = iota // traverseStop stops the tree traversal.
	traverseContinue                       // traverseContinue continues the tree traversal.
)

// traverseFunc defines the function for tree traversal.
// It returns the index of the next child node to traverse.
// The second return value indicates whether there are more child nodes to traverse.
type traverseFunc func() (int, bool)

// noopTraverseFunc is a no-op function for tree traversal.
func noopTraverseFunc() (int, bool) {
	return 0, false
}

// traverseOpts defines the options for tree traversal.
type traverseOpts int

func (opts traverseOpts) hasLeaf() bool {
	return opts&TraverseLeaf == TraverseLeaf
}

func (opts traverseOpts) hasNode() bool {
	return opts&TraverseNode == TraverseNode
}

func (opts traverseOpts) hasAll() bool {
	return opts&TraverseAll == TraverseAll
}

func (opts traverseOpts) hasReverse() bool {
	return opts&TraverseReverse == TraverseReverse
}

// traverseContext is a context for traversing nodes with 4, 16, or 256 children.
type traverseContext struct {
	numChildren   int
	zeroChildDone bool
	curChildIdx   int
}

// ascTraversal traverses the children in ascending order.
func (ctx *traverseContext) ascTraversal() (int, bool) {
	if !ctx.zeroChildDone {
		ctx.zeroChildDone = true

		return ctx.numChildren, true
	}

	idx := ctx.curChildIdx
	ctx.curChildIdx++

	return idx, idx < ctx.numChildren
}

// descTraversal traverses the children in descending order.
func (ctx *traverseContext) descTraversal() (int, bool) {
	if ctx.curChildIdx >= 0 {
		idx := ctx.curChildIdx
		ctx.curChildIdx--

		return idx, true
	}

	if !ctx.zeroChildDone {
		ctx.zeroChildDone = true

		return ctx.numChildren, true
	}

	return 0, false
}

// newTraverseGenericFunc creates a new traverseFunc for nodes with 4, 16, or 256 children.
// The reverse parameter indicates whether to traverse the children in reverse order.
func newTraverseGenericFunc(numChildren int, reverse bool) traverseFunc {
	ctx := &traverseContext{
		numChildren:   numChildren,
		zeroChildDone: false,
		curChildIdx:   ternary(reverse, numChildren-1, 0),
	}

	return ternary(reverse, ctx.descTraversal, ctx.ascTraversal)
}

// traverse48Context is a context for traversing nodes with 48 children.
type traverse48Context struct {
	curKeyIdx     int
	curKeyCh      byte
	zeroChildDone bool
	n48           *node48
}

// ascTraversal traverses the children in ascending order.
func (ctx *traverse48Context) ascTraversal() (int, bool) {
	if !ctx.zeroChildDone {
		ctx.zeroChildDone = true

		return node48Max, true
	}

	for ; ctx.curKeyIdx < node256Max; ctx.curKeyIdx++ {
		if ctx.n48.hasChild(ctx.curKeyIdx) {
			ctx.curKeyCh = ctx.n48.keys[ctx.curKeyIdx]
			ctx.curKeyIdx++

			return int(ctx.curKeyCh), true
		}
	}

	return 0, false
}

// descTraversal traverses the children in descending order.
func (ctx *traverse48Context) descTraversal() (int, bool) {
	for ; ctx.curKeyIdx >= 0; ctx.curKeyIdx-- {
		if ctx.n48.hasChild(ctx.curKeyIdx) {
			ctx.curKeyCh = ctx.n48.keys[ctx.curKeyIdx]
			ctx.curKeyIdx--

			return int(ctx.curKeyCh), true
		}
	}

	if !ctx.zeroChildDone {
		ctx.zeroChildDone = true

		return node48Max, true
	}

	return 0, false
}

// newTraverse48Func creates a new traverseFunc for nodes with 48 children.
// The reverse parameter indicates whether to traverse the children in reverse order.
func newTraverse48Func(n48 *node48, reverse bool) traverseFunc {
	ctx := &traverse48Context{
		curKeyIdx: ternary(reverse, node256Max-1, 0),
		n48:       n48,
	}

	return ternary(reverse, ctx.descTraversal, ctx.ascTraversal)
}

func newTraverseFunc(n *nodeRef, reverse bool) traverseFunc {
	if n == nil {
		return noopTraverseFunc
	}

	switch n.kind { //nolint:exhaustive
	case Node4:
		return newTraverseGenericFunc(node4Max, reverse)
	case Node16:
		return newTraverseGenericFunc(node16Max, reverse)
	case Node48:
		return newTraverse48Func(n.node48(), reverse)
	case Node256:
		return newTraverseGenericFunc(node256Max, reverse)
	default:
		return noopTraverseFunc
	}
}

// newSeekTraverseFunc creates a traverseFunc that starts at the given child
// slot (the zero-byte child slot is allowed) and keeps iterating in the
// requested order. It is used to resume an ordered traversal from the exact
// position reached while seeking for a key.
func newSeekTraverseFunc(n *nodeRef, reverse bool, slot int) traverseFunc {
	if n == nil {
		return noopTraverseFunc
	}

	switch n.kind { //nolint:exhaustive
	case Node4:
		return newSeekTraverseGenericFunc(node4Max, reverse, slot)
	case Node16:
		return newSeekTraverseGenericFunc(node16Max, reverse, slot)
	case Node48:
		return newSeekTraverse48Func(n.node48(), reverse, slot)
	case Node256:
		return newSeekTraverseGenericFunc(node256Max, reverse, slot)
	default:
		return noopTraverseFunc
	}
}

// newSeekTraverseGenericFunc creates a primed traverseFunc for nodes with 4,
// 16, or 256 children. The slot points at the child the seek already parked
// on, so the returned function resumes from the next child in traversal order
// and never emits the slot itself.
func newSeekTraverseGenericFunc(numChildren int, reverse bool, slot int) traverseFunc {
	if slot < 0 || slot > numChildren {
		return noopTraverseFunc
	}

	ctx := &traverseContext{numChildren: numChildren}

	if slot == numChildren { // the zero-byte child slot
		if reverse {
			// every regular byte is greater than the zero-byte child,
			// so there is nothing left to visit backwards
			ctx.zeroChildDone = true
			ctx.curChildIdx = -1

			return ctx.descTraversal
		}

		// the zero-byte child is already parked, continue at regular slot 0
		ctx.zeroChildDone = true
		ctx.curChildIdx = 0

		return ctx.ascTraversal
	}

	if reverse {
		// resume with the first regular slot below slot; the zero-byte child
		// is still reachable after every regular slot is visited backwards
		ctx.zeroChildDone = false
		ctx.curChildIdx = slot - 1

		return ctx.descTraversal
	}

	// the zero-byte child is smaller than every regular slot, so it is behind
	// the parked position and must not be emitted while moving upwards
	ctx.zeroChildDone = true

	// resume with the first regular slot above slot
	ctx.curChildIdx = slot + 1

	return ctx.ascTraversal
}

// newSeekTraverse48Func creates a primed traverseFunc for node48.
// The slot is a child slot (0..node48Max-1) or the zero-byte child slot
// (node48Max). For regular slots the corresponding key byte is required to
// position the key scan cursor.
func newSeekTraverse48Func(n48 *node48, reverse bool, slot int) traverseFunc {
	if slot < 0 || slot > node48Max {
		return noopTraverseFunc
	}

	ctx := &traverse48Context{n48: n48}

	if slot == node48Max { // the zero-byte child slot
		// the zero-byte child is already parked, never emit it again
		ctx.zeroChildDone = true
		ctx.curKeyIdx = ternary(reverse, -1, 0)

		return ternary(reverse, ctx.descTraversal, ctx.ascTraversal)
	}

	keyByte, ok := n48.keyByteAt(slot)
	if !ok {
		return noopTraverseFunc
	}

	if reverse {
		// resume with the first present key byte below the selected one;
		// the zero-byte child stays reachable at the end of the backwards scan
		ctx.zeroChildDone = false
		ctx.curKeyIdx = int(keyByte) - 1

		return ctx.descTraversal
	}

	// the zero-byte child is behind the parked position while moving upwards
	ctx.zeroChildDone = true

	// resume with the first present key byte above the selected one
	ctx.curKeyIdx = int(keyByte) + 1

	return ctx.ascTraversal
}

// neighborChild returns the slot of the closest child whose key byte is
// strictly beyond kc in the requested traversal order.
// In ascending order it returns the smallest child byte greater than kc.
// In reverse order it returns the greatest child byte smaller than kc.
// The zero-byte (end-of-key) child never participates: it is handled
// separately while seeking. It returns indexNotFound when no such child exists.
func neighborChild(nr *nodeRef, kc keyChar, reverse bool) int {
	if nr == nil || kc.invalid {
		return indexNotFound
	}

	ch := int(kc.ch)

	switch nr.kind { //nolint:exhaustive
	case Node4:
		return neighborGenericChild(nr.node4().keys[:nr.node4().childrenLen], ch, reverse)
	case Node16:
		return neighborGenericChild(nr.node16().keys[:nr.node16().childrenLen], ch, reverse)
	case Node48:
		n48 := nr.node48()

		if reverse {
			for idx := ch - 1; idx >= 0; idx-- {
				if n48.hasChild(idx) {
					return int(n48.keys[idx])
				}
			}

			return indexNotFound
		}

		for idx := ch + 1; idx < node256Max; idx++ {
			if n48.hasChild(idx) {
				return int(n48.keys[idx])
			}
		}

		return indexNotFound
	case Node256:
		n256 := nr.node256()

		if reverse {
			for idx := ch - 1; idx >= 0; idx-- {
				if n256.children[idx] != nil {
					return idx
				}
			}

			return indexNotFound
		}

		for idx := ch + 1; idx < node256Max; idx++ {
			if n256.children[idx] != nil {
				return idx
			}
		}

		return indexNotFound
	default:
		return indexNotFound
	}
}

// neighborGenericChild scans sorted node4/node16 key bytes for the closest
// child strictly beyond ch in the requested traversal order.
func neighborGenericChild(keys []byte, ch int, reverse bool) int {
	if reverse {
		for idx := len(keys) - 1; idx >= 0; idx-- {
			if int(keys[idx]) < ch {
				return idx
			}
		}

		return indexNotFound
	}

	for idx, key := range keys {
		if int(key) > ch {
			return idx
		}
	}

	return indexNotFound
}

func mergeOptions(options ...int) int {
	opts := 0
	for _, opt := range options {
		opts |= opt
	}

	return opts
}

func traverseOptions(options ...int) traverseOpts {
	opts := mergeOptions(options...)

	typeOpts := opts & TraverseAll
	if typeOpts == 0 {
		typeOpts = TraverseLeaf // By default filter only leafs
	}

	orderOpts := opts & TraverseReverse

	return traverseOpts(typeOpts | orderOpts)
}

func traverseFilter(opts traverseOpts, callback Callback) Callback {
	if opts.hasAll() {
		return callback
	}

	return func(node Node) bool {
		if opts.hasLeaf() && node.Kind() == Leaf {
			return callback(node)
		}

		if opts.hasNode() && node.Kind() != Leaf {
			return callback(node)
		}

		return true
	}
}

func (tr *tree) forEachRecursively(current *nodeRef, callback Callback, reverse bool) traverseAction {
	if current == nil {
		return traverseContinue
	}

	if !callback(current) {
		return traverseStop
	}

	nextFn := newTraverseFunc(current, reverse)
	children := toNode(current).allChildren()

	return tr.traverseChildren(nextFn, children, callback, reverse)
}

func (tr *tree) traverseChildren(nextFn traverseFunc, children []*nodeRef, cb Callback, reverse bool) traverseAction {
	for {
		idx, hasMore := nextFn()
		if !hasMore {
			break
		}

		if child := children[idx]; child != nil {
			if tr.forEachRecursively(child, cb, reverse) == traverseStop {
				return traverseStop
			}
		}
	}

	return traverseContinue
}

func (tr *tree) forEachPrefix(key Key, callback Callback, opts int) traverseAction {
	opts &= (TraverseLeaf | TraverseReverse) // keep only leaf and reverse options

	tr.ForEach(func(n Node) bool {
		current, ok := n.(*nodeRef)
		if !ok {
			return false
		}

		if leaf := current.leaf(); leaf.prefixMatch(key) {
			return callback(current)
		}

		return true
	}, opts)

	return traverseContinue
}
