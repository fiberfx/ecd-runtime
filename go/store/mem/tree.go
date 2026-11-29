package mem

import (
	"bytes"
	"encoding/binary"

	eid "github.com/fiberfx/ecd-id/go"
)

// tree is a persistent ordered map from an eid to a V, in eid order, which is the byte order of the 16 bytes: a
// treap whose nodes are never changed once a state that holds them is published. A put copies the path from the root
// to its key and shares every other node with the tree it was made from, so both trees stay valid. The zero tree is
// empty.
type tree[V any] struct{ root *node[V] }

// node is one entry of a tree. pri is the treap's heap priority, a hash of the key, so the tree's shape depends only
// on its keys.
type node[V any] struct {
	key         eid.ID
	pri         uint64
	val         V
	left, right *node[V]
}

// get returns the value of k and true, or the zero V and false when t holds no k.
func (t tree[V]) get(k eid.ID) (V, bool) {
	for n := t.root; n != nil; {
		switch c := bytes.Compare(k[:], n.key[:]); {
		case c < 0:
			n = n.left
		case c > 0:
			n = n.right
		default:
			return n.val, true
		}
	}
	var zero V
	return zero, false
}

// put returns a tree that holds v at k and every other entry of t. t is unchanged.
func (t tree[V]) put(k eid.ID, v V) tree[V] {
	return tree[V]{root: insert(t.root, k, priority(k), v)}
}

// insert returns the root of a subtree that holds the entries of n and v at k, with priority p. It changes no node of
// n: each node on the path to k is a clone, and only a node made by this call is changed, as by a rotation.
func insert[V any](n *node[V], k eid.ID, p uint64, v V) *node[V] {
	if n == nil {
		return &node[V]{key: k, pri: p, val: v}
	}
	cp := clone(n)
	switch c := bytes.Compare(k[:], n.key[:]); {
	case c < 0:
		cp.left = insert(n.left, k, p, v)
		if cp.left.pri > cp.pri { // rotate right: the new left child is a node of this call
			top := cp.left
			cp.left, top.right = top.right, cp
			return top
		}
	case c > 0:
		cp.right = insert(n.right, k, p, v)
		if cp.right.pri > cp.pri { // rotate left
			top := cp.right
			cp.right, top.left = top.left, cp
			return top
		}
	default:
		cp.val = v
	}
	return cp
}

// clone returns a copy of n, which shares n's children.
func clone[V any](n *node[V]) *node[V] {
	c := *n
	return &c
}

// priority is the heap priority of k: a mix of its two halves by the finalizer of splitmix64, so that eids minted in
// order, which differ in their low bytes, spread over the priorities and the treap stays balanced in expectation.
func priority(k eid.ID) uint64 {
	return mix(binary.BigEndian.Uint64(k[:8]) ^ mix(binary.BigEndian.Uint64(k[8:])))
}

func mix(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	x ^= x >> 31
	return x
}

// iter yields the nodes of a tree in key order from a lower bound. It holds the nodes still to visit whose left
// subtree it has visited; the tree is immutable, so a commit never changes what it yields.
type iter[V any] struct{ stack []*node[V] }

// seek returns an iterator over the entries of t whose key is lo or above, in key order.
func (t tree[V]) seek(lo eid.ID) *iter[V] {
	it := &iter[V]{}
	for n := t.root; n != nil; {
		if bytes.Compare(n.key[:], lo[:]) >= 0 {
			it.stack = append(it.stack, n)
			n = n.left
		} else {
			n = n.right
		}
	}
	return it
}

// next returns the next node, or nil after the last.
func (it *iter[V]) next() *node[V] {
	if len(it.stack) == 0 {
		return nil
	}
	n := it.stack[len(it.stack)-1]
	it.stack = it.stack[:len(it.stack)-1]
	for m := n.right; m != nil; m = m.left {
		it.stack = append(it.stack, m)
	}
	return n
}
