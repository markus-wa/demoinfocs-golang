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

// fpHuffNodes is the pre-built flat huffman tree used by readFieldPaths.
// The root is always at index 0.
var fpHuffNodes []fpHuffNode

const (
	// fpHuffBits is the number of bits peeked per fpHuffLUT lookup.
	// Must cover the majority of code lengths in one lookup; the
	// max code length for the field-path table is 17.
	fpHuffBits = 10
	// fpOpLong is the op of the fpHuffLUT entries for codes longer than fpHuffBits.
	fpOpLong = 0xff
)

// fpHuffCode is a huffman code of fpHuffNodes: the field path operation and the size of its code in bits.
type fpHuffCode struct {
	op   uint8
	bits uint8
}

// fpHuffLUT is a peek table built from fpHuffNodes; indexed by the next
// fpHuffBits bits of the stream. The stream's bit order is LSB-first,
// so stream bit i lives at index bit i.
var fpHuffLUT [1 << fpHuffBits]fpHuffCode

// longFieldPathOp returns the operation whose code x starts with, by walking the huffman tree.
func longFieldPathOp(x uint64) fpHuffCode {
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

func init() {
	fpHuffNodes = buildFlatHuffmanTree(newHuffmanTree())

	for i := range fpHuffLUT {
		fpHuffLUT[i] = longFieldPathOp(uint64(i))
		if fpHuffLUT[i].bits > fpHuffBits {
			fpHuffLUT[i] = fpHuffCode{op: fpOpLong}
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
