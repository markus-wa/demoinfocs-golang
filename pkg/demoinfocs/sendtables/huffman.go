package sendtables

import (
	"container/heap"
)

// fpHuffNode is a node in a flat, array-backed huffman tree.
// When left == -1, the node is a leaf and value holds the op index.
// When left >= 0, the node is internal and left/right hold child indices.
type fpHuffNode struct {
	left  int16
	right int16
	value int16
}

// fpHuffNodes is the flat huffman tree of the field path operations, only used to build the tables below.
// The root is always at index 0.
var fpHuffNodes []fpHuffNode

// fpRun is what the next fpRunBits bits of the stream decode to: up to 3 of the operations PlusOne to PlusFour,
// which are 60% of all, and the operation after them.
type fpRun struct {
	bits  uint8    // size of the codes
	count uint8    // number of Plus operations
	last  [3]uint8 // increase of the last component after the first, second and all of them
	op    uint8    // fpOpNone if the bits don't have the whole code
}

const (
	fpRunBits = 11
	// fpOpNone is the op of fpRuns without one. Without Plus operations too, the code is longer than fpRunBits.
	fpOpNone = 0xff

	// The codes longer than fpRunBits have the same first bits, so the bits after those are enough to tell them apart.
	fpLongPrefixBits = 10
	fpLongCodeBits   = 17
)

// fpHuffCode is a huffman code of fpHuffNodes: the field path operation and the size of its code in bits.
type fpHuffCode struct {
	op   uint8
	bits uint8
}

var (
	// fpRuns is indexed by the next bits of the stream. The stream's bit order is LSB-first,
	// so stream bit i lives at index bit i.
	fpRuns [1 << fpRunBits]fpRun
	// fpLongCodes is indexed by the bits after the first fpLongPrefixBits.
	fpLongCodes [1 << (fpLongCodeBits - fpLongPrefixBits)]fpHuffCode
)

// fieldPathCode returns the operation whose code x starts with, by walking the huffman tree.
func fieldPathCode(x uint64) fpHuffCode {
	var node, depth int

	for fpHuffNodes[node].left >= 0 {
		if x>>depth&1 == 0 {
			node = int(fpHuffNodes[node].left)
		} else {
			node = int(fpHuffNodes[node].right)
		}

		depth++
	}

	return fpHuffCode{op: uint8(fpHuffNodes[node].value), bits: uint8(depth)}
}

func newFieldPathRun(x uint64) fpRun {
	run := fpRun{op: fpOpNone}

	for {
		code := fieldPathCode(x >> run.bits)
		if run.bits+code.bits > fpRunBits {
			return run
		}

		if code.op > fpOpPlusFour {
			run.bits += code.bits
			run.op = code.op

			return run
		}

		if int(run.count) == len(run.last) {
			return run
		}

		run.bits += code.bits

		for i := int(run.count); i < len(run.last); i++ {
			run.last[i] += code.op - fpOpPlusOne + 1
		}

		run.count++
	}
}

func init() {
	fpHuffNodes = buildFlatHuffmanTree(newHuffmanTree())

	for x := range uint64(1 << fpLongCodeBits) {
		if x < 1<<fpRunBits {
			fpRuns[x] = newFieldPathRun(x)
		}

		if code := fieldPathCode(x); code.bits > fpRunBits {
			fpLongCodes[x>>fpLongPrefixBits] = code
		}
	}
}

// buildFlatHuffmanTree converts an interface-based huffman tree into a flat
// slice representation, eliminating interface dispatch during traversal.
// The root node is always placed at index 0 (pre-order layout).
func buildFlatHuffmanTree(t huffmanTree) []fpHuffNode {
	nodes := make([]fpHuffNode, 0, 128)

	var build func(t huffmanTree) int16

	build = func(t huffmanTree) int16 {
		idx := int16(len(nodes))

		nodes = append(nodes, fpHuffNode{})
		if t.IsLeaf() {
			nodes[idx].left = -1
			nodes[idx].value = int16(t.Value())
		} else {
			leftIdx := build(t.Left())
			rightIdx := build(t.Right())
			nodes[idx].left = leftIdx
			nodes[idx].right = rightIdx
		}

		return idx
	}
	build(t)

	return nodes
}

// Interface for the tree, only implements Weight
type huffmanTree interface {
	Weight() int
	IsLeaf() bool
	Value() int
	Left() huffmanTree
	Right() huffmanTree
}

// A leaf, contains encoded value
type huffmanLeaf struct {
	weight int
	value  int
}

// A node with potential left / right nodes or leafs
type huffmanNode struct {
	weight int
	value  int
	left   huffmanTree
	right  huffmanTree
}

// Return weight for leaf
func (l huffmanLeaf) Weight() int {
	return l.weight
}

// Return leaf state
func (l huffmanLeaf) IsLeaf() bool {
	return true
}

// Return value for leaf
func (l huffmanLeaf) Value() int {
	return l.value
}

func (huffmanLeaf) Right() huffmanTree {
	_panicf("huffmanLeaf doesn't have right node")
	return nil
}

func (huffmanLeaf) Left() huffmanTree {
	_panicf("huffmanLeaf doesn't have left node")
	return nil
}

// Return weight for node
func (n huffmanNode) Weight() int {
	return n.weight
}

// Return leaf state
func (huffmanNode) IsLeaf() bool {
	return false
}

// Return value for node
func (n huffmanNode) Value() int {
	return n.value
}

func (n huffmanNode) Left() huffmanTree {
	return huffmanTree(n.left) //nolint:unconvert
}

func (n huffmanNode) Right() huffmanTree {
	return huffmanTree(n.right) //nolint:unconvert
}

type treeHeap []huffmanTree

// Returns the amount of nodes in the tree
func (th treeHeap) Len() int {
	return len(th)
}

// Weight compare function
func (th treeHeap) Less(i int, j int) bool {
	if th[i].Weight() == th[j].Weight() {
		return th[i].Value() >= th[j].Value()
	} else { //nolint:revive
		return th[i].Weight() < th[j].Weight()
	}
}

// Append item, required for heap
func (th *treeHeap) Push(ele any) {
	*th = append(*th, ele.(huffmanTree))
}

// Remove item, required for heap
func (th *treeHeap) Pop() (popped any) {
	popped = (*th)[len(*th)-1]
	*th = (*th)[:len(*th)-1]

	return
}

// Swap two items, required for heap
func (th treeHeap) Swap(i, j int) {
	th[i], th[j] = th[j], th[i]
}

// Construct a tree from a map of weight -> item
func buildHuffmanTree(symFreqs []int) huffmanTree {
	var trees treeHeap //nolint:prealloc

	for v, w := range symFreqs {
		if w == 0 {
			w = 1
		}

		trees = append(trees, &huffmanLeaf{w, v})
	}

	n := 40

	heap.Init(&trees)

	for trees.Len() > 1 {
		a := heap.Pop(&trees).(huffmanTree)
		b := heap.Pop(&trees).(huffmanTree)

		heap.Push(&trees, &huffmanNode{a.Weight() + b.Weight(), n, a, b})
		n++
	}

	return heap.Pop(&trees).(huffmanTree)
}
