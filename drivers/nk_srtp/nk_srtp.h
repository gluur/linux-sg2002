/* SPDX-License-Identifier: GPL-2.0-only WITH Linux-syscall-note */
/*
 * /dev/nk-srtp: SRTP AES128_CM_HMAC_SHA1_80 protection on the SG2002 crypto
 * engine. An open file holds the keys of one SRTP session direction.
 *
 * NK_SRTP_SET_KEY   session keys (after the SRTP key derivation), once or more.
 * NK_SRTP_PROTECT   protects up to NK_SRTP_MAX_BATCH packets in place. Returns
 *                   the number protected, which can be lower than count; it
 *                   returns an error only if the first packet failed. A packet
 *                   that was not protected is unchanged, so the caller can
 *                   protect it in software.
 * Errors: EINVAL (lengths, count, reserved fields), EFAULT, ENOKEY (no key
 * set), EIO (the engine failed; it stays off until the card restarts, so use
 * software from then on).
 */
#ifndef NK_SRTP_H
#define NK_SRTP_H

#include <linux/types.h>
#include <linux/ioctl.h>

#define NK_SRTP_MAX_BATCH	16
#define NK_SRTP_MAX_LEN		1500	/* RTP header and payload */
#define NK_SRTP_TAG_LEN		10

struct nk_srtp_key {
	__u8 cipher_key[16];
	__u8 auth_key[20];
	__u32 reserved;		/* 0 */
};

struct nk_srtp_packet {
	__u64 buf;		/* RTP packet, with NK_SRTP_TAG_LEN bytes of room behind it */
	__u32 roc;		/* rollover counter */
	__u16 hdr_len;		/* RTP header with CSRCs and extension: 12 or more, multiple of 4 */
	__u16 len;		/* header and payload, before protection */
	__u8 iv[14];		/* counter block without its last two bytes, which are 0 */
	__u16 reserved;		/* 0 */
};

struct nk_srtp_batch {
	__u64 packets;		/* struct nk_srtp_packet[count] */
	__u32 count;
	__u32 reserved;		/* 0 */
};

#define NK_SRTP_SET_KEY		_IOW('N', 0xc0, struct nk_srtp_key)
#define NK_SRTP_PROTECT		_IOW('N', 0xc1, struct nk_srtp_batch)

#endif
