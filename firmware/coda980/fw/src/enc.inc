; The encoder hardware of specs/fw3b-picture-encode.md (v3). The names are
; ours; fw3b gives most of these registers a value and no meaning.

; fw3b section 2 and 6 (public names)
        .equ    BIT_SW_RESET,           io:0x024
        .equ    BIT_SW_RESET_STATUS,    io:0x034
        .equ    GDI_CONTROL,            io:0x1034
        .equ    GDI_PIC_INIT_HOST,      io:0x1038
        .equ    GDI_STATUS,             io:0x1080
        .equ    GDI_BUS_CTRL,           io:0x10F0
        .equ    GDI_BUS_STATUS,         io:0x10F4

; fw3b 3.1
        .equ    ENC_SIZE_A,             io:0x404
        .equ    ENC_SIZE_B,             io:0x508
        .equ    ENC_SIZE_C,             io:0x814
        .equ    ENC_SRC_FORMAT,         io:0x4E0
        .equ    ENC_SRC_ENTRY,          io:0x50C
        .equ    ENC_TYPE_A,             io:0x410        ; T << 3
        .equ    ENC_TYPE_B,             io:0x5E0        ; 0x168 for I, 0x16F for P
        .equ    ENC_RECON_ENTRY,        io:0x850
        .equ    ENC_REF_ENTRY,          io:0x610
        .equ    SR_ENC_QP,              sr:0x1C1        ; QP << 2 | T
        .equ    SR_ENC_COLS_A,          sr:0x180        ; (C - 1) << 4
        .equ    SR_ENC_COLS_B,          sr:0x1B4        ; C - 1

; fw3b 3.2: K1-K7
        .equ    SR_ENC_K1,              sr:0x130        ; = 8
        .equ    ENC_K2,                 io:0x400        ; = 8
        .equ    ENC_K3,                 io:0x408        ; = 4
        .equ    ENC_K4,                 io:0x84C        ; = 0x104
        .equ    ENC_K5,                 io:0xC30        ; = 0x55
        .equ    SR_ENC_K6,              sr:0x1C0        ; = 0x100
        .equ    ENC_K7,                 io:0x418        ; = 1

; fw3b 3.3
        .equ    SR_ENC_LINE_A,          sr:0x187        ; line buffers in DRAM
        .equ    ENC_LINE_B,             io:0x40C
        .equ    ENC_LINE_C,             io:0x844
        .equ    ENC_LINE_D,             io:0x848
        .equ    SR_ENC_ZERO,            sr:0x199        ; = 0x240, with data memory 0x200-0x3FF at 0

; fw3b 3.4
        .equ    SR_RESTART,             sr:0x16F        ; 3, then 0
        .equ    SR_RESTART_ARG,         sr:0x04F        ; = 0x170000
        .equ    ENC_CREF_GATE,          io:0xC08        ; 1 while the next one is written
        .equ    ENC_CREF_ENTRY,         io:0xE00        ; the reference picture, for chroma

; fw3b 4 and 5
        .equ    ENC_START,              io:0x4E4        ; = 1; bit 1 reads 1 when started
        .equ    MBC_CTL,                io:0x4A0
        .equ    MBC_START,              io:0x440        ; = 1 starts a controller step
        .equ    MBC_BUSY,               io:0x444
        .equ    MBC_QP,                 io:0x454        ; QPC << 6 | QP
        .equ    ENC_DONE,               io:0x460        ; bit 0: the picture is reconstructed
        .equ    SR_ENT_START,           sr:0x1DC        ; = 1 starts an entropy step
        .equ    SR_ENT_DONE,            sr:0x1DF        ; not 0: the step is done
        .equ    SR_CABAC_ARG,           sr:0x041
        .equ    SR_CABAC_START,         sr:0x040        ; = 2
        .equ    SR_CABAC_BUSY,          sr:0x042
        .equ    SR_BIT_POS,             sr:0x034        ; bits 2-0: bits used in the last byte
        .equ    SR_SLICE_BITS,          sr:0x04D        ; counts the bits of slice data (R5.9)
