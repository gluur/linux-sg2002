; Host registers (fw1 section 1) as I/O operands (fw2 3.7: byte offset / 4),
; and the special registers of fw2 section 5 (stream-unit registers: stream.inc).

; fw1 1.2, mailbox
        .equ    BIT_CODE_BUF_ADDR,      io:0x100
        .equ    BIT_WORK_BUF_ADDR,      io:0x104
        .equ    BIT_PARA_BUF_ADDR,      io:0x108
        .equ    BIT_STREAM_CTRL,        io:0x10C
        .equ    BIT_FRAME_MEM_CTRL,     io:0x110
        .equ    BIT_STREAM_PARAM,       io:0x114
        .equ    BIT_TEMP_BUF_ADDR,      io:0x118
        .equ    BIT_RD_PTR,             io:0x120
        .equ    BIT_WR_PTR,             io:0x124
        .equ    BIT_AXI_SRAM_USE,       io:0x140
        .equ    BIT_FRAME_CYCLE,        io:0x14C
        .equ    BIT_BUSY_FLAG,          io:0x160
        .equ    BIT_RUN_COMMAND,        io:0x164
        .equ    BIT_RUN_INDEX,          io:0x168
        .equ    BIT_RUN_COD_STD,        io:0x16C
        .equ    BIT_INT_ENABLE,         io:0x170
        .equ    BIT_INT_REASON,         io:0x174
        .equ    BIT_RUN_AUX_STD,        io:0x178

; fw1 section 7: per-command parameters and results
        .equ    CMD_P0,                 io:0x180
        .equ    CMD_P1,                 io:0x184
        .equ    CMD_R0,                 io:0x1C0        ; success / product and version
        .equ    CMD_R1,                 io:0x1C4        ; FIRMWARE_GET revision
        .equ    CMD_P2,                 io:0x188
        .equ    CMD_P3,                 io:0x18C
        .equ    CMD_P4,                 io:0x190
        .equ    CMD_P5,                 io:0x194
        .equ    CMD_P6,                 io:0x198
        .equ    CMD_P7,                 io:0x19C
        .equ    CMD_P8,                 io:0x1A0
        .equ    CMD_P9,                 io:0x1A4
        .equ    CMD_P10,                io:0x1A8
        .equ    CMD_P11,                io:0x1AC
        .equ    CMD_P12,                io:0x1B0
; fw1 7.5: PIC_RUN results. Also results: BIT_FRAME_CYCLE, CMD_R0 (frame
; number), CMD_R1 (type), CMD_P2 (average QP), CMD_P3 (bits), CMD_P10 (variance)
        .equ    PIC_RUN_FRAME,          io:0x1C8
        .equ    PIC_RUN_SLICES,         io:0x1CC
        .equ    PIC_RUN_WRAPPED,        io:0x1D0
        .equ    PIC_RUN_QP_BOUNDS,      io:0x1D4        ; parameter: QP bounds (fw1 v5 7.5)
        .equ    PIC_RUN_SUCCESS,        io:0x1D8
        .equ    PIC_RUN_INTRA,          io:0x1DC
        .equ    PIC_RUN_SKIPPED,        io:0x1E0
        .equ    SEQ_QP_LIMITS,          io:0x1E0        ; SEQ_INIT parameter: QP limits (fw1 v8 7.2, 7.5.5)
        .equ    PIC_RUN_QP_SUM,         io:0x1E4

; fw1 4.2, command codes
        .equ    SEQ_INIT,               1
        .equ    SEQ_END,                2
        .equ    PIC_RUN,                3
        .equ    SET_FRAME_BUF,          4
        .equ    ENCODE_HEADER,          5
        .equ    RC_CHANGE_PARAMETER,    9
        .equ    FIRMWARE_GET,           15

; fw1 4.2, standards
        .equ    STD_AVC_ENC,            8
        .equ    AUX_AVC,                0

; fw2 section 5
        .equ    SR_LOOP_COUNT,          sr:0x022
        .equ    SR_HOST_INT,            sr:0x100
        .equ    SR_DMA1_EXT,            sr:0x110
        .equ    SR_DMA1_INT,            sr:0x111
        .equ    SR_DMA1_LEN,            sr:0x112
        .equ    SR_DMA1_CMD,            sr:0x113
        .equ    SR_DMA1_BUSY,           sr:0x114
