// Package image writes and reads the CODA980 firmware file format of
// specs/fw1-coda980-host-abi.md section 2: little-endian 16-bit words, stored
// in groups of four whose order the host reverses when it downloads the first
// BootWords words to program memory.
package image

import (
	"encoding/binary"
	"fmt"
)

const (
	// BootWords is the number of program words the host downloads (fw1 2, step 3).
	BootWords = 2048
	// MaxBytes is the size of the code buffer (fw1 R2.2).
	MaxBytes = 272 * 1024
	// Group is the number of words whose order is reversed (fw1 2, step 4).
	Group = 4
)

// Order says how a chunk's words are stored in the file.
type Order int

const (
	// Grouped stores each group of four words reversed, as the boot code must
	// be (fw1 R2.1).
	Grouped Order = iota
	// Linear stores the words in program order.
	Linear
)

func (o Order) String() string {
	if o == Linear {
		return "linear"
	}
	return "grouped"
}

// Chunk is a run of words placed at a word offset in the file.
type Chunk struct {
	Off   int // in words; must be a multiple of Group
	Words []uint16
	Order Order
	Fill  uint16 // pads the last group
}

// Padded returns n rounded up to a whole group.
func Padded(n int) int { return (n + Group - 1) / Group * Group }

// Build lays the chunks out in a file. Chunks must not overlap. Gaps between
// chunks are zero.
func Build(chunks []Chunk) ([]byte, error) {
	end := 0
	for _, c := range chunks {
		if c.Off%Group != 0 {
			return nil, fmt.Errorf("chunk at word %d is not aligned to %d words", c.Off, Group)
		}
		if e := c.Off + Padded(len(c.Words)); e > end {
			end = e
		}
	}
	if end*2 > MaxBytes {
		return nil, fmt.Errorf("image is %d bytes, more than the %d-byte code buffer (fw1 R2.2)", end*2, MaxBytes)
	}
	phys := make([]uint16, end)
	used := make([]bool, end)
	for _, c := range chunks {
		n := Padded(len(c.Words))
		w := make([]uint16, n)
		copy(w, c.Words)
		for i := len(c.Words); i < n; i++ {
			w[i] = c.Fill
		}
		for i := range n {
			j := c.Off + i
			if c.Order == Grouped {
				g := i / Group * Group
				j = c.Off + g + (Group - 1 - (i - g))
			}
			if used[j] {
				return nil, fmt.Errorf("chunks overlap at file word %d", j)
			}
			used[j] = true
			phys[j] = w[i]
		}
	}
	b := make([]byte, 2*end)
	for i, w := range phys {
		binary.LittleEndian.PutUint16(b[2*i:], w)
	}
	return b, nil
}

// Unpack returns the program words a host would see if it downloaded the whole
// file with the group reversal of fw1 section 2. The file length must be a
// whole number of groups.
func Unpack(b []byte) ([]uint16, error) {
	if len(b)%(2*Group) != 0 {
		return nil, fmt.Errorf("file length %d is not a multiple of %d bytes", len(b), 2*Group)
	}
	n := len(b) / 2
	out := make([]uint16, n)
	for i := range n {
		g := i / Group * Group
		j := g + (Group - 1 - (i - g))
		out[i] = binary.LittleEndian.Uint16(b[2*j:])
	}
	return out, nil
}
