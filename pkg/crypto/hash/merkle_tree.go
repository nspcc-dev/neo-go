package hash

import (
	"errors"
	"math/bits"

	"github.com/nspcc-dev/neo-go/pkg/util"
)

// MerkleTree implementation.
type MerkleTree struct {
	root  *MerkleTreeNode
	depth int
}

// NewMerkleTree returns a new MerkleTree object.
func NewMerkleTree(hashes []util.Uint256) (*MerkleTree, error) {
	if len(hashes) == 0 {
		return nil, errors.New("length of the hashes cannot be zero")
	}

	nodes := make([]*MerkleTreeNode, len(hashes))
	for i := range hashes {
		nodes[i] = &MerkleTreeNode{
			hash: hashes[i],
		}
	}

	return &MerkleTree{
		root:  buildMerkleTree(nodes),
		depth: 1,
	}, nil
}

// Root returns the computed root hash of the MerkleTree.
func (t *MerkleTree) Root() util.Uint256 {
	return t.root.hash
}

func buildMerkleTree(leaves []*MerkleTreeNode) *MerkleTreeNode {
	if len(leaves) == 0 {
		panic("length of leaves cannot be zero")
	}
	if len(leaves) == 1 {
		return leaves[0]
	}

	parents := make([]*MerkleTreeNode, (len(leaves)+1)/2)
	for i := range parents {
		parents[i] = &MerkleTreeNode{}
		parents[i].leftChild = leaves[i*2]
		leaves[i*2].parent = parents[i]

		if i*2+1 == len(leaves) {
			parents[i].rightChild = parents[i].leftChild
		} else {
			parents[i].rightChild = leaves[i*2+1]
			leaves[i*2+1].parent = parents[i]
		}

		b1 := parents[i].leftChild.hash.BytesBE()
		b2 := parents[i].rightChild.hash.BytesBE()
		b1 = append(b1, b2...)
		parents[i].hash = DoubleSha256(b1)
	}

	return buildMerkleTree(parents)
}

// CalcMerkleRoot calculates the Merkle root hash value for the given slice of hashes.
// It doesn't create a full MerkleTree structure and it uses the given slice as a
// scratchpad, so it will destroy its contents in the process. But it's much more
// memory efficient if you only need a root hash value. While NewMerkleTree would
// make 3*N allocations for N hashes, this function will only make 4.
func CalcMerkleRoot(hashes []util.Uint256) util.Uint256 {
	if len(hashes) == 0 {
		return util.Uint256{}
	}
	if len(hashes) == 1 {
		return hashes[0]
	}

	scratch := make([]byte, 64)
	parents := hashes[:(len(hashes)+1)/2]
	for i := range parents {
		copy(scratch, hashes[i*2].BytesBE())

		if i*2+1 == len(hashes) {
			copy(scratch[32:], hashes[i*2].BytesBE())
		} else {
			copy(scratch[32:], hashes[i*2+1].BytesBE())
		}

		parents[i] = DoubleSha256(scratch)
	}

	return CalcMerkleRoot(parents)
}

// CalcMerkleRootFunc calculates the Merkle root hash value for n hashes
// returned by the get function (called once per index from 0 to n-1 in order).
// Unlike CalcMerkleRoot it neither requires nor modifies a slice of hashes and
// uses O(log n) memory without heap allocations.
func CalcMerkleRootFunc(n int, get func(int) util.Uint256) util.Uint256 {
	if n <= 0 {
		return util.Uint256{}
	}
	if n == 1 {
		return get(0)
	}
	var (
		// Pending left siblings by tree level, stack[l] is valid if bit l of
		// the number of processed leaves is set.
		stack   [bits.UintSize]util.Uint256
		scratch [2 * util.Uint256Size]byte
	)
	pair := func(l, r util.Uint256) util.Uint256 {
		copy(scratch[:], l.BytesBE())
		copy(scratch[util.Uint256Size:], r.BytesBE())
		return DoubleSha256(scratch[:])
	}
	for i := range n {
		h := get(i)
		cnt := i
		lvl := 0
		for cnt&1 == 1 {
			h = pair(stack[lvl], h)
			cnt >>= 1
			lvl++
		}
		stack[lvl] = h
	}

	// Fold the pending nodes, the last node of an incomplete level is paired
	// with itself.
	var (
		root  util.Uint256
		have  bool
		level int
	)
	for lvl := range bits.UintSize {
		if uint(n)>>lvl&1 == 0 {
			continue
		}
		if !have {
			root, have, level = stack[lvl], true, lvl
			continue
		}
		for ; level < lvl; level++ {
			root = pair(root, root)
		}
		root = pair(stack[lvl], root)
		level++
	}
	return root
}

// MerkleTreeNode represents a node in the MerkleTree.
type MerkleTreeNode struct {
	hash       util.Uint256
	parent     *MerkleTreeNode
	leftChild  *MerkleTreeNode
	rightChild *MerkleTreeNode
}

// IsLeaf returns whether this node is a leaf node or not.
func (n *MerkleTreeNode) IsLeaf() bool {
	return n.leftChild == nil && n.rightChild == nil
}

// IsRoot returns whether this node is a root node or not.
func (n *MerkleTreeNode) IsRoot() bool {
	return n.parent == nil
}
