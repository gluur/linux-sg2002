; M3 rev 6: M2's commands plus real pictures: PIC_RUN encodes the source picture
; as one IDR or P slice, CABAC, at the host's QP (fw1 7.5, fw4 4, fw3b), or
; for P pictures below it when they stay far below their target (fw1 7.5.2).
;
; Built from specs/fw1-coda980-host-abi.md (v5), specs/fw2-bit-isa.md (v6),
; specs/fw3a-stream-writer.md (v5), specs/fw3b-picture-encode.md (v4) and
; specs/fw4-h264-output.md (v3) only.
;
; Commands as in M2, except:
;   SEQ_INIT      also refuses what fw3b does not cover: deblocking and chroma
;                 QP parameters, constrained intra prediction, several slices,
;                 field coding, pictures over 2048 samples wide or high.
;   SET_FRAME_BUF keeps the two reconstruction frames (fw1 R5.1).
;   ENCODE_HEADER takes a PPS with CABAC only.
;   PIC_RUN       encodes. A picture that cannot start or whose wait runs out
;                 is a failed picture (fw3b R5.7): the encoder is reset (R6.2),
;                 the output is a filler data NAL unit, 0x1D8 is 0, and the next
;                 picture is an IDR picture (R6.4). A picture that does not fit
;                 the output buffer is encoded again at a higher QP in the same
;                 PIC_RUN (R5.9), up to QP 51 or the upper bound of 0x1D4, and
;                 reported at that QP. A P picture is encoded at the host's QP
;                 less D, where D rises by 2 (to 12) after a P picture under a
;                 fifth of its target and falls by 1 otherwise (fw1 R7.22-R7.25).
;                 The
;                 stream unit is continued when it stops at L, and emptied
;                 before a repeat or a failed picture's report (R5.11).
;
; All state is in the work buffer: the host restarts the BIT around every
; picture (fw1 R3.7). BIT_RD_PTR is never written (fw1 R4.9).
;
; Register use: $0, $1 and ar0; data memory page 0, words 0x10-0xAF, and the
; zero area 0x200-0x3FF of fw3b R3.5. Neither accumulator is relied on across
; uba or ubb (fw2 3.11 does not say).
;
; Test builds (bitas -D NAME):
;   DIAG          report how the pictures went in PIC_RUN results 0x1DC and
;                 0x1E0 (layout at diag_report).
;   FAIL_PIC=n    picture n of each sequence (1, 2, ...) fails on purpose in
;                 the macroblock loop (fw3b T5, T7), with code E_FORCED.
;   NO_FLUSH      leave out the flush of every NAL unit (fw3a T5).
;   T4            the test build of fw3b T4: every picture is encoded once for
;                 its length S, then with L = S rounded down to a multiple of
;                 512 and given up as too long (left out when S < 512), then
;                 normally. Its revision is "T4", not "M3".

        .include "regs.inc"
        .include "stream.inc"
        .include "enc.inc"

; FIRMWARE_GET result (fw1 7.1, R7.1). The version and revision are ours.
        .equ    PRODUCT,        0xCC28          ; CODA980, as mainline expects
        .equ    VERSION,        0x0300          ; major 0, minor 3, release 0
        .ifdef  T4
        .equ    REVISION_HI,    0x5434          ; "T4": no normal firmware
        .else
        .equ    REVISION_HI,    0x4D33          ; "M3"
        .endif
        .ifdef  DIAG
        .equ    REVISION_LO,    0xD009          ; rev 9, DIAG
        .else
        .equ    REVISION_LO,    0x0009          ; rev 9
        .endif

        .equ    NO_COMMAND,     -1              ; the sentinel of M1

; Bounds of the waits, in rounds. A round of a step wait is 4 instructions, a
; round of the flush wait about 25.
        .equ    WAIT_STEP,      0xFFFF
        .equ    WAIT_FLUSH,     0x8000
        .equ    WAIT_SHAKE,     0x100
        .equ    WAIT_EQUAL,     0x400           ; rounds an unchanged count must last (nal_wait)
        .equ    STABLE,         8               ; rounds a new count must last
        .equ    WAIT_EMPTY,     0xFFFF          ; rounds of emptying the unit (R5.11)
        .equ    NUDGE,          0x1000          ;   and rounds with no event before it is
                                                ;   continued all the same
        .equ    QP_MAX,         51
        .equ    QP_FLOOR,       2               ; fw1 R7.23: not below, unless the host asks
        .equ    D_MAX,          12              ; fw1 R7.22: D rises by 2 to this, falls by 1
        .equ    E_MAX,          12              ; fw1 R7.26: E rises and falls by E_MOVE,
        .equ    E_MOVE,         2               ;   from 0 to E_MAX,
        .equ    E_BITS,         6               ;   at bits used <= this x MB count or above,
        .equ    E_FLOOR,        28              ;   and takes no picture below this (R7.28)
        .equ    G_MOVE,         12              ; fw1 R7.30: G is 0, 12 or 24
        .equ    G_MAX,          24
        .equ    G_TIMES,        4               ;   bits above target << this: up (16 x)
        .equ    QP_STEP,        12              ; a repeat is at a QP this much higher (R5.9), so
                                                ;   QP_MAX is reached in at most five repeats
        .equ    FIT_MARGIN,     1024            ; bytes of L kept for what sr:0x04D leaves out
        .equ    MAX_FINAL,      16              ; controller steps after the loop (fw3b R5.5 saw 2)

; Why a picture failed: DIAG reports it.
        .equ    E_STATE,        0x01            ; no SEQ_INIT state, or not H.264
        .equ    E_PPS,          0x02            ; no PPS in this sequence
        .equ    E_FRAMES,       0x03            ; no reconstruction frames, or no temp buffer
        .equ    E_SOURCE,       0x04            ; source entry, stride, format or address
        .equ    E_OUTPUT,       0x05            ; output buffer address or size
        .equ    E_GDI,          0x10            ; GDI_STATUS (fw3b R2.1)
        .equ    E_START,        0x11            ; io:0x4E4 bit 1 (R4.1)
        .equ    E_LEAD,         0x12            ; io:0x444 in steps 0-4 (R4.5)
        .equ    E_EXTRA,        0x13            ; sr:0x1DF of the extra entropy step (R4.5)
        .equ    E_CABAC,        0x14            ; sr:0x042 (R5.3)
        .equ    E_STEP,         0x15            ; io:0x444 in the macroblock loop (R5.4)
        .equ    E_ENTROPY,      0x16            ; sr:0x1DF in the macroblock loop (R5.4)
        .equ    E_FLUSH,        0x18            ; no completed flush (fw3a R4.2)
        .equ    E_EQUAL,        0x19            ; the same, with the old count still there and a
                                                ;   longer NAL unit in DRAM (nal_wait)
        .equ    E_LONG,         0x1A            ; it does not fit the output, at QP_MAX (R5.9)
        .equ    E_LAST,         0x1B            ; io:0x444 after the loop (R5.5)
        .equ    E_DONE,         0x1C            ; io:0x460 bit 0 (R5.5)
        .equ    E_EMPTY,        0x1D            ; the unit was not emptied (R5.11)
        .equ    E_STOP,         0x1E            ; nal_wait: the unit stopped at L
        .equ    E_FORCED,       0x1F            ; FAIL_PIC
        .equ    E_HARDWARE,     E_GDI           ; from here on the encoder needs the reset

; Data memory, page 0.
; ST: the instance state, copied to and from the start of the work buffer
; (rounded up to 8 bytes, fw2 5.1) with DMA commands 2 and 3.
        .equ    ST,             0x10
        .equ    ST_MAGIC,       ST + 0          ; MAGIC when written by our SEQ_INIT
        .equ    ST_MAGIC2,      ST + 1
        .equ    ST_PROF,        ST + 2          ; SEQ_INIT 0x18C, bits 31-16 then 15-0
        .equ    ST_W,           ST + 4          ; SEQ_INIT 0x190: width
        .equ    ST_H,           ST + 5          ;                 height
        .equ    ST_FPS,         ST + 6          ; SEQ_INIT 0x194, two words
        .equ    ST_N,           ST + 8          ; pictures of this sequence, two words
        .equ    ST_GOP,         ST + 10         ; SEQ_INIT 0x1A8 bits 15-0: GOP length
        .equ    ST_POS,         ST + 11         ; the next picture's place in its GOP
        .equ    ST_BROKEN,      ST + 12         ; 1 = there is no reference: next is IDR (fw3b R6.4)
        .equ    ST_RECON,       ST + 13         ; the entry last reconstructed into (R3.2)
        .equ    ST_PPS,         ST + 14         ; 1 = a PPS was written in this sequence
        .equ    ST_PPS_ID,      ST + 15         ; its pic_parameter_set_id
        .equ    ST_INIT_IDC,    ST + 16         ; cabac_init_idc, ENCODE_HEADER 0x198
        .equ    ST_FRAME,       ST + 17         ; frame_num of the next picture if it is P
        .equ    ST_IDR,         ST + 18         ; idr_pic_id of the next IDR picture
        .equ    ST_FB,          ST + 19         ; 1 = SET_FRAME_BUF gave usable frames
        .equ    ST_EQUAL,       ST + 20         ; pictures as long as the NAL unit before, to 7
        .equ    ST_FAILS,       ST + 21         ; failed pictures, to 63
        .equ    ST_WHY,         ST + 22         ; code of the last failed picture
        .equ    ST_WHERE,       ST + 23         ;   and the controller steps it had started
        .equ    ST_FRAMES,      ST + 24         ; Y, Cb, Cr of entries 0 and 1, 32 bits each,
                                                ;   high word first
        .equ    ST_STRIDE,      ST + 36         ; their luma stride
        .equ    ST_REPEATS,     ST + 37         ; repeated attempts
        .equ    ST_CONT,        ST + 38         ; continues of the unit, modulo 256 (R5.11)
        .equ    ST_NOPROG,      ST + 39         ;   of them with no event first, to 7
        .equ    ST_D,           ST + 40         ; D of fw1 R7.22, 0 after SEQ_INIT
        .equ    ST_E,           ST + 41         ; E of fw1 R7.26, 0 after SEQ_INIT
        .equ    ST_G,           ST + 42         ; G of fw1 R7.30, 0 after SEQ_INIT
        .equ    ST_LP,          ST + 44         ; the host's lowest QP for P pictures (fw1 7.5.5),
        .equ    ST_LI,          ST + 45         ;   and for I pictures; 0 if not valid
        .equ    ST_LEN,         48              ; DMA of whole 8-byte units
        .equ    MAGIC,          0x4D33
        .equ    MAGIC2,         0xB2CC
; Working words of the NAL writer.
        .equ    B_CNT,          0x40            ; RBSP bits the program wrote
        .equ    T_V,            0x41            ; put_ue's value
        .equ    T_N0,           0x44            ; sr:0x12A before the NAL unit, two words
        .equ    T_HDR,          0x46            ; the NAL header byte
        .equ    T_W,            0x47            ; rounds of the flush wait left
        .equ    T_D,            0x48            ; sr:0x12A as last read, two words
        .equ    T_L,            0x4A            ;          and as read the round before
        .equ    T_ST,           0x4C            ; rounds it has been the same
        .equ    T_MIN,          0x4D            ; the least bytes the NAL unit can have, two words
        .equ    T_MARKED,       0x4F            ; 1 = nal_mark wrote its pattern
        .equ    T_OUT,          0x50            ; a DRAM address, two words
        .equ    T_MA,           0x52            ; address of the pattern, two words
        .equ    T_BITS,         0x54            ; put_bits: the value
        .equ    T_LEFT,         0x55            ;           bits left
        .equ    A_OUT,          0x56            ; start of the NAL unit, two words
        .equ    A_LIM,          0x58            ; bytes it may have (sr:0x12D), two words
        .equ    T_CODE,         0x5A            ; nal_wait's answer when its bound runs out
        .equ    T_B16,          0x5B            ; sr:0x124 bit 16 (continue_unit)
        .equ    T_KEEP,         0x5C            ; $1 across serve
        .equ    T_NUDGE,        0x5D            ; empty_unit: rounds left to a continue
        .equ    FILL,           0x60            ; the filler data NAL unit
        .equ    FILL_LEN,       8               ; words
        .equ    MARK,           0x68            ; the two groups of nal_mark
        .equ    MARK_LEN,       8
        .equ    PATTERN,        0xA55A
; Working words of PIC_RUN.
        .equ    P_QP,           0x70            ; the parameters that results overwrite,
        .equ    P_FORCE,        0x71            ;   read first (fw1 7.5.1)
        .equ    P_SY,           0x72            ; source Y, Cb, Cr, two words each
        .equ    P_SCB,          0x74
        .equ    P_SCR,          0x76
        .equ    P_TYPE,         0x78            ; T of fw3b: 0 = I, 1 = P
        .equ    P_C,            0x79            ; macroblock columns
        .equ    P_R,            0x7A            ;            rows
        .equ    P_N,            0x7B            ; macroblocks
        .equ    P_RECON,        0x7C            ; the entry reconstructed into
        .equ    P_M,            0x7D            ; controller steps started
        .equ    P_CTL,          0x7E            ; io:0x4A0 for the next one
        .equ    P_CODE,         0x7F            ; 0, or why the picture failed
        .equ    P_FN,           0x80            ; frame_num of this picture
        .equ    P_X,            0x81            ; controller steps after the loop
        .equ    P_TRIES,        0x82            ; repeated attempts of this picture
        .equ    P_LINE,         0x84            ; a line buffer address, two words
        .equ    P_LEN,          0x86            ; bytes of output, two words
        .equ    T_FULL,         0x8A            ; T_MIN and the header bytes, two words
        .equ    P_BITS,         0x88            ; sr:0x04D before the macroblock loop, two words
        .equ    P_SLICE,        0x8C            ; the unit holds the slice: 1, flushing: 2
        .equ    P_CONT,         0x8D            ; continues in this attempt
        .equ    P_T4,           0x8E            ; T4: 0 = for S, 1 = at L below S, 2 = normal
        .equ    P_LIM,          0x90            ; T4: L as the host gave it, two words
        .equ    P_HQ,           0x92            ; the host's QP (0x18C)
        .equ    P_LO,           0x93            ; the bounds of 0x1D4 around it (fw1 R7.23)
        .equ    P_HI,           0x94
        .equ    P_TGT,          0x95            ; the host's target bits (0x1C0), two words
; The area of fw3b R3.5, and the value for sr:0x199 that goes with it.
        .equ    ZERO,           0x200
        .equ    ZERO_LEN,       0x200
        .equ    ZERO_ARG,       0x240

        .equ    LINE_SIZE,      0x10000         ; line buffers 64 KiB apart (fw3b R3.3)
        .equ    FRAME_NUM_BITS, 5               ; log2_max_frame_num_minus4 = 1 in the SPS

; ld32, st32: a 32-bit value in two data words, high first, zero-extended.
        .macro  ld32 acc, w
        ldu     \acc, [\w]
        lsl     \acc, 16
        ldl     \acc, [\w + 1]
        .endm
        .macro  st32 acc, w
        sth     \acc, [\w]
        st      \acc, [\w + 1]
        .endm
; ldaddr: $0 = a 32-bit DRAM address with bits 35-32 zero, for sr:0x110 and
; sr:0x12E, which take all 32 bits (fw2 v6 5, fw3a R2.2). The other parameters
; are read with ld.w alone, and nothing depends on whether it copies bit 31
; into bits 35-32 (fw2 3.7 does not say).
        .macro  ldaddr reg
        ld.w    $0, \reg
        call    zext
        .endm

; nbits n: add n to the RBSP bit count. Uses $0.
        .macro  nbits n
        ldu     $0, [B_CNT]
        add.b   $0, \n
        st      $0, [B_CNT]
        .endm
; one, zeros n: append constant bits and count them. Use $0.
        .macro  one
        uba     ONE
        nbits   1
        .endm
        .macro  zeros n
        uba     ZEROS + \n - 1
        nbits   \n
        .endm
; u8: append the low 8 bits of $0 and count them.
        .macro  u8
        uba     U8
        nbits   8
        .endm

; The waits of fw3b. Each is bounded, uses both accumulators and leaves for
; pic_fail with its code when the bound runs out, so they stand at the top
; level of pic_run only, never in a subroutine.
        .macro  fail code
        mv.b    $0, \code
        jump    pic_fail
        .endm
        .macro  wait_step code                  ; io:0x444 reads 0
        mv.h    $1, WAIT_STEP
8:      ld.w    $0, MBC_BUSY
        j.z     $0, 9f
        sub.b   $1, 1
        j.nz    $1, 8b
        fail    \code
9:
        .endm
        .macro  wait_entropy code               ; sr:0x1DF reads other than 0
        mv.h    $1, WAIT_STEP
8:      call    serve                           ; R5.4, R5.11
        mfsr    $0, SR_ENT_DONE
        j.nz    $0, 9f
        sub.b   $1, 1
        j.nz    $1, 8b
        fail    \code
9:
        .endm
; settle: time for a status to follow a start. fw3b R4.4 saw sr:0x1DF follow
; within four instructions.
        .macro  settle
        rep     7
        nop
        .endm

        .vectors reset

; Boot and restart, as in M1 (fw1 3.1, 3.3, R3.1-R3.3, R3.6).
reset:
        mv.b    $0, NO_COMMAND
        st.w    $0, BIT_RUN_COMMAND
        mv.b    $0, 0
        st.w    $0, BIT_BUSY_FLAG

idle:   ld.w    $0, BIT_RUN_COMMAND
        lsl     $0, 4                           ; a signed 32-bit value (lsr copies bit 35)
        lsr     $0, 4
        mv.w    $1, $0
        add.b   $1, 1                           ; -1 + 1 = 0: no command yet
        j.z     $1, idle

        mv.w    $1, $0
        sub.b   $1, FIRMWARE_GET
        j.z     $1, firmware_get
        mv.w    $1, $0
        sub.b   $1, SEQ_INIT
        j.z     $1, seq_init
        mv.w    $1, $0
        sub.b   $1, SET_FRAME_BUF
        j.z     $1, set_frame_buf
        mv.w    $1, $0
        sub.b   $1, SEQ_END
        jump.z  $1, seq_end
        mv.w    $1, $0
        sub.b   $1, ENCODE_HEADER
        jump.z  $1, encode_header
        mv.w    $1, $0
        sub.b   $1, PIC_RUN
        jump.z  $1, pic_run
        mv.w    $1, $0
        sub.b   $1, RC_CHANGE_PARAMETER
        j.z     $1, rc_change
        mv.b    $1, 0                           ; unknown command: no result, no reason
        jump    done

firmware_get:
        mv.h    $0, PRODUCT
        lsl     $0, 16
        or.h    $0, VERSION
        st.w    $0, CMD_R0
        mv.h    $0, REVISION_HI
        lsl     $0, 16
        or.h    $0, REVISION_LO
        st.w    $0, CMD_R1
        mv.b    $1, 0
        jump    done

; SEQ_INIT (fw1 7.2, R7.2): success for H.264 encode with settings M3 can
; encode, after the state is in the work buffer (R5.2). Other settings fail
; here, where the driver can still refuse the encoder (7.5.1, R7.20), and
; leave no valid state.
seq_init:
        call    is_avc
        j.z     $0, 2f
        call    load_hdr                        ; take_state and check_state are in it
        call    take_state
        call    check_state
        j.nz    $0, 1f
        st      $0, [ST_MAGIC]
1:      call    save_state
        ldu     $0, [ST_MAGIC]
        bool    $0
2:      st.w    $0, CMD_R0
        mv.b    $1, 1 << SEQ_INIT
        jump    done

; SET_FRAME_BUF (fw1 6.2, 7.3): the frame table into the state. Two frames are
; needed (R7.4); more are ignored. Success only if they can be used.
set_frame_buf:
        call    is_avc
        j.z     $0, 3f
        call    load_state
        j.z     $0, 3f
        call    take_frames
        st      $0, [ST_FB]
        call    save_state
        ldu     $0, [ST_FB]
3:      st.w    $0, CMD_R0
        mv.b    $1, 1 << SET_FRAME_BUF
        jump    done

seq_end:
        mv.b    $1, 1 << SEQ_END
        jump    done

rc_change:
        mv.b    $0, 0
        st.w    $0, CMD_R0
        mv.b    $1, 0
        jump    done

; --- PIC_RUN -----------------------------------------------------------------

; PIC_RUN (fw1 7.5, fw3b). Everything from here to pic_done is at the top
; level: a wait that runs out may jump to pic_fail from any place in it.
pic_run:
        ld.w    $0, CMD_P3                      ; 0x18C bits 5-0: the picture QP
        and.b   $0, 0x3F
        min.b   $0, QP_MAX                      ; fw4 R4.4
        st      $0, [P_QP]
        st      $0, [P_HQ]
        ld.w    $0, CMD_R0                      ; 0x1C0: the target bits (fw1 7.5.2)
        st32    $0, P_TGT
        ld.w    $0, PIC_RUN_QP_BOUNDS           ; 0x1D4 bits 31-26: how far below the QP
        lsr     $0, 26                          ;   the firmware may go (fw1 R7.23), 0-63:
        and.b   $0, 0x3F                        ;   ld.w may extend bit 31 (rev 5 on the Cube)
        ldu     $1, [P_HQ]
        sub.w   $1, $0
        max.b   $1, 0
        st      $1, [P_LO]
        ld.w    $0, PIC_RUN_QP_BOUNDS           ;   bits 25-20: how far above it
        lsr     $0, 20
        and.b   $0, 0x3F
        ldu     $1, [P_HQ]
        add.w   $1, $0
        min.b   $1, QP_MAX
        st      $1, [P_HI]
        ld.w    $0, CMD_P5                      ; 0x194 bit 1: force an I picture
        and.b   $0, 2
        st      $0, [P_FORCE]
        ld.w    $0, CMD_P10                     ; 0x1A8, 0x1AC, 0x1B0: the source
        st32    $0, P_SY
        ld.w    $0, CMD_P11
        st32    $0, P_SCB
        ld.w    $0, CMD_P12
        st32    $0, P_SCR
        mv.b    $0, 0
        st      $0, [P_CODE]
        st      $0, [P_M]
        st      $0, [P_X]
        st      $0, [P_TRIES]
        st      $0, [P_RECON]
        st      $0, [P_SLICE]
        .ifdef  T4
        st      $0, [P_T4]
        .endif
        mv.h    $0, 120                         ; without state: the macroblocks of 1920x1080
        st      $0, [P_C]
        mv.h    $0, 68
        st      $0, [P_R]
        call    is_avc
        j.z     $0, 1f
        call    load_state
        j.nz    $0, 2f
1:      call    new_state                       ; for the results only
        mv.b    $0, E_STATE
        jump    pic_refuse
2:      ld32    $0, ST_N                        ; frame number: 1, 2, 3 ... per sequence
        add.b   $0, 1
        st32    $0, ST_N
        mv.b    $0, 0                           ; IDR at each GOP start, when forced (fw4 R4.2),
        st      $0, [P_TYPE]                    ;   and after a failed picture (fw3b R6.4)
        ldu     $0, [ST_POS]
        j.z     $0, 3f
        ldu     $0, [P_FORCE]
        j.nz    $0, 3f
        ldu     $0, [ST_BROKEN]
        j.nz    $0, 3f
        mv.b    $0, 1
        st      $0, [P_TYPE]
3:      ldu     $0, [ST_POS]
        add.b   $0, 1
        st      $0, [ST_POS]
        ldu     $1, [ST_GOP]
        sub.w   $0, $1
        j.nz    $0, 4f
        st      $0, [ST_POS]
4:      mv.b    $0, 1                           ; until the picture is complete there is no
        st      $0, [ST_BROKEN]                 ;   reference for the next one
        call    save_state
        ldu     $0, [ST_LI]                     ; L: the host's lowest QP for the picture's
        ldu     $1, [P_TYPE]                    ;   type (fw1 7.5.5)
        j.z     $1, 1f
        ldu     $0, [ST_LP]
1:      st      $0, [T_BITS]
        max.b   $0, E_FLOOR                     ; the QP of R7.26: the host's less E, not
        ldu     $1, [P_HQ]                      ;   below max(28, L) unless the host's QP
        min.w   $0, $1                          ;   is, for I and P pictures (fw1 7.5.3,
        cmp     $1, [ST_E]                      ;   R7.34)
        max.w   $0, $1
        ldu     $1, [P_TYPE]
        j.z     $1, 6f
        st      $0, [P_QP]
        ldu     $0, [T_BITS]                    ; a P picture: the lower of that and the
        max.b   $0, QP_FLOOR                    ;   host's QP less D, not below max(2, L)
        ldu     $1, [P_HQ]                      ;   unless the host's QP is (R7.22, R7.23,
        min.w   $0, $1                          ;   R7.27, R7.34)
        cmp     $1, [ST_D]
        max.w   $0, $1
        ldu     $1, [P_QP]
        min.w   $0, $1
6:      ldu     $1, [P_LO]                      ; either: not below the lower bound of
        max.w   $0, $1                          ;   0x1D4 (R7.23, R7.28)
        st      $0, [P_QP]
        ldu     $1, [ST_G]                      ; while G is above 0: the host's QP plus G,
        j.z     $1, 5f                          ;   I and P, at most the upper bound of
        ldu     $0, [P_HQ]                      ;   0x1D4 and 51 (fw1 R7.30, R7.31)
        add.w   $0, $1
        ldu     $1, [P_HI]
        j       8f
5:      ldu     $0, [P_QP]                      ; guard: never above the host's QP, and so
        ldu     $1, [P_HQ]                      ;   never above 51, before a repeat
8:      min.w   $0, $1
        min.b   $0, QP_MAX
        max.b   $0, 0
        st      $0, [P_QP]
        ldu     $0, [ST_W]
        add.b   $0, 15
        lsr     $0, 4
        st      $0, [P_C]
        ldu     $0, [ST_H]
        add.b   $0, 15
        lsr     $0, 4
        st      $0, [P_R]
        ldx     [P_C]
        mul     [P_R]
        mfp     $0
        st      $0, [P_N]
        mv.b    $0, 1                           ; the other entry (fw3b R3.2)
        ldu     $1, [ST_RECON]
        sub.w   $0, $1
        st      $0, [P_RECON]
        call    pic_check
        jump.nz $0, pic_refuse

; One attempt at the picture, at P_QP. P_M and P_X are 0.
pic_attempt:
        call    stream_restart                  ; first, as fw3b R3.6 tried it
        call    nal_mark
        mv.b    $0, 0                           ; fw3b R3.5
        mvar    ar0, ZERO
        rep     ZERO_LEN - 1
        st      $0, [ar0]+1

; The frame table, fw3b R2.1 and R2.2.
        mv.b    $0, 1
        st.w    $0, GDI_CONTROL
        st.w    $0, GDI_PIC_INIT_HOST
        mv.h    $1, WAIT_STEP
1:      ld.w    $0, GDI_STATUS
        j.nz    $0, 2f
        sub.b   $1, 1
        j.nz    $1, 1b
        fail    E_GDI
2:
; frame_entry i, y, cb, cr: entry i, its control word in T_BITS and T_BITS + 1,
; its size in $1.
        .macro  frame_entry i, y, cb, cr
        ld32    $0, T_BITS
        st.w    $0, io:(0x1400 + 0x20 * \i)
        st.w    $1, io:(0x1404 + 0x20 * \i)
        ld32    $0, \y
        st.w    $0, io:(0x1408 + 0x20 * \i)
        ld32    $0, \cb
        st.w    $0, io:(0x140C + 0x20 * \i)
        ld32    $0, \cr
        st.w    $0, io:(0x1410 + 0x20 * \i)
        mv.b    $0, 0
        st.w    $0, io:(0x1414 + 0x20 * \i)
        st.w    $0, io:(0x1418 + 0x20 * \i)
        st.w    $0, io:(0x141C + 0x20 * \i)
        .endm
        call    pic_size
        mv.w    $1, $0
        mv.b    $0, 1                           ; linear, 4:2:0, chroma interleaved: bit 16
        st      $0, [T_BITS]
        ldu     $0, [ST_STRIDE]
        st      $0, [T_BITS + 1]
        frame_entry 0, ST_FRAMES, ST_FRAMES + 2, ST_FRAMES + 4
        frame_entry 1, ST_FRAMES + 6, ST_FRAMES + 8, ST_FRAMES + 10
        ld.w    $0, CMD_P1                      ; 0x184: the source's stride
        st      $0, [T_BITS + 1]
        ld.w    $0, CMD_P0                      ; 0x180: 2, 3 or 4 (pic_check)
        sub.b   $0, 3
        j.z     $0, 3f
        j.gt    $0, 4f
        frame_entry 2, P_SY, P_SCB, P_SCR
        j       5f
3:      frame_entry 3, P_SY, P_SCB, P_SCR
        j       5f
4:      frame_entry 4, P_SY, P_SCB, P_SCR
5:      mv.b    $0, 0
        st.w    $0, GDI_CONTROL

; The setup of fw3b section 3, all of it for every picture (R6.3).
        call    pic_size
        st.w    $0, ENC_SIZE_A
        st.w    $0, ENC_SIZE_B
        st.w    $0, ENC_SIZE_C
        ld.w    $0, CMD_P4                      ; 0x190
        st.w    $0, ENC_SRC_FORMAT
        ld.w    $0, CMD_P0
        st.w    $0, ENC_SRC_ENTRY
        ldu     $0, [P_TYPE]
        lsl     $0, 3
        st.w    $0, ENC_TYPE_A
        mv.h    $0, 0x168
        ldu     $1, [P_TYPE]
        j.z     $1, 1f
        mv.h    $0, 0x16F
1:      st.w    $0, ENC_TYPE_B
        ldu     $0, [P_RECON]
        st.w    $0, ENC_RECON_ENTRY
        ldu     $0, [ST_RECON]                  ; used by P pictures only
        st.w    $0, ENC_REF_ENTRY
        mv.b    $1, 1                           ; the same for chroma, for I pictures too (R3.7)
        st.w    $1, ENC_CREF_GATE
        st.w    $0, ENC_CREF_ENTRY
        mv.b    $1, 0
        st.w    $1, ENC_CREF_GATE
        ldu     $0, [P_C]
        sub.b   $0, 1
        lsl     $0, 4
        mtsr    SR_ENC_COLS_A, $0
        mtsri   SR_ENC_K1, 8                    ; K1-K7
        mv.b    $0, 8
        st.w    $0, ENC_K2
        mv.b    $0, 4
        st.w    $0, ENC_K3
        mv.h    $0, 0x104
        st.w    $0, ENC_K4
        mv.h    $0, 0x55
        st.w    $0, ENC_K5
        mtsri   SR_ENC_K6, 0x100
        mv.b    $0, 1
        st.w    $0, ENC_K7
        ldaddr  BIT_TEMP_BUF_ADDR       ; R3.3
        mtsr    SR_ENC_LINE_A, $0
        mv.b    $1, 1
        lsl     $1, 16                          ; LINE_SIZE
        add.w   $0, $1
        st.w    $0, ENC_LINE_B
        add.w   $0, $1
        st.w    $0, ENC_LINE_C
        add.w   $0, $1
        st.w    $0, ENC_LINE_D
        mtsri   SR_ENC_ZERO, ZERO_ARG

; Start (fw3b R4.1), the QP (R4.3), the lead of five controller steps and the
; extra entropy step (R4.5).
        mv.b    $0, 1
        st.w    $0, ENC_START
        mv.h    $1, WAIT_STEP
1:      ld.w    $0, ENC_START
        and.b   $0, 2
        j.nz    $0, 2f
        sub.b   $1, 1
        j.nz    $1, 1b
        fail    E_START
2:      ldu     $0, [P_C]                       ; only here: R4.6
        sub.b   $0, 1
        mtsr    SR_ENC_COLS_B, $0
        call    chroma_qp
        lsl     $0, 6
        ldu     $1, [P_QP]
        or.w    $0, $1
        st.w    $0, MBC_QP
        call    next_ctl
3:      ldu     $0, [P_CTL]
        st.w    $0, MBC_CTL
        wait_step E_LEAD
        mv.b    $0, 1
        st.w    $0, MBC_START
        call    count_step
        ldu     $0, [P_M]
        sub.b   $0, 5
        j.lt    $0, 3b
        mtsri   SR_ENT_START, 1
        settle
        wait_entropy E_EXTRA

; The stream unit and the slice header (fw3b R5.1, R5.2, fw4 4), then the
; CABAC engine (R5.3).
        call    nal_setup
        mv.h    $0, 0x65                        ; IDR: nal_ref_idc 3, nal_unit_type 5
        ldu     $1, [P_TYPE]
        j.z     $1, 1f
        mv.h    $0, 0x41                        ; P: nal_ref_idc 2, nal_unit_type 1 (fw4 R4.2)
1:      call    nal_start
        mv.b    $0, 1
        st      $0, [P_SLICE]
        call    slice_header
        ldu     $0, [P_QP]                      ; only here: R5.8
        lsl     $0, 2
        ldu     $1, [P_TYPE]
        or.w    $0, $1
        mtsr    SR_ENC_QP, $0
        ldu     $0, [P_TYPE]
        j.z     $0, 2f
        ldu     $0, [ST_INIT_IDC]
        add.b   $0, 1
        lsl     $0, 6
2:      ldu     $1, [P_QP]
        or.w    $0, $1
        mtsr    SR_CABAC_ARG, $0
        mtsri   SR_CABAC_START, 2
        settle
        mv.h    $1, WAIT_STEP
3:      mfsr    $0, SR_CABAC_BUSY
        j.z     $0, 4f
        sub.b   $1, 1
        j.nz    $1, 3b
        fail    E_CABAC
4:      mfsr    $0, SR_SLICE_BITS
        st32    $0, P_BITS

; The macroblock loop (fw3b R5.4): controller step i + 5, then the entropy
; step of macroblock i and its end. The value for the next controller step is
; worked out while the entropy step runs, which also leaves sr:0x1DF the time
; of R4.4.
mb_loop:
        ldu     $0, [P_CTL]
        st.w    $0, MBC_CTL
        wait_step E_STEP
        mv.b    $0, 1
        st.w    $0, MBC_START
        mtsri   SR_ENT_START, 1
        call    count_step
        wait_entropy E_ENTROPY
        .ifdef  FAIL_PIC
        ldu     $0, [P_M]
        sub.b   $0, 20
        j.nz    $0, 1f
        ld32    $0, ST_N
        sub.h   $0, FAIL_PIC
        j.nz    $0, 1f
        fail    E_FORCED
1:
        .endif
        ldu     $0, [P_M]                       ; i = P_M - 6; the last is P_N - 1
        ldu     $1, [P_N]
        sub.w   $0, $1
        sub.b   $0, 5
        j.lt    $0, mb_loop

; The rise of sr:0x04D / 8 is about the bytes of slice data (R5.9). The count
; is taken as 32 bits that wrap.
        settle
        mfsr    $0, SR_SLICE_BITS
        ld32    $1, P_BITS
        sub.w   $0, $1
        call    zext
        lsr     $0, 3
        st32    $0, T_MIN                       ; for nal_wait (R5.10)

; The end of the slice (R5.6): the hardware wrote the stop bit; zero bits up to
; a byte boundary, from one reading, which does not follow the bits added here.
        mfsr    $0, SR_BIT_POS
        and.b   $0, 7
        j.z     $0, 2f
        mv.b    $1, 8
        sub.w   $1, $0
        st      $1, [T_LEFT]
1:      uba     ZEROS
        ldu     $0, [T_LEFT]
        sub.b   $0, 1
        st      $0, [T_LEFT]
        j.nz    $0, 1b

; Does it fit? Not if the unit was continued, whatever sr:0x04D says, nor if
; the slice data come near L (R5.9). T4 gives its second attempt up here.
2:      ldu     $0, [P_CONT]
        j.nz    $0, too_long
        .ifdef  T4
        ldu     $0, [P_T4]
        sub.b   $0, 1
        j.z     $0, too_long
        .endif
        ld32    $0, T_MIN
        add.h   $0, FIT_MARGIN
        ld32    $1, A_LIM
        sub.w   $0, $1
        j.gt    $0, too_long
        mv.b    $0, 2
        st      $0, [P_SLICE]
        call    nal_wait
        j.z     $0, 1f
        sub.b   $0, E_STOP
        j.z     $0, too_long                    ; it stopped at L in the end
        jump    pic_fail_code
1:      ld32    $0, T_D
        st32    $0, P_LEN
        ld32    $1, A_LIM
        sub.w   $0, $1
        j.ge    $0, too_long
        .ifdef  T4
        ldu     $0, [P_T4]                      ; the first attempt gave S
        j.nz    $0, 3f
        ld32    $0, A_LIM
        st32    $0, P_LIM
        ld32    $0, P_LEN
        lsr     $0, 9
        lsl     $0, 9
        mv.b    $1, 2
        j.z     $0, 1f                          ; S < 512: straight to the third
        st32    $0, A_LIM
        mv.b    $1, 1
1:      st      $1, [P_T4]
        j       redo
        .endif
        j       3f

; too_long: the picture does not fit. The unit is emptied first (R5.11), then
; the reset, and again from R3.6 on at a higher QP (R5.9). P_QP rises each
; time, so this ends; at QP_MAX, or at the upper bound of 0x1D4 (fw1 R7.3), the
; picture has failed (R6.4).
too_long:
        call    empty_unit
        jump.nz $0, pic_fail
        .ifdef  T4
        ldu     $0, [P_T4]                      ; given up on purpose: the third
        sub.b   $0, 1                           ;   attempt at the same QP and L
        j.nz    $0, 1f
        ld32    $0, P_LIM
        st32    $0, A_LIM
        mv.b    $0, 2
        st      $0, [P_T4]
        j       redo
1:
        .endif
        ldu     $0, [P_QP]
        ldu     $1, [P_HI]
        sub.w   $0, $1
        j.lt    $0, 1f
        fail    E_LONG
1:      ldu     $0, [P_QP]
        add.b   $0, QP_STEP
        min.w   $0, $1
        min.b   $0, QP_MAX                      ; guard: never above 51
        st      $0, [P_QP]
        ldu     $0, [P_TRIES]                   ; also for D and E (fw1 R7.25, R7.29)
        add.b   $0, 1
        st      $0, [P_TRIES]
        .ifdef  DIAG
        ldu     $0, [ST_REPEATS]
        add.b   $0, 1
        st      $0, [ST_REPEATS]
        .endif
redo:   call    enc_reset
        mv.b    $0, 0
        st      $0, [P_M]                       ; P_X is still 0
        jump    pic_attempt

; The controller steps that finish the reconstruction (R5.5).
3:      wait_step E_LAST
        ldu     $0, [P_X]
        j.z     $0, 5f
        ld.w    $0, ENC_DONE                    ; after a step only
        and.b   $0, 1
        j.nz    $0, 4f
        ldu     $0, [P_X]
        sub.b   $0, MAX_FINAL
        j.lt    $0, 5f
        fail    E_DONE
5:      mv.b    $0, 1
        st.w    $0, MBC_START
        ldu     $0, [P_X]
        add.b   $0, 1
        st      $0, [P_X]
        settle
        j       3b

4:      mv.b    $0, 0
        st      $0, [ST_BROKEN]
        ldu     $0, [P_FN]                      ; the next frame_num, if it is a P picture
        add.b   $0, 1
        and.b   $0, (1 << FRAME_NUM_BITS) - 1
        st      $0, [ST_FRAME]
        ldu     $0, [P_TYPE]                    ; idr_pic_id: one up per IDR picture written,
        j.nz    $0, 5f                          ;   modulo 65536 (fw4 R4.3)
        ldu     $0, [ST_IDR]
        add.b   $0, 1
        st      $0, [ST_IDR]
5:      call    rate_update                     ; G, D and E (fw1 7.5.2 to 7.5.4)
        ldu     $0, [P_RECON]
        st      $0, [ST_RECON]
        call    save_state
        ldaddr  CMD_P6
        ld32    $1, P_LEN
        add.w   $0, $1
        st.w    $0, BIT_WR_PTR                  ; fw1 R4.9
        j       pic_done

; pic_fail: a wait ran out; $0 is the code. pic_refuse: the picture was not
; started, so there is nothing to reset.
pic_fail_code:
        add.b   $0, E_STOP
pic_fail:
        st      $0, [P_CODE]
        call    empty_unit                      ; R5.11: before anything else
        call    enc_reset
        ldu     $0, [P_CODE]
pic_refuse:
        st      $0, [P_CODE]
        st      $0, [ST_WHY]
        ldu     $0, [P_M]
        st      $0, [ST_WHERE]
        ldu     $0, [ST_FAILS]
        add.b   $0, 1
        st      $0, [ST_FAILS]
        lsr     $0, 6
        j.z     $0, 1f
        mv.b    $0, 63                          ; at most
        st      $0, [ST_FAILS]
1:      mv.b    $0, 1                           ; reported as P: it is no IDR picture, and
        st      $0, [P_TYPE]                    ;   fw1 R7.21 is about I pictures
        call    g_up                            ; G up, D and E 0 (fw1 R7.29, R7.32)
        ldu     $0, [ST_MAGIC]
        j.z     $0, 2f
        call    save_state
2:      ldaddr  CMD_P6                  ; fw1 R7.18: every completion has output
        call    filler
        st.w    $0, BIT_WR_PTR
        mv.b    $0, 0
        st      $0, [P_LEN]
        mv.b    $0, 2 * FILL_LEN
        st      $0, [P_LEN + 1]

; The results (fw1 7.5, R7.9, R7.16-R7.21). fw3b gives no source for the
; variance, the cycles and the intra and skipped counts: those are M2's
; placeholders, inside the ranges fw1 observed.
pic_done:
        ld32    $0, ST_N
        st.w    $0, CMD_R0
        ldu     $0, [P_TYPE]
        st.w    $0, CMD_R1                      ; 0x1C4 picture type (R7.17)
        ldu     $0, [P_RECON]
        st.w    $0, PIC_RUN_FRAME               ; 0x1C8 (R7.16, fw3b R3.2)
        mv.b    $0, 0
        st.w    $0, PIC_RUN_WRAPPED
        mv.b    $0, 1
        st.w    $0, PIC_RUN_SLICES
        ldu     $0, [P_QP]
        lsl     $0, 1
        st.w    $0, CMD_P2                      ; 0x188 bits 6-1: average QP
        ld32    $0, P_LEN
        lsl     $0, 3
        st.w    $0, CMD_P3                      ; 0x18C bits used
        ldx     [P_C]
        mul     [P_R]
        mfp     $0
        st      $0, [P_N]                       ; macroblocks
        ldx     [P_N]
        mul.h   43                              ; 0x1A8 variance sum: 43/4 = 10.75 per MB (R7.21;
        mfp     $0                              ;   observed 10.5 to 10.9)
        lsr     $0, 2
        st.w    $0, CMD_P10
        mul.h   560                             ; 0x14C cycles: 560 per MB (observed 539 to 588)
        mfp     $0
        st.w    $0, BIT_FRAME_CYCLE
        mul     [P_QP]                          ; 0x1E4: MBs * QP
        mfp     $0
        st.w    $0, PIC_RUN_QP_SUM
        .ifdef  DIAG
        call    diag_report
        .else
        ldu     $0, [P_N]                       ; intra MBs: all of an I picture, else none
        ldu     $1, [P_TYPE]
        j.z     $1, 7f
        mv.b    $0, 0
7:      st.w    $0, PIC_RUN_INTRA
        mv.b    $0, 0
        st.w    $0, PIC_RUN_SKIPPED
        .endif
        ldu     $0, [P_CODE]                    ; 0x1D8 bit 0. The host does not look at it
        lnot    $0                              ;   (fw1 7.5.1)
        st.w    $0, PIC_RUN_SUCCESS
        mv.b    $1, 1 << PIC_RUN
        jump    done

        .ifdef  DIAG
; diag_report: PIC_RUN results of a DIAG build. The counts are per sequence.
; 0x1DC  31-29  repeated attempts of this picture (fw3b R5.9)
;        28-24  this picture: 0 = complete, else why it failed (E_...)
;        23-16  why the last failed picture failed, 0 = none
;        15-12  D after this picture (fw1 R7.22)
;        11-8   E after this picture (fw1 R7.26; 0 in rev 8, for room)
;        7-0    if one failed: the controller steps it had started;
;               if none: this picture's bytes less the rise of sr:0x04D / 8;
;               0 to 255
; 0x1E0  31-20  repeated attempts, modulo 4096
;        19-14  failed pictures, at most 63
;        13-6   continues of the stream unit at L (R5.11), modulo 256
;        5-3    of them after NUDGE rounds with no event, at most 7
;        2-0    NAL units accepted at the same length as the one before (Q27), at most 7
diag_report:
        ldu     $0, [ST_WHERE]
        ldu     $1, [ST_WHY]
        j.nz    $1, 1f
        ld32    $0, P_LEN
        ld32    $1, T_MIN
        sub.w   $0, $1
1:      max.b   $0, 0
        mv.h    $1, 0xFF
        min.w   $0, $1
        st      $0, [T_BITS]
        ldu     $0, [P_TRIES]
        lsl     $0, 5
        ldl     $0, [P_CODE]
        lsl     $0, 8
        ldl     $0, [ST_WHY]
        lsl     $0, 4
        ldl     $0, [ST_D]
        lsl     $0, 4
        ldl     $0, [ST_E]
        lsl     $0, 8
        ldl     $0, [T_BITS]
        st.w    $0, PIC_RUN_INTRA
        ldu     $0, [ST_REPEATS]                ; bits above the 12 fall off the register
        lsl     $0, 6
        ldl     $0, [ST_FAILS]
        lsl     $0, 8
        ldl     $0, [ST_CONT]
        lsl     $0, 3
        ldl     $0, [ST_NOPROG]
        lsl     $0, 3
        ldl     $0, [ST_EQUAL]
        st.w    $0, PIC_RUN_SKIPPED
        ret
        .endif

; --- ENCODE_HEADER -----------------------------------------------------------

; ENCODE_HEADER (fw1 7.4, R7.6). Everything is checked before the first write
; to the stream unit, so that a NAL unit, once started, is always flushed
; (fw3a R4.3).
encode_header:
        call    is_avc
        j.z     $0, hdr_fail
        ld.w    $0, CMD_P1                      ; output start: fw3a R2.2 asks for a multiple of 8
        and.b   $0, 7
        j.nz    $0, hdr_fail
        ld.w    $0, CMD_P2                      ; output buffer size, KiB
        j.z     $0, hdr_fail
        ld.w    $0, CMD_P0                      ; seq_parameter_set_id 0-31 (H:7.4.2.1.1)
        lsr     $0, 24
        and.h   $0, 0xFF
        sub.b   $0, 32
        j.ge    $0, hdr_fail
        call    load_state
        j.z     $0, hdr_fail
        ldaddr  CMD_P1
        st32    $0, A_OUT
        mv.h    $0, 512                         ; sr:0x12D = 0x00020003, row C5 of fw3a
        st32    $0, A_LIM
        call    load_hdr
        ld.w    $0, CMD_P0                      ; bits 2-0: the type
        and.b   $0, 7
        jump.z  $0, sps
        sub.b   $0, 1
        jump.z  $0, pps
hdr_fail:
        call    hdr_filler
hdr_done:
        mv.b    $1, 1 << ENCODE_HEADER
        jump    done

; load_hdr: the SPS and PPS writers are the overlay hdr, beyond the boot
; download (fw1 R2.3). cmd 0xB copies it from the code buffer to program
; memory, 16 words at a time, and ue1e1 follows every start (fw2 5.2).
load_hdr:
        ldaddr  BIT_CODE_BUF_ADDR
        add.h   $0, fileoff(hdr)
        st32    $0, T_OUT
        mv.h    $1, runaddr(hdr)
1:      ld32    $0, T_OUT
        mtsr    SR_DMA1_EXT, $0
        mtsr    SR_DMA1_INT, $1
        mtsri   SR_DMA1_LEN, 16
        mtsri   SR_DMA1_CMD, 0xB
        ue1e1
        ld32    $0, T_OUT
        add.b   $0, 32
        st32    $0, T_OUT
        add.b   $1, 16
        mv.h    $0, runaddr(hdr) + len(hdr)
        sub.w   $0, $1
        j.nz    $0, 1b
        ret

; Completion, as in M1 (fw1 4.3, R4.5-R4.7).
done:   j.z     $1, 1f
        st.w    $1, BIT_INT_REASON
1:      mv.b    $0, NO_COMMAND
        st.w    $0, BIT_RUN_COMMAND
        mv.b    $0, 0
        st.w    $0, BIT_BUSY_FLAG
        jump.z  $1, idle
        ld.w    $0, BIT_INT_ENABLE
        and.w   $0, $1
        jump.z  $0, idle
        mv.b    $0, 1                           ; the value fw2 5 specifies
        mtsr    SR_HOST_INT, $0
        jump    idle

; --- Subroutines -------------------------------------------------------------

; is_avc: $0 = 1 for H.264 encode (standard 8, auxiliary 0), else 0.
is_avc: ld.w    $0, BIT_RUN_COD_STD
        sub.b   $0, STD_AVC_ENC
        j.nz    $0, 1f
        ld.w    $0, BIT_RUN_AUX_STD
        j.nz    $0, 1f
        mv.b    $0, 1
        ret
1:      mv.b    $0, 0
        ret

; work_addr: $0 = BIT_WORK_BUF_ADDR rounded up to 8 bytes, which DMA channel 1
; needs (fw2 5.1) and which stays inside the 80 KiB buffer (fw1 5.4). Uses $1.
work_addr:
        ldaddr  BIT_WORK_BUF_ADDR
        add.b   $0, 7
        lsr     $0, 3
        lsl     $0, 3
        ret

; dma_wait: until sr:0x114 reads 0 (fw2 5.1). Uses $0.
dma_wait:
1:      mfsr    $0, SR_DMA1_BUSY
        j.nz    $0, 1b
        ret

; --- State -------------------------------------------------------------------

; new_state: ST all 0. Uses $0 and ar0.
new_state:
        mv.b    $0, 0
        mvar    ar0, ST
        rep     ST_LEN - 1
        st      $0, [ar0]+1
        ret

; take_frames: the frame table of fw1 6.2 into ST; $0 = 1 if it is usable.
; Its entries are stored in pairs, swapped, and DMA command 3 reverses each
; group of four words, so they arrive in order with the high word first.
take_frames:
        ld.w    $0, CMD_P0                      ; 0x180: frames
        sub.b   $0, 2
        j.lt    $0, 1f
        ld.w    $0, CMD_P1                      ; 0x184: luma stride, 16 bits (fw3b 2) and at
        j.lt    $0, 1f                          ;   least the width in whole macroblocks
        st      $0, [ST_STRIDE]
        lsr     $0, 16
        j.nz    $0, 1f
        ldu     $0, [ST_W]
        add.b   $0, 15
        lsr     $0, 4
        lsl     $0, 4
        ldu     $1, [ST_STRIDE]
        sub.w   $1, $0
        j.lt    $1, 1f
        ldaddr  BIT_PARA_BUF_ADDR
        mv.w    $1, $0
        and.b   $1, 7
        j.nz    $1, 1f
        mtsr    SR_DMA1_EXT, $0
        mtsri   SR_DMA1_INT, ST_FRAMES
        mtsri   SR_DMA1_LEN, 12
        mtsri   SR_DMA1_CMD, 3                  ; external memory to data memory
        call    dma_wait
        ld32    $0, ST_FRAMES                   ; an address of 0 was never set (fw3b R2.3)
        j.z     $0, 1f
        ld32    $0, ST_FRAMES + 2
        j.z     $0, 1f
        ld32    $0, ST_FRAMES + 6
        j.z     $0, 1f
        ld32    $0, ST_FRAMES + 8
        j.z     $0, 1f
        mv.b    $0, 1
        ret
1:      mv.b    $0, 0
        ret

; zext: clear bits 35-32 of $0.
zext:   st32    $0, T_OUT
        ld32    $0, T_OUT
        ret

; save_state: ST to the work buffer. Uses $0 and $1.
save_state:
        call    work_addr
        mtsr    SR_DMA1_EXT, $0
        mtsri   SR_DMA1_INT, ST
        mtsri   SR_DMA1_LEN, ST_LEN
        mtsri   SR_DMA1_CMD, 2                  ; data memory to external memory
        jump    dma_wait

; load_state: ST from the work buffer; $0 = 1 if our SEQ_INIT wrote it.
load_state:
        call    work_addr
        mtsr    SR_DMA1_EXT, $0
        mtsri   SR_DMA1_INT, ST
        mtsri   SR_DMA1_LEN, ST_LEN
        mtsri   SR_DMA1_CMD, 3                  ; external memory to data memory
        call    dma_wait
        ldu     $0, [ST_MAGIC]
        sub.h   $0, MAGIC
        j.nz    $0, 1f
        ldu     $0, [ST_MAGIC2]
        sub.h   $0, MAGIC2
        j.nz    $0, 1f
        mv.b    $0, 1
        ret
1:      mv.b    $0, 0
        ret

; --- Pictures ----------------------------------------------------------------

; pic_check: $0 = 0 if the picture can start, else why not. Also sets A_OUT
; and A_LIM. Nothing may start with an address missing (fw3b R2.3, R3.3).
pic_check:
        ldu     $0, [ST_PPS]
        j.nz    $0, 1f
        mv.b    $0, E_PPS
        ret
1:      ldu     $0, [ST_FB]
        j.z     $0, 2f
        ld.w    $0, BIT_TEMP_BUF_ADDR
        j.nz    $0, 3f
2:      mv.b    $0, E_FRAMES
        ret
3:      ld.w    $0, CMD_P0                      ; source entry: fw3b R2.2 saw 2, 3 and 4
        sub.b   $0, 2
        j.lt    $0, 4f
        sub.b   $0, 2
        j.gt    $0, 4f
        ld.w    $0, CMD_P1                      ; source stride: 16 bits, at least the width
        ldu     $1, [ST_W]
        sub.w   $0, $1
        j.lt    $0, 4f
        ld.w    $0, CMD_P1
        lsr     $0, 16
        j.nz    $0, 4f
        ld.w    $0, CMD_P4                      ; source format: no rotation or mirror
        and.b   $0, 7
        j.nz    $0, 4f
        ld32    $0, P_SY
        j.z     $0, 4f
        ld32    $0, P_SCB
        j.nz    $0, 5f
4:      mv.b    $0, E_SOURCE
        ret
5:      ldaddr  CMD_P6                  ; output start: a multiple of 8 (fw3a R2.2)
        st32    $0, A_OUT
        j.z     $0, 6f
        and.b   $0, 7
        j.nz    $0, 6f
        ld.w    $0, CMD_P7                      ; output size in KiB, at least 1. L of fw3b R5.1
        j.le    $0, 6f                          ;   is all of it, up to the 24 bits of the field
        sub.h   $0, 0x3FFF
        j.le    $0, 7f
        mv.b    $0, 0
7:      add.h   $0, 0x3FFF
        lsl     $0, 10
        st32    $0, A_LIM
        mv.b    $0, 0
        ret
6:      mv.b    $0, E_OUTPUT
        ret

; enc_reset: the reset of fw3b R6.1, made also when the bus does not get idle
; (R6.2), then stream_restart, so that no later flush, a header's either, has
; to follow a picture that did not fit without it. Uses $0 and $1.
; stream_restart: R3.6. Uses $0.
enc_reset:
        mv.b    $0, 0x11
        st.w    $0, GDI_BUS_CTRL
        mv.h    $1, WAIT_STEP
1:      ld.w    $0, GDI_BUS_STATUS
        sub.b   $0, 0x77
        j.z     $0, 2f
        sub.b   $1, 1
        j.nz    $1, 1b
2:      mv.h    $0, 0x1E0
        st.w    $0, BIT_SW_RESET
        mv.b    $0, 0
        st.w    $0, BIT_SW_RESET
        mv.h    $1, WAIT_STEP
3:      ld.w    $0, BIT_SW_RESET_STATUS
        j.z     $0, 4f
        sub.b   $1, 1
        j.nz    $1, 3b
4:      mv.b    $0, 0
        st.w    $0, GDI_BUS_CTRL
stream_restart:
        mtsri   SR_RESTART, 3
        nop
        mtsri   SR_RESTART, 0
        mv.b    $0, 0x17
        lsl     $0, 16
        mtsr    SR_RESTART_ARG, $0
        mv.h    $0, 0x5000                      ; the event bits 30 and 28
        lsl     $0, 16
        mtsr    SR_STREAM_STAT, $0
        mv.b    $0, 0
        st      $0, [P_CONT]
        st      $0, [P_SLICE]
        ret

; serve: continue the unit if it stopped at L (R5.4, R5.11). Keeps $1.
serve:
        st      $1, [T_KEEP]
        mfsr    $0, SR_STREAM_STAT
        lsr     $0, 28
        and.b   $0, 1
        j.z     $0, 1f
        call    continue_unit
1:      ldu     $1, [T_KEEP]
        ret

; continue_unit: fw3b R5.11. Bit 16 first, the same address and length again,
; the acknowledge, and sr:0x125 last, with bit 23 if bit 16 was set.
continue_unit:
        mfsr    $0, SR_STREAM_STAT
        lsr     $0, 16
        and.b   $0, 1
        st      $0, [T_B16]
        ld32    $0, A_OUT
        mtsr    SR_STREAM_ADDR, $0
        ld32    $0, A_LIM
        lsl     $0, 8
        or.b    $0, 3
        mtsr    SR_C5, $0
        mv.b    $0, 0x10
        lsl     $0, 24
        mtsr    SR_STREAM_STAT, $0
        ldu     $0, [P_CONT]
        add.b   $0, 1
        st      $0, [P_CONT]
        .ifdef  DIAG
        ldu     $0, [ST_CONT]
        add.b   $0, 1
        and.h   $0, 0xFF
        st      $0, [ST_CONT]
        .endif
        ldu     $1, [T_B16]
        j.nz    $1, 1f
        mv.h    $0, 0x0F00
        lsl     $0, 16
        or.h    $0, 0x0033
        mtsr    SR_C4, $0
        ret
1:      mv.h    $0, 0x0F80
        lsl     $0, 16
        or.h    $0, 0x0033
        mtsr    SR_C4, $0
        ret

; empty_unit: empty the unit if it holds the slice (R5.11): the flush unless
; it was started, then poll: at bit 30 it is empty, at bit 28 continue it, and
; with neither for NUDGE rounds continue it all the same. $0 = 0, or E_EMPTY
; when WAIT_EMPTY rounds run out.
empty_unit:
        ldu     $0, [P_SLICE]
        j.z     $0, 5f
        sub.b   $0, 1
        j.nz    $0, 1f
        mtsri   SR_STREAM_FLUSH, FLUSH
1:      mv.b    $0, 0
        st      $0, [P_SLICE]
        mv.h    $1, WAIT_EMPTY
2:      mv.h    $0, NUDGE
        st      $0, [T_NUDGE]
3:      mfsr    $0, SR_STREAM_STAT
        lsr     $0, 28
        and.b   $0, 5
        sub.b   $0, 1
        j.z     $0, 4f                          ; bit 28 alone
        j.gt    $0, 5f                          ; bit 30: empty
        sub.b   $1, 1
        j.z     $1, 6f
        ldu     $0, [T_NUDGE]
        sub.b   $0, 1
        st      $0, [T_NUDGE]
        j.nz    $0, 3b
        .ifdef  DIAG
        ldu     $0, [ST_NOPROG]                 ; no progress
        add.b   $0, 1
        min.b   $0, 7
        st      $0, [ST_NOPROG]
        .endif
4:      st      $1, [T_KEEP]
        call    continue_unit
        ldu     $1, [T_KEEP]
        j       2b
5:      mv.b    $0, 0
        ret
6:      mv.b    $0, E_EMPTY
        ret

; pic_size: $0 = W << 16 | H of fw3b, whole macroblocks. Uses $1.
pic_size:
        ldu     $0, [P_C]
        lsl     $0, 20
        ldu     $1, [P_R]
        lsl     $1, 4
        or.w    $0, $1
        ret

; next_ctl: P_CTL = io:0x4A0 for controller step P_M (fw3b R4.2): bit 0 for
; step 0 and from step N on, bit 1 from step N - 1 on. Uses $0 and $1.
; count_step: the same after counting one more step.
count_step:
        ldu     $0, [P_M]
        add.b   $0, 1
        st      $0, [P_M]
next_ctl:
        ldu     $0, [P_M]
        lnot    $0
        st      $0, [P_CTL]
        ldu     $0, [P_M]
        ldu     $1, [P_N]
        sub.w   $0, $1
        add.b   $0, 1
        j.ge    $0, 1f
        ret
1:      bool    $0
        or.b    $0, 2
        ldl     $0, [P_CTL]
        st      $0, [P_CTL]
        ret

; chroma_qp: $0 = QPC for P_QP by H table 8-15 with offset 0.
chroma_qp:
        ldu     $0, [P_QP]
        sub.b   $0, 30
        j.ge    $0, 1f
        add.b   $0, 30
        ret
1:      st      $0, [T_LEFT]                    ; 29 + the steps of the table up to here:
        mv.h    $1, 0x0004                      ;   bit k is QPC(30 + k) - QPC(29 + k), and
        lsl     $1, 16                          ;   bit 0 is 0
        or.h    $1, 0x956E
        mv.b    $0, 29
        st      $0, [T_BITS]
2:      mv.w    $0, $1
        and.b   $0, 1
        add     $0, [T_BITS]
        st      $0, [T_BITS]
        lsr     $1, 1
        ldu     $0, [T_LEFT]
        sub.b   $0, 1
        st      $0, [T_LEFT]
        j.ge    $0, 2b
        ldu     $0, [T_BITS]
        ret

; put_se: append se($0) for $0 = -32768 to 32767, as ue(v) of its H:9.1.1
; mapping: 2k - 1 for k above 0, -2k otherwise.
put_se: j.gt    $0, 1f
        neg     $0
        lsl     $0, 1
        jump    put_ue
1:      lsl     $0, 1
        sub.b   $0, 1
        jump    put_ue

; put_bits: append the low $1 bits of $0, $1 = 1-16.
put_bits:
        st      $0, [T_BITS]
        st      $1, [T_LEFT]
1:      ldu     $1, [T_LEFT]
        j.z     $1, 3f
        sub.b   $1, 1
        st      $1, [T_LEFT]
        ldu     $0, [T_BITS]
2:      j.z     $1, 4f                          ; $0 >> bits left
        lsr     $0, 1
        sub.b   $1, 1
        j       2b
4:      and.b   $0, 1
        call    put_flag
        j       1b
3:      ret

; slice_header: slice_header() of H:7.3.3 as fw4 R4.3 gives its fields, and
; the alignment of R4.5. May run again for a repeated attempt.
slice_header:
        mv.b    $0, 0
        ldu     $1, [P_TYPE]
        j.z     $1, 1f
        ldu     $0, [ST_FRAME]
1:      st      $0, [P_FN]
        mv.b    $0, 0                           ; first_mb_in_slice
        call    put_ue
        mv.b    $0, 7                           ; slice_type: I, or P
        ldu     $1, [P_TYPE]
        j.z     $1, 2f
        mv.b    $0, 5
2:      call    put_ue
        ldu     $0, [ST_PPS_ID]                 ; pic_parameter_set_id
        call    put_ue
        ldu     $0, [P_FN]                      ; frame_num
        mv.b    $1, FRAME_NUM_BITS
        call    put_bits
        ldu     $0, [P_TYPE]
        j.nz    $0, 3f
        ldu     $0, [ST_IDR]                    ; idr_pic_id
        call    put_ue
        zeros   2                               ; no_output_of_prior_pics, long_term_reference
        j       4f
3:      zeros   3                               ; num_ref_idx_active_override_flag,
                                                ;   ref_pic_list_modification_flag_l0,
                                                ;   adaptive_ref_pic_marking_mode_flag
        ldu     $0, [ST_INIT_IDC]               ; cabac_init_idc
        call    put_ue
4:      ldu     $0, [P_QP]                      ; slice_qp_delta: SliceQPY - 26 (fw4 R4.4)
        sub.b   $0, 26
        call    put_se
5:      ldu     $0, [B_CNT]                     ; cabac_alignment_one_bit (H:7.3.4)
        and.b   $0, 7
        j.z     $0, 6f
        one
        j       5b
6:      ret

; --- NAL units ---------------------------------------------------------------

; nal_mark: before a NAL unit at A_OUT, note the count of the one before, N0,
; and write zeros into the 8-byte group of the output that ends a NAL unit of
; N0 bytes and PATTERN into the group after it, for nal_wait. Left out when
; both do not fit into A_LIM.
nal_mark:
        mv.b    $0, 0
        st      $0, [T_MARKED]
        mfsr    $0, SR_STREAM_COUNT
        st32    $0, T_N0
        ld32    $0, T_N0
        j.z     $0, 1f
        sub.b   $0, 1
        lsr     $0, 3
        lsl     $0, 3
        st32    $0, T_MA
        add.b   $0, 2 * MARK_LEN
        ld32    $1, A_LIM
        sub.w   $0, $1
        j.gt    $0, 1f
        ld32    $0, T_MA
        ld32    $1, A_OUT
        add.w   $0, $1
        st32    $0, T_MA
        mvar    ar0, MARK
        mv.b    $0, 0
        rep     3
        st      $0, [ar0]+1
        mv.h    $0, PATTERN
        rep     3
        st      $0, [ar0]+1
        call    mark_dma
        mtsri   SR_DMA1_CMD, 2                  ; data memory to external memory
        call    dma_wait
        mv.b    $0, 1
        st      $0, [T_MARKED]
1:      ret
mark_dma:
        ld32    $0, T_MA
        mtsr    SR_DMA1_EXT, $0
        mtsri   SR_DMA1_INT, MARK
        mtsri   SR_DMA1_LEN, MARK_LEN
        ret

; nal_setup: the stream unit for a NAL unit at A_OUT of up to A_LIM bytes
; (fw3a 2, fw3b R5.1).
nal_setup:
        ld32    $0, A_OUT
        stream_c6_c4
        ld32    $0, A_LIM                       ; C5 = L << 8 | 3
        lsl     $0, 8
        or.b    $0, 3
        mtsr    SR_C5, $0
        stream_c7
        ret

; hdr_start: all of it for a header NAL unit; $0 = the NAL header byte.
; nal_start: the start code 00 00 00 01 (fw4 R1.1, R1.2) and the NAL header
; byte in $0, raw (fw3a R3.1). Clears B_CNT.
hdr_start:
        st      $0, [T_HDR]
        call    nal_mark
        call    nal_setup
        ldu     $0, [T_HDR]
nal_start:
        st      $0, [T_HDR]
        mtsri   SR_STREAM_RAW, 0
        mtsri   SR_STREAM_RAW, 0
        mtsri   SR_STREAM_RAW, 0
        mtsri   SR_STREAM_RAW, 1
        call    shake
        ldu     $0, [T_HDR]
        mtsr    SR_STREAM_RAW, $0
        mv.b    $0, 0
        st      $0, [B_CNT]
        ret

; shake: before the last raw byte, poll sr:0x14D while it is not 0, bounded,
; as the fw3a probes did (fw3a 3; whether it is needed is open).
shake:  mv.h    $1, WAIT_SHAKE
1:      mfsr    $0, SR_STREAM_SHAKE
        j.z     $0, 2f
        sub.b   $1, 1
        j.nz    $1, 1b
2:      ret

; put_ue: append ue($0) for $0 = 0-0xFFFF and count its 2n - 1 bits, n the
; bit length of $0 + 1 (H:9.1).
put_ue: st      $0, [T_V]
        ubb     UE
        ldu     $0, [T_V]
        add.b   $0, 1
        mv.b    $1, 0
1:      j.z     $0, 2f
        lsr     $0, 1
        add.b   $1, 1
        j       1b
2:      mv.w    $0, $1
        add.w   $0, $1
        sub.b   $0, 1
        ldu     $1, [B_CNT]
        add.w   $1, $0
        st      $1, [B_CNT]
        ret

; put_flag: append one bit, 1 if $0 is not 0.
put_flag:
        j.z     $0, 1f
        uba     ONE
        j       2f
1:      uba     ZEROS
2:      nbits   1
        ret

; nal_end: rbsp_trailing_bits (H:7.3.2.11, fw3a R3.3) for a header NAL unit,
; the flush and its end, and BIT_WR_PTR = the output start plus the bytes of
; this NAL unit (R5.4). If the wait runs out the NAL unit counts as not
; written (R4.3) and a filler data NAL unit takes its place.
nal_end:
        one                                     ; rbsp_stop_one_bit
1:      ldu     $0, [B_CNT]                     ; rbsp_alignment_zero_bit
        and.b   $0, 7
        j.z     $0, 2f
        zeros   1
        j       1b
2:      mv.b    $0, 0                           ; T_FULL is exact for a header
        st32    $0, T_MIN
        call    nal_wait
        jump.nz $0, hdr_filler
        ld32    $0, A_OUT
        ld32    $1, T_D
        add.w   $0, $1
        st.w    $0, BIT_WR_PTR
        ret

; nal_wait: the flush (fw3a R4.1) and its bounded end (R4.2), for a NAL unit of
; at least T_MIN bytes. $0 = 0 and the
; bytes of the NAL unit in T_D, or $0 = E_FLUSH or E_EQUAL.
;
; sr:0x124 bit 30 may still be 1 from the flush before, with the count of that
; NAL unit, N0 (R4.4). Three cases:
; - The count reads other than N0, bit 30 is 1, and the count stays the same
;   for STABLE rounds and is not below T_FULL: complete. The count can stand
;   still below the final one while the unit writes (fw3b R5.10). T_FULL is
;   T_MIN and the bytes the program wrote. T_MIN is only about the bytes of the
;   slice data (R5.9), so a count from T_MIN up to T_FULL is taken too, but
;   only after WAIT_EQUAL rounds. Below T_MIN never.
; - The count still reads N0 after WAIT_EQUAL rounds: either this NAL unit has
;   the same length, or the flush is late. DRAM tells them apart: the unit
;   writes whole 8-byte groups, zeros after the last byte and nothing beyond
;   (R5.1, R5.2), and the last byte of a NAL unit is never 0 (H:7.4.1). So
;   the output ends at byte N0 - 1 when that byte is not 0, the rest of its
;   group is 0, and the group after it still holds PATTERN. If not, the wait
;   goes on.
; - Neither before the bound runs out: E_FLUSH, or E_EQUAL if the output went
;   past the group of byte N0 - 1 at the last look.
nal_wait:
        ldu     $0, [B_CNT]
        lsr     $0, 3
        add.b   $0, 5                           ; start code and NAL header
        ld32    $1, T_MIN
        add.w   $0, $1
        st32    $0, T_FULL
        mv.h    $0, WAIT_FLUSH
        st      $0, [T_W]
        mv.b    $0, E_FLUSH
        st      $0, [T_CODE]
        mv.b    $0, 0
        st      $0, [T_ST]
        st      $0, [T_L]
        st      $0, [T_L + 1]
        .ifndef NO_FLUSH
        mtsri   SR_STREAM_FLUSH, FLUSH
        .endif
1:      mfsr    $0, SR_STREAM_STAT
        lsr     $0, 28
        and.b   $0, 5
        jump.z  $0, 4f                         ; flush not complete
        sub.b   $0, 1
        j.nz    $0, 8f
        mv.b    $0, E_STOP                      ; bit 28 alone: stopped at L
        ret
8:      mfsr    $0, SR_STREAM_COUNT
        st32    $0, T_D
        ld32    $0, T_D
        ld32    $1, T_L
        sub.w   $0, $1
        j.nz    $0, 2f
        ldu     $0, [T_ST]
        add.b   $0, 1
        st      $0, [T_ST]
        sub.b   $0, STABLE
        j.lt    $0, 5f
        ld32    $0, T_D                         ; fw3b R5.10
        ld32    $1, T_MIN
        sub.w   $0, $1
        j.lt    $0, 5f
        ld32    $0, T_D
        ld32    $1, T_N0
        sub.w   $0, $1
        j.z     $0, 3f
        ld32    $0, T_D
        ld32    $1, T_FULL
        sub.w   $0, $1
        j.ge    $0, 6f
        ldu     $0, [T_ST]
        sub.h   $0, WAIT_EQUAL
        j.lt    $0, 5f
6:      mv.b    $0, 0
        ret
3:      ldu     $0, [T_ST]
        sub.h   $0, WAIT_EQUAL
        j.lt    $0, 5f
        call    nal_equal
        j.nz    $0, 4f
        ret
2:      ld32    $0, T_D                         ; the count moved
        st32    $0, T_L
4:      mv.b    $0, 0
        st      $0, [T_ST]
5:      ldu     $0, [T_W]
        sub.b   $0, 1
        st      $0, [T_W]
        jump.nz $0, 1b
        ldu     $0, [T_CODE]
        ret

; nal_equal: $0 = 0 if the output in DRAM ends where the NAL unit before
; ended; counts it. Else $0 is not 0, and T_CODE says what it saw.
nal_equal:
        mv.b    $0, E_FLUSH
        st      $0, [T_CODE]
        ldu     $0, [T_MARKED]
        j.z     $0, 1f
        call    mark_dma
        mtsri   SR_DMA1_CMD, 3                  ; external memory to data memory
        call    dma_wait
        mvar    ar0, MARK + 4                   ; the group after
        mv.b    $1, 0
        ldu     $0, [ar0]+1
        xor.h   $0, PATTERN
        or.w    $1, $0
        ldu     $0, [ar0]+1
        xor.h   $0, PATTERN
        or.w    $1, $0
        ldu     $0, [ar0]+1
        xor.h   $0, PATTERN
        or.w    $1, $0
        ldu     $0, [ar0]+1
        xor.h   $0, PATTERN
        or.w    $1, $0
        j.nz    $1, 3f                          ; overwritten: this NAL unit is longer
        mvar    ar0, MARK                       ; the group of byte N0 - 1, last word first
        ld32    $0, T_N0
        sub.b   $0, 1
        and.b   $0, 7
        st      $0, [T_BITS]
        lsr     $0, 1
        sub.b   $0, 3
4:      j.z     $0, 5f                          ; the words after its word are 0
        ldu     $1, [ar0]+1
        j.nz    $1, 1f
        add.b   $0, 1
        j       4b
5:      ldu     $0, [T_BITS]                    ; its word, from it on: 1 to 0xFF
        and.b   $0, 1
        lsl     $0, 3
        st      $0, [T_BITS]
        ldu     $1, [ar0]
        lsr     $1, [T_BITS]
        j.z     $1, 1f
        lsr     $1, 8
        j.nz    $1, 1f
        ldu     $0, [ST_EQUAL]
        add.b   $0, 1
        min.b   $0, 7
        st      $0, [ST_EQUAL]
        mv.b    $0, 0
        ret
3:      mv.b    $0, E_EQUAL
        st      $0, [T_CODE]
1:      mv.b    $0, 1
        ret

; hdr_filler: a filler data NAL unit in place of a header M3 cannot write,
; because an empty header breaks the first picture (fw1 7.4). Only an output
; buffer of size 0 leaves BIT_WR_PTR at its start.
hdr_filler:
        ldaddr  CMD_P1
        ld.w    $1, CMD_P2
        j.z     $1, 1f
        call    filler
1:      st.w    $0, BIT_WR_PTR
        ret

; filler: write 00 00 00 01, NAL header 0x0C (nal_ref_idc 0, nal_unit_type
; 12), ten ff_bytes and rbsp_trailing_bits (H:7.3.2.7) at the address in $0,
; rounded up to 8 bytes; $0 = its end. DMA channel 1 writes it, not the stream
; unit, so it does not depend on the state of that unit. Uses $1.
filler:
        add.b   $0, 7
        lsr     $0, 3
        lsl     $0, 3
        sth     $0, [T_OUT]
        st      $0, [T_OUT + 1]
        mtsr    SR_DMA1_EXT, $0
        mv.b    $0, 0                           ; 00 00
        st      $0, [FILL + 3]
        mv.h    $0, 0x0100                      ; 00 01
        st      $0, [FILL + 2]
        mv.h    $0, 0xFF0C                      ; 0C FF
        st      $0, [FILL + 1]
        mv.h    $0, 0xFFFF
        st      $0, [FILL + 0]
        st      $0, [FILL + 7]
        st      $0, [FILL + 6]
        st      $0, [FILL + 5]
        mv.h    $0, 0x80FF                      ; FF 80
        st      $0, [FILL + 4]
        mtsri   SR_DMA1_INT, FILL
        mtsri   SR_DMA1_LEN, FILL_LEN
        mtsri   SR_DMA1_CMD, 2                  ; data memory to external memory
        call    dma_wait
        ldu     $0, [T_OUT]                     ; zero-extended, unlike ldh
        lsl     $0, 16
        ldl     $0, [T_OUT + 1]
        add.b   $0, 2 * FILL_LEN
        ret

; g_down: G = max(G - 12, 0) (fw1 R7.30, R7.33). Uses $1.
g_down: ldu     $1, [ST_G]
        sub.b   $1, G_MOVE
        max.b   $1, 0
        st      $1, [ST_G]
        ret

; g_up: G = min(G + 12, 24), D = E = 0 (fw1 R7.32). Uses $0; $0 = 0 after.
g_up:   ldu     $0, [ST_G]
        add.b   $0, G_MOVE
        min.b   $0, G_MAX
        st      $0, [ST_G]
        mv.b    $0, 0
        st      $0, [ST_D]
        st      $0, [ST_E]
        ret

; rate_update: after a complete picture, G of fw1 R7.30 to R7.33, E of R7.26
; and D of R7.22. Uses $0, $1 and the multiplier.
rate_update:
        ldu     $0, [P_TRIES]                   ; repeated, I or P: G up, D and E 0, and
        j.nz    $0, g_up                        ;   nothing else (fw1 R7.32)
        ldu     $0, [P_TYPE]                    ; an I picture leaves G, D and E (R7.30)
        j.z     $0, 0f
        ld32    $0, P_TGT                       ; a target of 0, or negative as 32 bits:
        j.z     $0, g_down                      ;   G down, D and E kept (R7.33)
        ldu     $1, [P_TGT]
        and.h   $1, 0x8000
        j.nz    $1, g_down
        lsl     $0, G_TIMES                     ; bits used above 16 x the target: G up,
        ld32    $1, P_LEN                       ;   D and E 0 (R7.30)
        lsl     $1, 3
        sub.w   $0, $1
        j.lt    $0, g_up
        call    g_down                          ; else G down, and D and E as below
        ldx     [P_N]                           ; after a P picture: bits used at most
        mul.h   E_BITS                          ;   6 x MB count, E up by 2, to E_MAX;
        mfp     $0                              ;   above it, down by 2, to 0 (R7.26)
        ld32    $1, P_LEN
        lsl     $1, 3
        sub.w   $0, $1
        ldu     $1, [ST_E]
        j.ge    $0, 2f
        sub.b   $1, E_MOVE
        max.b   $1, 0
        j       3f
2:      add.b   $1, E_MOVE
        min.b   $1, E_MAX
3:      st      $1, [ST_E]
        ld32    $0, P_LEN                       ; after a P picture: 5 x the bits used
        lsl     $0, 3
        mv.w    $1, $0
        lsl     $1, 2
        add.w   $1, $0
        ld32    $0, P_TGT                       ;   at most the target: up by 2, to D_MAX
        sub.w   $0, $1
        ldu     $1, [ST_D]
        j.ge    $0, 8f
        sub.b   $1, 1                           ;   else down by 1, to 0
        max.b   $1, 0
        j       6f
8:      add.b   $1, 2
        min.b   $1, D_MAX
6:      st      $1, [ST_D]
0:      ret

; The boot download is the first 2048 words (4096 bytes), as M1.
        .space  0x800 - .

; --- Overlay hdr: ENCODE_HEADER's writers and SEQ_INIT's checks, loaded by load_hdr
        .overlay hdr, 0x800

; The SPS, fw4 section 2 (H:7.3.2.1.1).
sps:
        ld.w    $0, CMD_P8                      ; chroma format 4:2:0 (Main)
        jump.nz $0, hdr_fail
        ld.w    $0, CMD_P9                      ; bit 0, field coding: out of scope (fw4 2)
        and.b   $0, 1
        jump.nz $0, hdr_fail
        ld.w    $0, CMD_P0                      ; crop: the values are halved (fw4 2), so all
        and.b   $0, 8                           ;   four must be even
        j.z     $0, 1f
        ld.w    $0, CMD_P3
        ld.w    $1, CMD_P4
        or.w    $0, $1
        mv.w    $1, $0
        lsr     $1, 16
        or.w    $0, $1
        and.b   $0, 1
        jump.nz $0, hdr_fail
1:
        mv.h    $0, 0x67                        ; nal_ref_idc 3, nal_unit_type 7
        call    hdr_start
        mv.h    $0, 77                          ; profile_idc: Main
        u8
        mv.h    $0, 0x40                        ; constraint_set1_flag, reserved_zero_2bits
        u8
        ld.w    $0, CMD_P0                      ; level_idc: bits 15-8
        lsr     $0, 8
        u8
        ld.w    $0, CMD_P0                      ; seq_parameter_set_id
        lsr     $0, 24                          ;   (0-31)
        call    put_ue
        mv.b    $0, 1                           ; log2_max_frame_num_minus4
        call    put_ue
        mv.b    $0, 2                           ; pic_order_cnt_type
        call    put_ue
        mv.b    $0, 1                           ; max_num_ref_frames
        call    put_ue
        zeros   1                               ; gaps_in_frame_num_value_allowed_flag
        ldu     $0, [ST_W]                      ; pic_width_in_mbs_minus1
        add.b   $0, 15
        lsr     $0, 4
        sub.b   $0, 1
        call    put_ue
        ldu     $0, [ST_H]                      ; pic_height_in_map_units_minus1
        add.b   $0, 15
        lsr     $0, 4
        sub.b   $0, 1
        call    put_ue
        one                                     ; frame_mbs_only_flag
        one                                     ; direct_8x8_inference_flag
        ld.w    $0, CMD_P0
        and.b   $0, 8
        j.z     $0, 2f
        one                                     ; frame_cropping_flag
        ld.w    $0, CMD_P3                      ; left: 0x18C bits 31-16, halved
        lsr     $0, 17
        call    put_ue
        ld.w    $0, CMD_P3                      ; right: bits 15-0
        and.h   $0, 0xFFFF
        lsr     $0, 1
        call    put_ue
        ld.w    $0, CMD_P4                      ; top: 0x190 bits 31-16
        lsr     $0, 17
        call    put_ue
        ld.w    $0, CMD_P4                      ; bottom: bits 15-0
        and.h   $0, 0xFFFF
        lsr     $0, 1
        call    put_ue
        j       3f
2:      zeros   1                               ; frame_cropping_flag
3:      zeros   1                               ; vui_parameters_present_flag: the VUI is added
                                                ;   behind the firmware (fw4 v3 2)
        call    nal_end
        jump    hdr_done

; The PPS, fw4 section 3 (H:7.3.2.2). The slice headers repeat its id and
; cabac_init_idc. SEQ_INIT refused every deblocking, chroma QP and constrained
; intra value but 0.
pps:
        ld.w    $0, CMD_P5                      ; CABAC on: fw3b covers nothing else
        sub.b   $0, 1
        jump.nz $0, hdr_fail
        ld.w    $0, CMD_P7                      ; 8x8 transform: absent in Main
        jump.nz $0, hdr_fail
        ld.w    $0, CMD_P6                      ; CABAC init idc 0-2 (H:7.4.3)
        jump.lt $0, hdr_fail
        st      $0, [ST_INIT_IDC]
        sub.b   $0, 3
        jump.ge $0, hdr_fail
        ld.w    $0, CMD_P0                      ; pic_parameter_set_id: bits 23-16
        lsr     $0, 16
        and.h   $0, 0xFF
        st      $0, [ST_PPS_ID]
        mv.b    $0, 1
        st      $0, [ST_PPS]
        call    save_state
        mv.h    $0, 0x68                        ; nal_ref_idc 3, nal_unit_type 8
        call    hdr_start
        ldu     $0, [ST_PPS_ID]
        call    put_ue
        ld.w    $0, CMD_P0                      ; seq_parameter_set_id: bits 31-24
        lsr     $0, 24
        call    put_ue
        one                                     ; entropy_coding_mode_flag
        zeros   1                               ; bottom_field_pic_order_in_frame_present_flag
        one                                     ; num_slice_groups_minus1 = ue(0)
        one                                     ; num_ref_idx_l0_default_active_minus1
        one                                     ; num_ref_idx_l1_default_active_minus1
        zeros   3                               ; weighted_pred_flag, weighted_bipred_idc
        one                                     ; pic_init_qp_minus26 = se(0)
        one                                     ; pic_init_qs_minus26
        one                                     ; chroma_qp_index_offset
        zeros   3                               ; deblocking_filter_control_present_flag,
                                                ;   constrained_intra_pred_flag,
                                                ;   redundant_pic_cnt_present_flag
        call    nal_end
        jump    hdr_done

; take_state: the SEQ_INIT parameters into ST, no pictures yet. Uses $0. In
; the overlay from rev 9 on, for room: seq_init loads it first.
take_state:
        call    new_state
        mv.h    $0, MAGIC
        st      $0, [ST_MAGIC]
        mv.h    $0, MAGIC2
        st      $0, [ST_MAGIC2]
        ld.w    $0, CMD_P3
        st32    $0, ST_PROF
        ld.w    $0, CMD_P4
        sth     $0, [ST_W]
        st      $0, [ST_H]
        ld.w    $0, CMD_P5
        st32    $0, ST_FPS
        ld.w    $0, CMD_P10
        st      $0, [ST_GOP]
        ld.w    $0, SEQ_QP_LIMITS               ; 0x1E0 bits 29-24: the lowest QP for P
        lsr     $0, 16                          ;   pictures, valid if bit 30 is 1; else 0
        and.h   $0, 0x7F00                      ;   (fw1 7.5.5). Bit 6 of the 7 bits is the
        lsr     $0, 8                           ;   valid bit: less 64, not below 0
        sub.b   $0, 64
        max.b   $0, 0
        st      $0, [ST_LP]
        ld.w    $0, SEQ_QP_LIMITS               ;   bits 13-8 and 14: the same for I pictures
        and.h   $0, 0x7F00
        lsr     $0, 8
        sub.b   $0, 64
        max.b   $0, 0
        st      $0, [ST_LI]
        mv.b    $0, 1
        st      $0, [ST_BROKEN]
        ret

; check_state: $0 = 1 if fw4 and fw3b cover the settings in ST and in the
; SEQ_INIT registers, else 0.
check_state:
        ldu     $0, [ST_PROF + 1]               ; profile 1 (Main), standard 0 (fw4 8 O3)
        and.h   $0, 0xFF
        sub.b   $0, 0x10
        j.nz    $0, 1f
        ldu     $0, [ST_W]                      ; 1-2048 (fw3b 8); the height too, so that the
        j.z     $0, 1f                          ;   macroblock count fits 15 bits
        sub.h   $0, 2048
        j.gt    $0, 1f
        ldu     $0, [ST_H]
        j.z     $0, 1f
        sub.h   $0, 2048
        j.gt    $0, 1f
        ldu     $0, [ST_FPS + 1]                ; frame rate N / (D + 1) above 0
        j.z     $0, 1f
        ld.w    $0, CMD_P2                      ; field coding (fw3b 8)
        and.h   $0, 0x400
        j.nz    $0, 1f
        ld.w    $0, CMD_P8                      ; deblocking, constrained intra, chroma QP offset
        and.h   $0, 0xFFFF                      ;   (fw3b 8)
        j.nz    $0, 1f
        ld.w    $0, CMD_P9                      ; slice mode: one slice per picture
        j.nz    $0, 1f
        mv.b    $0, 1
        ret
1:      mv.b    $0, 0
        ret
        .align  16
