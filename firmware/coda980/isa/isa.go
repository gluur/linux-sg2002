// Package isa describes the BIT instruction set of the CODA980 as specified in
// specs/fw2-bit-isa.md, and nothing more. Every encoding the spec leaves
// unspecified (fw2 section 8) is unknown to this package: Decode rejects it and
// Encode cannot produce it.
//
// A spec revision changes only the Ops table below.
package isa

import (
	"fmt"
	"slices"
)

// Form is the operand layout of an instruction.
type Form uint8

const (
	FImm7  Form = iota // op $A, imm7                       (fw2 3.1)
	FImm16             // op $A, imm16; two words           (fw2 3.2)
	FAcc2              // op $dst, $src                     (fw2 3.3)
	FMem               // op $A, [addr] | [arN] | [arN]+k   (fw2 3.4)
	FMvar              // mvar arN, imm16; two words        (fw2 3.5)
	FArAcc             // mtar arN, $A                      (fw2 3.5)
	FAccAr             // mfar $A, arN                      (fw2 3.5)
	FAccSr             // mfsr $A, sr:N                     (fw2 3.6)
	FSrAcc             // mtsr sr:N, $A                     (fw2 3.6)
	FSrImm             // mtsri sr:N, imm16; two words      (fw2 3.6)
	FIO                // ld.w/st.w $A, io:off; two words   (fw2 3.7)
	FJump              // jump/call[.cc] $A, addr; two words (fw2 3.8)
	FRet               // ret[.cc] $A                       (fw2 3.8)
	FJRel              // j[.cc] $A, target                 (fw2 3.8)
	FJr                // jr $0                             (fw2 3.8)
	FNone              // nop                               (fw2 3.8)
	FPage              // page n                            (fw2 3.9)
	FImm               // rep N | loop END | mul.h imm16; two words (fw2 3.9)
	FMemX              // ldx/mul [operand], no accumulator (fw2 3.9)
	FAcc               // mfp/macp/abs/... $A               (fw2 3.9, 3.10)
	FIOInd             // ld.wi $A, [arN] | [arN]+k         (fw2 3.7)
	FByte              // uba/ubb operand byte, bits 7-0    (fw2 3.11)
)

// Op is one row of the fw2 instruction tables.
type Op struct {
	Name  string
	Form  Form
	Match uint16 // the encoding with all variable fields 0
	Mask  uint16 // the bits fixed by the encoding
	Words int
	// Signed7 marks the imm7 operations that sign-extend (fw2 3.1). Shift
	// marks lsl and lsr, whose counts 32-127 are unspecified (fw2 3.1, 8).
	Signed7, Shift bool
	// Writes is true when the instruction writes the accumulator in its A
	// field (or dst for FAcc2). Used by the condition rule of fw2 section 4.
	Writes bool
	Ref    string // fw2 section
}

// Ops is fw2 section 3, row by row.
var Ops = []*Op{
	// 3.1 ALU with a 7-bit immediate. Bits 15-8 select the op.
	{Name: "add.b", Form: FImm7, Match: 0xA000, Mask: 0xFF00, Words: 1, Writes: true, Ref: "3.1"},
	{Name: "sub.b", Form: FImm7, Match: 0xA100, Mask: 0xFF00, Words: 1, Writes: true, Ref: "3.1"},
	{Name: "mv.b", Form: FImm7, Match: 0xA200, Mask: 0xFF00, Words: 1, Signed7: true, Writes: true, Ref: "3.1"},
	{Name: "max.b", Form: FImm7, Match: 0xA400, Mask: 0xFF00, Words: 1, Signed7: true, Writes: true, Ref: "3.1"},
	{Name: "min.b", Form: FImm7, Match: 0xA500, Mask: 0xFF00, Words: 1, Signed7: true, Writes: true, Ref: "3.1"},
	{Name: "and.b", Form: FImm7, Match: 0xA800, Mask: 0xFF00, Words: 1, Writes: true, Ref: "3.1"},
	{Name: "or.b", Form: FImm7, Match: 0xA900, Mask: 0xFF00, Words: 1, Writes: true, Ref: "3.1"},
	{Name: "xor.b", Form: FImm7, Match: 0xAA00, Mask: 0xFF00, Words: 1, Writes: true, Ref: "3.1"},
	{Name: "lsl", Form: FImm7, Match: 0xAE00, Mask: 0xFF00, Words: 1, Shift: true, Writes: true, Ref: "3.1"},
	{Name: "lsr", Form: FImm7, Match: 0xAF00, Mask: 0xFF00, Words: 1, Shift: true, Writes: true, Ref: "3.1"},

	// 3.2 ALU with a 16-bit immediate. Bits 3-1 select the op.
	{Name: "add.h", Form: FImm16, Match: 0xE000, Mask: 0xFFFE, Words: 2, Writes: true, Ref: "3.2"},
	{Name: "sub.h", Form: FImm16, Match: 0xE002, Mask: 0xFFFE, Words: 2, Writes: true, Ref: "3.2"},
	{Name: "mv.h", Form: FImm16, Match: 0xE004, Mask: 0xFFFE, Words: 2, Writes: true, Ref: "3.2"},
	{Name: "and.h", Form: FImm16, Match: 0xE008, Mask: 0xFFFE, Words: 2, Writes: true, Ref: "3.2"},
	{Name: "or.h", Form: FImm16, Match: 0xE00A, Mask: 0xFFFE, Words: 2, Writes: true, Ref: "3.2"},
	{Name: "xor.h", Form: FImm16, Match: 0xE00C, Mask: 0xFFFE, Words: 2, Writes: true, Ref: "3.2"},

	// 3.3 Two-accumulator ALU. Bit 0 dst, bit 1 src.
	{Name: "add.w", Form: FAcc2, Match: 0xE040, Mask: 0xFFFC, Words: 1, Writes: true, Ref: "3.3"},
	{Name: "sub.w", Form: FAcc2, Match: 0xE044, Mask: 0xFFFC, Words: 1, Writes: true, Ref: "3.3"},
	{Name: "mv.w", Form: FAcc2, Match: 0xE048, Mask: 0xFFFC, Words: 1, Writes: true, Ref: "3.3"},
	{Name: "and.w", Form: FAcc2, Match: 0xE050, Mask: 0xFFFC, Words: 1, Writes: true, Ref: "3.3"},
	{Name: "or.w", Form: FAcc2, Match: 0xE054, Mask: 0xFFFC, Words: 1, Writes: true, Ref: "3.3"},
	{Name: "xor.w", Form: FAcc2, Match: 0xE058, Mask: 0xFFFC, Words: 1, Writes: true, Ref: "3.3"},
	{Name: "max.w", Form: FAcc2, Match: 0xE060, Mask: 0xFFFC, Words: 1, Writes: true, Ref: "3.3"},
	{Name: "min.w", Form: FAcc2, Match: 0xE064, Mask: 0xFFFC, Words: 1, Writes: true, Ref: "3.3"},

	// 3.4 Data memory. Bit 15 = 0, bits 14-10 op, bit 9 A, bit 8 mode, 7-0 operand.
	{Name: "addh", Form: FMem, Match: 0 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},
	{Name: "addhu", Form: FMem, Match: 1 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},
	{Name: "stb0", Form: FMem, Match: 12 << 10, Mask: 0xFC00, Words: 1, Ref: "3.4"},
	{Name: "sthr", Form: FMem, Match: 14 << 10, Mask: 0xFC00, Words: 1, Ref: "3.4"},
	{Name: "ld", Form: FMem, Match: 10 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},
	{Name: "ldu", Form: FMem, Match: 11 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},
	{Name: "ldh", Form: FMem, Match: 8 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},
	{Name: "ldl", Form: FMem, Match: 19 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},
	{Name: "st", Form: FMem, Match: 15 << 10, Mask: 0xFC00, Words: 1, Ref: "3.4"},
	{Name: "sth", Form: FMem, Match: 13 << 10, Mask: 0xFC00, Words: 1, Ref: "3.4"},
	{Name: "add", Form: FMem, Match: 2 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},
	{Name: "cmp", Form: FMem, Match: 6 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},
	{Name: "lsl", Form: FMem, Match: 22 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},
	{Name: "lsr", Form: FMem, Match: 23 << 10, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.4"},

	// 3.5 Address registers.
	{Name: "mvar", Form: FMvar, Match: 0xE160, Mask: 0xFFF8, Words: 2, Ref: "3.5"},
	{Name: "mtar", Form: FArAcc, Match: 0xE090, Mask: 0xFFF0, Words: 1, Ref: "3.5"},
	{Name: "mfar", Form: FAccAr, Match: 0xE080, Mask: 0xFFF0, Words: 1, Writes: true, Ref: "3.5"},

	// 3.6 Special registers.
	{Name: "mfsr", Form: FAccSr, Match: 0xC800, Mask: 0xFC00, Words: 1, Writes: true, Ref: "3.6"},
	{Name: "mtsr", Form: FSrAcc, Match: 0xCC00, Mask: 0xFC00, Words: 1, Ref: "3.6"},
	{Name: "mtsri", Form: FSrImm, Match: 0xD000, Mask: 0xFE00, Words: 2, Ref: "3.6"},

	// 3.7 I/O.
	{Name: "ld.w", Form: FIO, Match: 0xE0C0, Mask: 0xFFFE, Words: 2, Writes: true, Ref: "3.7"},
	{Name: "st.w", Form: FIO, Match: 0xE0C2, Mask: 0xFFFE, Words: 2, Ref: "3.7"},
	{Name: "ld.wi", Form: FIOInd, Match: 0x9E00, Mask: 0xFF00, Words: 1, Writes: true, Ref: "3.7"},

	// 3.8 Control flow.
	{Name: "jump", Form: FJump, Match: 0xE400, Mask: 0xFFF0, Words: 2, Ref: "3.8"},
	{Name: "call", Form: FJump, Match: 0xE410, Mask: 0xFFF0, Words: 2, Ref: "3.8"},
	{Name: "ret", Form: FRet, Match: 0xE420, Mask: 0xFFF0, Words: 1, Ref: "3.8"},
	{Name: "j", Form: FJRel, Match: 0xF000, Mask: 0xF800, Words: 1, Ref: "3.8"},
	{Name: "rcall", Form: FJRel, Match: 0xF800, Mask: 0xF800, Words: 1, Ref: "3.8"},
	{Name: "jr", Form: FJr, Match: 0xE67C, Mask: 0xFFFF, Words: 1, Ref: "3.8"},
	{Name: "nop", Form: FNone, Match: 0xE190, Mask: 0xFFFF, Words: 1, Ref: "3.8"},

	// 3.9 Data page, loops and multiplier.
	{Name: "page", Form: FPage, Match: 0xC000, Mask: 0xFF00, Words: 1, Ref: "3.9"},
	{Name: "rep", Form: FImm, Match: 0xE188, Mask: 0xFFFF, Words: 2, Ref: "3.9"},
	{Name: "loop", Form: FImm, Match: 0xE184, Mask: 0xFFFF, Words: 2, Ref: "3.9"},
	{Name: "ldx", Form: FMemX, Match: 0x8400, Mask: 0xFE00, Words: 1, Ref: "3.9"},
	{Name: "mul", Form: FMemX, Match: 0x8200, Mask: 0xFE00, Words: 1, Ref: "3.9"},
	{Name: "mul.h", Form: FImm, Match: 0xE182, Mask: 0xFFFF, Words: 2, Ref: "3.9"},
	{Name: "mfp", Form: FAcc, Match: 0xE018, Mask: 0xFFFE, Words: 1, Writes: true, Ref: "3.9"},
	{Name: "macp", Form: FAcc, Match: 0xE01C, Mask: 0xFFFE, Words: 1, Writes: true, Ref: "3.9"},

	// 3.10 Single-accumulator operations. Bit 0 A.
	{Name: "abs", Form: FAcc, Match: 0xE010, Mask: 0xFFFE, Words: 1, Writes: true, Ref: "3.10"},
	{Name: "neg", Form: FAcc, Match: 0xE012, Mask: 0xFFFE, Words: 1, Writes: true, Ref: "3.10"},
	{Name: "not", Form: FAcc, Match: 0xE014, Mask: 0xFFFE, Words: 1, Writes: true, Ref: "3.10"},
	{Name: "lnot", Form: FAcc, Match: 0xE016, Mask: 0xFFFE, Words: 1, Writes: true, Ref: "3.10"},
	{Name: "bool", Form: FAcc, Match: 0xE01A, Mask: 0xFFFE, Words: 1, Writes: true, Ref: "3.10"},
	{Name: "ue01e", Form: FAcc, Match: 0xE01E, Mask: 0xFFFE, Words: 1, Ref: "3.10"},

	// 5.2 The wait after a cmd 0xB start.
	{Name: "ue1e1", Form: FNone, Match: 0xE1E1, Mask: 0xFFFF, Words: 1, Ref: "5.2"},

	// 6 reti and the control words with no visible effect.
	{Name: "reti", Form: FNone, Match: 0xE470, Mask: 0xFFFF, Words: 1, Ref: "6"},
	{Name: "ue16a", Form: FNone, Match: 0xE16A, Mask: 0xFFFF, Words: 1, Ref: "6"},
	{Name: "ue180", Form: FNone, Match: 0xE180, Mask: 0xFFFF, Words: 1, Ref: "6"},
	{Name: "ue181", Form: FNone, Match: 0xE181, Mask: 0xFFFF, Words: 1, Ref: "6"},
	{Name: "ue168", Form: FNone, Match: 0xE168, Mask: 0xFFFF, Words: 1, Ref: "6"},
	{Name: "ue128", Form: FNone, Match: 0xE128, Mask: 0xFFFF, Words: 1, Ref: "6"},

	// 3.11 Stream-writer instructions (fw2 v6). Only the operand bytes of
	// StreamOperand are specified.
	{Name: "uba", Form: FByte, Match: 0xBA00, Mask: 0xFF00, Words: 1, Ref: "3.11"},
	{Name: "ubb", Form: FByte, Match: 0xBB00, Mask: 0xFF00, Words: 1, Ref: "3.11"},
}

// Stream-writer operand bytes, fw2 3.11.
const (
	UbaByte  = 0x8E // uba: append the low 8 bits of $0
	UbaZeros = 0xC0 // uba: 0xC0 + (n - 1) appends n zero bits, n = 1-32
	UbaOne   = 0xE0 // uba: append one 1 bit
	UbbUE    = 0xFC // ubb: append ue(v), v = $0
	UbbSE    = 0xFE // ubb: append se(v), v = $0
)

// StreamOperand reports whether fw2 3.11 specifies operand byte b for the
// stream-writer instruction name.
func StreamOperand(name string, b int) bool {
	switch name {
	case "uba":
		return b == UbaByte || b == UbaOne || b >= UbaZeros && b < UbaZeros+32
	case "ubb":
		return b == UbbUE || b == UbbSE
	}
	return false
}

// Limits from fw2 v6.
const (
	MaxPage   = 0xC    // page n, 3.9
	MaxInc    = 1      // post-increment field, 3.4 and 3.7
	MaxShift  = 31     // lsl/lsr count, 3.1
	StackSize = 16     // return stack, 1
	ProgLimit = 0x2800 // program memory holds at least this many words; beyond is unspecified, 1 and 8
)

// SpecRegs are the special registers of fw2 section 5 and of the stream-writer
// spec fw3a (section 2-5, which fw2 v6 3.11 refers to); every other number is
// unspecified (fw2 8). Conform restricts the direction of access.
var SpecRegs = map[int]string{
	0x022: "loop count",
	0x100: "host interrupt",
	0x110: "DMA1 external address",
	0x111: "DMA1 internal address",
	0x112: "DMA1 length",
	0x113: "DMA1 command",
	0x114: "DMA1 busy",

	// fw3b.
	0x040: "CABAC start", 0x041: "CABAC start argument", 0x042: "CABAC start busy",
	0x130: "encoder K1", 0x180: "encoder columns", 0x187: "encoder line buffer",
	0x199: "encoder data-memory area", 0x1B4: "encoder columns", 0x1C0: "encoder K6",
	0x04D: "slice bits produced", 0x04F: "stream restart value", 0x16F: "stream restart pulse",
	0x1C1: "encoder QP and type", 0x1DC: "entropy step", 0x1DF: "entropy step done",

	// fw3a 2, C1: the GBU group.
	0x030: "stream C1", 0x033: "stream C1", 0x034: "stream C1", 0x035: "stream C1",
	0x036: "stream C1", 0x037: "stream C1", 0x038: "stream C1", 0x039: "stream C1",
	0x046: "stream C1", 0x047: "stream C1",
	0x127: "stream C2",
	0x160: "stream C3",
	0x125: "stream C4",
	0x12D: "stream C5",
	0x12E: "stream output address (C6)",
	// fw3a 2, C7: the restart group.
	0x144: "stream C7", 0x145: "stream C7", 0x149: "stream C7", 0x14F: "stream C7",
	0x152: "stream C7", 0x163: "stream C7", 0x168: "stream C7", 0x16B: "stream C7",
	0x162: "stream raw byte",
	0x14C: "stream flush",
	0x124: "stream status (bit 30: flush done)",
	0x12A: "stream byte count",
	0x14D: "stream raw-byte handshake",
}

// srWritable lists the registers fw2 section 5 and fw3a give a write function.
var srWritable = map[int]bool{
	0x022: true, 0x100: true, 0x110: true, 0x111: true, 0x112: true, 0x113: true,
	0x030: true, 0x033: true, 0x034: true, 0x035: true, 0x036: true, 0x037: true,
	0x038: true, 0x039: true, 0x046: true, 0x047: true,
	0x127: true, 0x160: true, 0x125: true, 0x12D: true, 0x12E: true,
	0x144: true, 0x145: true, 0x149: true, 0x14F: true, 0x152: true, 0x163: true,
	0x168: true, 0x16B: true, 0x162: true, 0x14C: true,
	0x040: true, 0x041: true, 0x130: true, 0x180: true, 0x187: true, 0x199: true,
	0x1B4: true, 0x1C0: true, 0x1C1: true, 0x1DC: true, 0x04F: true, 0x16F: true,
	0x124: true, // fw3b v4 R3.6, R5.11
}

// srWriteOnly lists the fw3a registers that fw3a gives no read function.
// (sr:0x12E reads back as written, fw3a R2.2; sr:0x039 is informative only,
// fw2 3.11.) The fw2 section 5 registers keep fw2's rules.
var srWriteOnly = map[int]bool{
	0x030: true, 0x033: true, 0x035: true, 0x036: true, 0x037: true,
	0x038: true, 0x039: true, 0x046: true, 0x047: true,
	0x040: true, 0x041: true, 0x130: true, 0x180: true, 0x187: true, 0x199: true,
	0x1B4: true, 0x1C0: true, 0x1C1: true, 0x1DC: true, 0x04F: true, 0x16F: true,
	0x127: true, 0x160: true, 0x125: true, 0x12D: true,
	0x144: true, 0x145: true, 0x149: true, 0x14F: true, 0x152: true, 0x163: true,
	0x168: true, 0x16B: true, 0x162: true, 0x14C: true,
}

// SRValues are the only values fw2 and fw3a specify for a register: sr:0x100
// (fw2 5), the constant rows C1-C5 and C7 of fw3a section 2, and the flush
// command of fw3a R4.1.
var SRValues = map[int]uint32{
	0x100: HostIntValue,
	0x030: 0, 0x033: 0, 0x034: 0, 0x035: 0, 0x036: 0xFF, 0x037: 0x80,
	0x038: 0, 0x039: 0, 0x046: 0, 0x047: 0,
	0x127: 0x80,
	0x160: 0x18B8,
	0x125: 0x0F000033,
	0x12D: 0x00020003,
	0x144: 0, 0x145: 0, 0x149: 0, 0x14F: 0, 0x152: 0, 0x163: 0, 0x168: 0, 0x16B: 0,
	0x14C: 0x30,
	0x040: 2, 0x130: 8, 0x1C0: 0x100, 0x1DC: 1, 0x199: 0x240, 0x04F: 0x170000, // fw3b
	0x124: 0x50000000, // fw3b v4 R3.6
}

// SRMore are further values fw3b v4 R5.11 specifies besides those of SRValues:
// the acknowledge of bit 28, and sr:0x125 with bit 23 set.
var SRMore = map[int][]uint32{
	0x124: {0x10000000},
	0x125: {0x0F800033},
}

// SRValueOK reports whether v may be written to sr:n: any value for a register
// without specified values, else one of them.
func SRValueOK(n int, v uint32) bool {
	want, ok := SRValues[n]
	return !ok || v == want || slices.Contains(SRMore[n], v)
}

// StreamLimitOK reports whether v is a value fw3b R5.1 describes for sr:0x12D:
// L << 8 | 3 with L a multiple of 512 above 0. fw3a's 0x20003 is L = 512.
func StreamLimitOK(v int64) bool {
	return v&0xFF == 3 && v>>8 > 0 && v>>32 == 0 && v>>8%512 == 0
}

// IsEncoderReg reports whether n is one of the encoder registers of fw3b.
func IsEncoderReg(n int) bool {
	switch n {
	case 0x040, 0x041, 0x042, 0x04D, 0x04F, 0x16F, 0x130, 0x180, 0x187, 0x199, 0x1B4, 0x1C0, 0x1C1, 0x1DC, 0x1DF:
		return true
	}
	return false
}

// IsStreamReg reports whether n is one of the fw3a stream-unit registers.
func IsStreamReg(n int) bool {
	_, ok := SpecRegs[n]
	fw2 := n == SRLoopCount || n == SRHostInt || n >= SRDMAExt && n <= SRDMABusy || IsEncoderReg(n)
	return ok && !fw2
}

// Stream-unit registers of fw3a used by name.
const (
	SRStreamAddr   = 0x12E
	SRStreamRaw    = 0x162
	SRStreamFlush  = 0x14C
	SRStreamStatus = 0x124
	SRStreamCount  = 0x12A
	SRStreamShake  = 0x14D
	SRStreamPos    = 0x034   // bits 2-0: the bit position (fw3b R5.2)
	SRStreamLimit  = 0x12D   // C5; L << 8 | 3 for slices (fw3b R5.1)
	StreamDoneBit  = 1 << 30 // sr:0x124, fw3a R4.2
)

// DMA command values of fw2 section 5.
const (
	DMAToProgram = 0xB
	DMAToData    = 0x3
	DMAToExt     = 0x2
	SRLoopCount  = 0x022
	SRHostInt    = 0x100
	// HostIntValue is the one value fw2 v5 section 5 specifies for sr:0x100:
	// writing 1 raises the host interrupt, 2 does not, others are unspecified.
	HostIntValue = 1
	SRDMAExt     = 0x110
	SRDMAInt     = 0x111
	SRDMALen     = 0x112
	SRDMACmd     = 0x113
	SRDMABusy    = 0x114
)

// PDMALens are the cmd 0xB lengths fw2 5.2 specifies; the internal address
// must be a multiple of 4.
var PDMALens = []int{4, 8, 16, 32}

// Condition codes, fw2 section 4. cc 6 is unspecified.
const (
	CondAlways = 7
	condBad    = 6
)

// CondNames maps cc to its suffix; index 6 is empty (unspecified) and 7 is
// "always", written without a suffix.
var CondNames = [8]string{"gt", "ge", "lt", "le", "nz", "z", "", ""}

// CondByName returns the cc for a suffix.
func CondByName(s string) (int, bool) {
	for i, n := range CondNames {
		if n != "" && n == s {
			return i, true
		}
	}
	return 0, false
}

// HasCond reports whether the form carries a cc field.
func (o *Op) HasCond() bool { return o.Form == FJump || o.Form == FRet || o.Form == FJRel }

// Filler words fw2 section 6 calls safe in vector slots 1-15: reti (0xE470)
// then a nop.
const (
	VectorFiller = 0xE470
	Nop          = 0xE190
)

// JOffMin and JOffMax bound the 7-bit signed offset of j (fw2 3.8).
const (
	JOffMin = -64
	JOffMax = 63
)

// Inst is one decoded or to-be-encoded instruction. Which fields matter
// depends on Op.Form.
type Inst struct {
	Op  *Op
	A   int // accumulator; dst for FAcc2
	Src int // FAcc2 source accumulator
	// Imm is the imm7 value (decoded per extension), the imm16 parameter, the
	// direct data address, the I/O word address, or the jump/call target.
	Imm int
	Ind bool // FMem indirect mode
	Reg int  // address register (FMem indirect, FMvar, FArAcc, FAccAr)
	Inc int  // post-increment: FMem bits 7-4, FIOInd bits 6-4
	N   int  // special register number
	CC  int
	Off int // FJRel offset in words
}

// Decode decodes the instruction word w; param is the following word, used
// only by two-word instructions. ok is false for every encoding fw2 does not
// specify.
func Decode(w, param uint16) (Inst, bool) {
	for _, op := range Ops {
		if w&op.Mask != op.Match {
			continue
		}
		in := Inst{Op: op}
		a := int(w & 1)
		switch op.Form {
		case FImm7:
			in.A = a
			v := int(w>>1) & 0x7F
			if op.Signed7 && v >= 64 {
				v -= 128
			}
			if op.Shift && v > MaxShift {
				return Inst{}, false
			}
			in.Imm = v
		case FImm16:
			in.A, in.Imm = a, int(param)
		case FAcc2:
			in.A, in.Src = a, int(w>>1)&1
		case FMem, FMemX:
			if op.Form == FMem {
				in.A = int(w>>9) & 1
			}
			if w&0x100 != 0 {
				in.Ind = true
				if w&0x8 != 0 { // bits 3-0 name ar0-ar7 only
					return Inst{}, false
				}
				in.Reg, in.Inc = int(w)&7, int(w>>4)&0xF
				if in.Inc > MaxInc {
					return Inst{}, false
				}
			} else {
				in.Imm = int(w & 0xFF)
			}
		case FIOInd:
			in.A = int(w>>7) & 1
			if w&0x8 != 0 { // bits 3-0 name ar0-ar7 only
				return Inst{}, false
			}
			in.Ind, in.Reg, in.Inc = true, int(w)&7, int(w>>4)&7
			if in.Inc > MaxInc {
				return Inst{}, false
			}
		case FMvar:
			in.Reg, in.Imm = int(w&7), int(param)
		case FArAcc, FAccAr:
			in.A, in.Reg = a, int(w>>1)&7
		case FAccSr, FSrAcc:
			in.A = a
			in.N = int(w>>1)&0xFF | int(w>>9&1)<<8
			if _, ok := SpecRegs[in.N]; !ok {
				return Inst{}, false
			}
		case FSrImm:
			in.N, in.Imm = int(w&0x1FF), int(param)
			if _, ok := SpecRegs[in.N]; !ok {
				return Inst{}, false
			}
		case FByte:
			in.Imm = int(w & 0xFF)
			if !StreamOperand(op.Name, in.Imm) {
				return Inst{}, false
			}
		case FPage:
			in.Imm = int(w & 0xFF)
			if in.Imm > MaxPage {
				return Inst{}, false
			}
		case FImm:
			in.Imm = int(param)
		case FAcc:
			in.A = a
		case FIO:
			in.A, in.Imm = a, int(param)
		case FJump, FRet, FJRel:
			in.A, in.CC = a, int(w>>1)&7
			if in.CC == condBad {
				return Inst{}, false
			}
			if op.Form == FJump {
				in.Imm = int(param)
			}
			if op.Form == FJRel {
				v := int(w>>4) & 0x7F
				if v >= 64 {
					v -= 128
				}
				in.Off = v
			}
		}
		return in, true
	}
	return Inst{}, false
}

// Encode returns the instruction's words. It checks that every field fits its
// encoding; Conform checks the stricter rules of fw2 on top.
func Encode(in Inst) ([]uint16, error) {
	op := in.Op
	if op == nil {
		return nil, fmt.Errorf("no operation")
	}
	acc := func(v int, what string) (uint16, error) {
		if v != 0 && v != 1 {
			return 0, fmt.Errorf("%s: accumulator must be $0 or $1", op.Name)
		}
		return uint16(v), nil
	}
	u16 := func(v int, what string) (uint16, error) {
		if v < 0 || v > 0xFFFF {
			return 0, fmt.Errorf("%s: %s %d out of range 0..0xffff", op.Name, what, v)
		}
		return uint16(v), nil
	}
	reg := func(v int) (uint16, error) {
		if v < 0 || v > 7 {
			return 0, fmt.Errorf("%s: address register ar%d out of range ar0..ar7", op.Name, v)
		}
		return uint16(v), nil
	}
	w := op.Match
	var p uint16
	var err error
	a, err := acc(in.A, "A")
	if err != nil && op.Form != FMvar && op.Form != FSrImm && op.Form != FJr && op.Form != FNone &&
		op.Form != FIOInd &&
		op.Form != FPage && op.Form != FImm && op.Form != FMemX && op.Form != FByte {
		return nil, err
	}
	switch op.Form {
	case FImm7:
		lo, hi := 0, 127
		if op.Signed7 {
			lo, hi = -64, 63
		}
		if op.Shift {
			hi = MaxShift
		}
		if in.Imm < lo || in.Imm > hi {
			return nil, fmt.Errorf("%s: immediate %d does not fit 7 bits (%d..%d)", op.Name, in.Imm, lo, hi)
		}
		w |= uint16(in.Imm&0x7F)<<1 | a
	case FImm16:
		if p, err = u16(in.Imm, "immediate"); err != nil {
			return nil, err
		}
		w |= a
	case FAcc2:
		s, err := acc(in.Src, "src")
		if err != nil {
			return nil, err
		}
		w |= s<<1 | a
	case FMem, FMemX:
		if op.Form == FMem {
			w |= a << 9
		}
		if in.Ind {
			r, err := reg(in.Reg)
			if err != nil {
				return nil, err
			}
			if in.Inc < 0 || in.Inc > MaxInc {
				return nil, fmt.Errorf("%s: post-increment %d; fw2 3.4 specifies only 0 and 1", op.Name, in.Inc)
			}
			w |= 0x100 | uint16(in.Inc)<<4 | r
		} else {
			if in.Imm < 0 || in.Imm > 0xFF {
				return nil, fmt.Errorf("%s: direct address %d out of range 0..255", op.Name, in.Imm)
			}
			w |= uint16(in.Imm)
		}
	case FIOInd:
		r, err := reg(in.Reg)
		if err != nil {
			return nil, err
		}
		if in.A != 0 && in.A != 1 {
			return nil, fmt.Errorf("%s: accumulator must be $0 or $1", op.Name)
		}
		if !in.Ind || in.Inc < 0 || in.Inc > MaxInc {
			return nil, fmt.Errorf("%s: post-increment %d; fw2 3.7 specifies only 0 and 1", op.Name, in.Inc)
		}
		w |= uint16(in.A)<<7 | uint16(in.Inc)<<4 | r
	case FMvar:
		r, err := reg(in.Reg)
		if err != nil {
			return nil, err
		}
		if p, err = u16(in.Imm, "immediate"); err != nil {
			return nil, err
		}
		w |= r
	case FArAcc, FAccAr:
		r, err := reg(in.Reg)
		if err != nil {
			return nil, err
		}
		w |= r<<1 | a
	case FAccSr, FSrAcc:
		if err := specReg(op, in.N); err != nil {
			return nil, err
		}
		w |= uint16(in.N>>8&1)<<9 | uint16(in.N&0xFF)<<1 | a
	case FSrImm:
		if err := specReg(op, in.N); err != nil {
			return nil, err
		}
		if p, err = u16(in.Imm, "immediate"); err != nil {
			return nil, err
		}
		w |= uint16(in.N & 0x1FF)
	case FIO:
		if p, err = u16(in.Imm, "I/O word address"); err != nil {
			return nil, err
		}
		w |= a
	case FJump, FRet, FJRel:
		if in.CC < 0 || in.CC > 7 || in.CC == condBad {
			return nil, fmt.Errorf("%s: condition code %d is unspecified", op.Name, in.CC)
		}
		w |= uint16(in.CC)<<1 | a
		if op.Form == FJump {
			if p, err = u16(in.Imm, "target address"); err != nil {
				return nil, err
			}
		}
		if op.Form == FJRel {
			if in.Off < JOffMin || in.Off > JOffMax {
				return nil, fmt.Errorf("j: offset %d words out of range %d..%d (use jump)", in.Off, JOffMin, JOffMax)
			}
			w |= uint16(in.Off&0x7F) << 4
		}
	case FJr:
		if in.A != 0 {
			return nil, fmt.Errorf("jr: only $0 is specified")
		}
	case FNone:
	case FByte:
		if !StreamOperand(op.Name, in.Imm) {
			return nil, fmt.Errorf("%s: operand %#x is not in fw2 3.11, so it is unspecified", op.Name, in.Imm)
		}
		w |= uint16(in.Imm)
	case FPage:
		if in.Imm < 0 || in.Imm > MaxPage {
			return nil, fmt.Errorf("page %d: fw2 3.9 specifies only pages 0..%d", in.Imm, MaxPage)
		}
		w |= uint16(in.Imm)
	case FImm:
		lo := 0
		if op.Name == "mul.h" { // a signed 16-bit factor (fw2 3.9)
			lo = -0x8000
		}
		if in.Imm < lo || in.Imm > 0xFFFF {
			return nil, fmt.Errorf("%s: immediate %d out of range %d..0xffff", op.Name, in.Imm, lo)
		}
		p = uint16(in.Imm)
	case FAcc:
		w |= a
	}
	if op.Words == 2 {
		return []uint16{w, p}, nil
	}
	return []uint16{w}, nil
}

func specReg(op *Op, n int) error {
	if _, ok := SpecRegs[n]; !ok {
		return fmt.Errorf("%s: sr:%#x is not in fw2 section 5 or fw3a, so it is unspecified", op.Name, n)
	}
	return nil
}

// Conform checks the MUST rules of fw2 and fw3a that a single instruction can
// break beyond its encoding: writes to special registers without a write
// function and reads of fw3a registers without a read function, immediate
// values other than the specified ones (sr:0x100, the fw3a constants and raw
// bytes), and immediate DMA addresses, lengths and commands (fw2 section 5).
func Conform(in Inst) error {
	op := in.Op
	if (op.Form == FSrAcc || op.Form == FSrImm) && !srWritable[in.N] {
		return fmt.Errorf("%s: fw2 section 5 and fw3a give sr:%#x no write function", op.Name, in.N)
	}
	if op.Form == FAccSr && srWriteOnly[in.N] {
		return fmt.Errorf("mfsr: fw3a gives sr:%#x no read function", in.N)
	}
	if op.Form == FSrImm {
		if want := SRValues[in.N]; !SRValueOK(in.N, uint32(in.Imm)) {
			if in.N == SRHostInt {
				return fmt.Errorf("mtsri: sr:0x100 = %#x; fw2 section 5 specifies only the value 1 (2 does not raise the interrupt)", in.Imm)
			}
			return fmt.Errorf("mtsri: sr:%#x = %#x; fw3a specifies only %#x", in.N, in.Imm, want)
		}
		switch in.N {
		case SRStreamRaw:
			if in.Imm > 0xFF {
				return fmt.Errorf("mtsri: sr:0x162 takes one byte (0-255, fw3a section 3), not %#x", in.Imm)
			}
		case SRStreamAddr:
			if in.Imm%8 != 0 {
				return fmt.Errorf("mtsri: stream output address %#x; fw3a R2.2 asks for a multiple of 8", in.Imm)
			}
		case SRDMALen:
			if in.Imm == 0 || in.Imm%2 != 0 {
				return fmt.Errorf("mtsri: DMA length %d; fw2 section 5 requires an even length above 0", in.Imm)
			}
		case SRDMAExt:
			if in.Imm%8 != 0 {
				return fmt.Errorf("mtsri: DMA external address %#x; fw2 5.1 requires a multiple of 8 bytes", in.Imm)
			}
		case SRDMACmd:
			if in.Imm != DMAToProgram && in.Imm != DMAToData && in.Imm != DMAToExt {
				return fmt.Errorf("mtsri: DMA command %#x is unspecified (fw2 section 5: 0xb, 0x3, 0x2)", in.Imm)
			}
		}
	}
	return nil
}

// WritesAcc returns the accumulator the instruction writes, or -1.
func (in Inst) WritesAcc() int {
	if in.Op.Writes {
		return in.A
	}
	return -1
}

// Conditional reports whether the instruction tests an accumulator.
func (in Inst) Conditional() bool { return in.Op.HasCond() && in.CC != CondAlways }

// Format renders the instruction in bitas syntax. A j target is written
// relative to "." (the instruction's own address).
func Format(in Inst) string {
	op := in.Op
	ac := func(v int) string { return fmt.Sprintf("$%d", v) }
	switch op.Form {
	case FImm7:
		return fmt.Sprintf("%s %s, %d", op.Name, ac(in.A), in.Imm)
	case FImm16:
		return fmt.Sprintf("%s %s, %#x", op.Name, ac(in.A), in.Imm)
	case FAcc2:
		return fmt.Sprintf("%s %s, %s", op.Name, ac(in.A), ac(in.Src))
	case FMem:
		m := fmt.Sprintf("[%#x]", in.Imm)
		if in.Ind {
			m = fmt.Sprintf("[ar%d]", in.Reg)
			if in.Inc != 0 {
				m += fmt.Sprintf("+%d", in.Inc)
			}
		}
		return fmt.Sprintf("%s %s, %s", op.Name, ac(in.A), m)
	case FMvar:
		return fmt.Sprintf("mvar ar%d, %#x", in.Reg, in.Imm)
	case FArAcc:
		return fmt.Sprintf("mtar ar%d, %s", in.Reg, ac(in.A))
	case FAccAr:
		return fmt.Sprintf("mfar %s, ar%d", ac(in.A), in.Reg)
	case FAccSr:
		return fmt.Sprintf("mfsr %s, sr:%#x", ac(in.A), in.N)
	case FSrAcc:
		return fmt.Sprintf("mtsr sr:%#x, %s", in.N, ac(in.A))
	case FSrImm:
		return fmt.Sprintf("mtsri sr:%#x, %#x", in.N, in.Imm)
	case FIO:
		return fmt.Sprintf("%s %s, io:%#x", op.Name, ac(in.A), in.Imm*4)
	case FJump, FRet, FJRel:
		s := op.Name
		var args []string
		if in.CC != CondAlways {
			s += "." + CondNames[in.CC]
			args = append(args, ac(in.A))
		} else if in.A != 0 {
			args = append(args, ac(in.A))
		}
		switch op.Form {
		case FJump:
			args = append(args, fmt.Sprintf("%#x", in.Imm))
		case FJRel:
			if in.Off < 0 {
				args = append(args, fmt.Sprintf(".-%d", -in.Off))
			} else {
				args = append(args, fmt.Sprintf(".+%d", in.Off))
			}
		}
		for i, a := range args {
			if i == 0 {
				s += " " + a
			} else {
				s += ", " + a
			}
		}
		return s
	case FJr:
		return "jr $0"
	case FNone:
		return op.Name
	case FIOInd:
		m := fmt.Sprintf("[ar%d]", in.Reg)
		if in.Inc != 0 {
			m += fmt.Sprintf("+%d", in.Inc)
		}
		return fmt.Sprintf("%s %s, %s", op.Name, ac(in.A), m)
	case FPage:
		return fmt.Sprintf("page %d", in.Imm)
	case FByte:
		return fmt.Sprintf("%s %#x", op.Name, in.Imm)
	case FImm:
		return fmt.Sprintf("%s %#x", op.Name, in.Imm)
	case FMemX:
		m := fmt.Sprintf("[%#x]", in.Imm)
		if in.Ind {
			m = fmt.Sprintf("[ar%d]", in.Reg)
			if in.Inc != 0 {
				m += fmt.Sprintf("+%d", in.Inc)
			}
		}
		return op.Name + " " + m
	case FAcc:
		return fmt.Sprintf("%s %s", op.Name, ac(in.A))
	}
	return "?"
}

// ByName returns the operations with the given mnemonic (lsl has two).
func ByName(name string) []*Op {
	var r []*Op
	for _, o := range Ops {
		if o.Name == name {
			r = append(r, o)
		}
	}
	return r
}
