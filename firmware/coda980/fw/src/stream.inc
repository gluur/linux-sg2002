; The stream unit of specs/fw3a-stream-writer.md (v2) and the stream-writer
; instructions of fw2 v6 section 3.11.

; fw3a section 2, setup rows. C1 and C7 are groups.
        .equ    SR_C1_036,      sr:0x036        ; = 0xFF
        .equ    SR_C1_037,      sr:0x037        ; = 0x80
        .equ    SR_C2,          sr:0x127        ; = 0x80
        .equ    SR_C3,          sr:0x160        ; = 0x18B8
        .equ    SR_C4,          sr:0x125        ; = 0x0F000033
        .equ    SR_C5,          sr:0x12D        ; = 0x00020003
        .equ    SR_STREAM_ADDR, sr:0x12E        ; C6: output byte address, a multiple of 8 (R2.2)
; fw3a sections 3-5
        .equ    SR_STREAM_RAW,  sr:0x162        ; raw byte, not escaped (R3.2)
        .equ    SR_STREAM_SHAKE, sr:0x14D       ; read before the last raw byte
        .equ    SR_STREAM_FLUSH, sr:0x14C       ; = 0x30 after the last RBSP bit (R4.1)
        .equ    SR_STREAM_STAT, sr:0x124        ; bit 30: the flush completed (R4.2)
        .equ    SR_STREAM_COUNT, sr:0x12A       ; bytes written (R5.3)
        .equ    FLUSH,          0x30

; fw2 3.11 operand bytes
        .equ    U8,             0x8E            ; uba: the low 8 bits of $0
        .equ    ONE,            0xE0            ; uba: one 1 bit
        .equ    ZEROS,          0xC0            ; uba: ZEROS + n - 1 appends n zero bits
        .equ    UE,             0xFC            ; ubb: ue($0)
        .equ    SE,             0xFE            ; ubb: se($0)

; stream_setup: the writes of fw3a section 2, C1-C7 with C7 always (R2.1),
; for output at the address in $0 (a multiple of 8). Uses $0.
        .macro  stream_setup
        stream_c6_c4
        mv.h    $0, 0x0002                      ; C5
        lsl     $0, 16
        or.h    $0, 0x0003
        mtsr    SR_C5, $0
        stream_c7
        .endm

; stream_c6_c4, stream_c7: the same without row C5, whose length field a slice
; sets itself (fw3b R5.1).
        .macro  stream_c6_c4
        mtsr    SR_STREAM_ADDR, $0              ; C6
        mtsri   SR_C1_036, 0xFF                 ; C1
        mtsri   SR_C1_037, 0x80
        mtsri   sr:0x030, 0
        mtsri   sr:0x033, 0
        mtsri   sr:0x034, 0
        mtsri   sr:0x035, 0
        mtsri   sr:0x038, 0
        mtsri   sr:0x039, 0
        mtsri   sr:0x046, 0
        mtsri   sr:0x047, 0
        mtsri   SR_C2, 0x80                     ; C2
        mtsri   SR_C3, 0x18B8                   ; C3
        mv.h    $0, 0x0F00                      ; C4
        lsl     $0, 16
        or.h    $0, 0x0033
        mtsr    SR_C4, $0
        .endm
        .macro  stream_c7
        mtsri   sr:0x144, 0                     ; C7
        mtsri   sr:0x145, 0
        mtsri   sr:0x149, 0
        mtsri   sr:0x14F, 0
        mtsri   sr:0x152, 0
        mtsri   sr:0x163, 0
        mtsri   sr:0x168, 0
        mtsri   sr:0x16B, 0
        .endm
