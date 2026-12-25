// SPDX-License-Identifier: GPL-2.0-only
/*
 * SRTP protection on the SG2002 crypto engine (CryptoDMA), Linux 5.10.
 * The interface is in nk_srtp.h.
 *
 * User space passes keys, lengths and pointers to its own memory. All data is
 * copied through this module's buffers; no address of any kind from user
 * space reaches the engine.
 *
 * Registers and descriptor: Sophgo SG200X TRM, "CryptoDMA", and the GPL-2.0
 * drivers cvitek-spacc.c (milkv-duo/duo-buildroot-sdk-v2) and
 * nanokvm_hwcrypto.c (dormancygrace/NanoKVM-OS). The latter documents the
 * limits kept here: never in place, cipher output on a multiple of 16, write
 * bursts of 2, one hash per start. There is no known way to stop or reset the
 * engine, so after a timeout it is never used again.
 */
#include <linux/module.h>
#include <linux/miscdevice.h>
#include <linux/platform_device.h>
#include <linux/dma-mapping.h>
#include <linux/fs.h>
#include <linux/io.h>
#include <linux/ktime.h>
#include <linux/mutex.h>
#include <linux/slab.h>
#include <linux/uaccess.h>
#include <asm/unaligned.h>
#include <crypto/aes.h>
#include <crypto/sha.h>
#include "nk_srtp.h"

#define ENGINE_BASE	0x02060000
#define REG_CTRL	0x00
#define REG_MASK	0x04
#define REG_DESC_LO	0x08
#define REG_DESC_HI	0x0c
#define REG_STATUS	0x10
#define REG_SHA		0x1c0
#define CTRL_START	((2 << 24) | (16 << 16) | 3)
#define ST_HASH		2

#define D_LAST		0xf
#define D_NEXT		0x9
#define D_AES		BIT(9)
#define D_SHA		BIT(12)
#define D_KEY		BIT(19)
#define D_IV		BIT(23)
#define C_AES128_CTR	(BIT(5) | BIT(2) | BIT(0))
#define C_SHA1_STATE	BIT(0)

#define DESC_WORDS	32
#define TIMEOUT_US	20000

struct session {
	struct mutex lock;	/* the keys */
	bool keyed;
	struct crypto_aes_ctx aes;
	u8 key[16];
	u32 inner[5], outer[5];
};

static DEFINE_MUTEX(engine_lock);	/* everything below */
static struct platform_device *pdev;
static void __iomem *regs;
static u32 *desc;
static u8 *in, *out;
static dma_addr_t desc_dma, in_dma, out_dma;
static u32 saved_mask;
static bool lost;

static void *buf_alloc(dma_addr_t *dma)
{
	void *p = (void *)get_zeroed_page(GFP_KERNEL);

	if (!p)
		return NULL;
	*dma = dma_map_single(&pdev->dev, p, PAGE_SIZE, DMA_BIDIRECTIONAL);
	if (dma_mapping_error(&pdev->dev, *dma)) {
		free_page((unsigned long)p);
		return NULL;
	}
	return p;
}

static void buf_free(void *p, dma_addr_t dma)
{
	if (!p)
		return;
	dma_unmap_single(&pdev->dev, dma, PAGE_SIZE, DMA_BIDIRECTIONAL);
	memzero_explicit(p, PAGE_SIZE);
	free_page((unsigned long)p);
}

/* One start of the engine on the descriptors in desc; the last one hashes. */
static int engine_run(void)
{
	ktime_t end;
	u32 st;

	dma_sync_single_for_device(&pdev->dev, desc_dma, 2 * DESC_WORDS * 4,
				   DMA_BIDIRECTIONAL);
	dma_wmb();
	writel(7, regs + REG_MASK);
	writel(7, regs + REG_STATUS);
	writel(lower_32_bits(desc_dma), regs + REG_DESC_LO);
	writel(upper_32_bits(desc_dma), regs + REG_DESC_HI);
	end = ktime_add_us(ktime_get(), TIMEOUT_US);
	writel(CTRL_START, regs + REG_CTRL);
	while (!(st = readl(regs + REG_STATUS))) {
		if (ktime_after(ktime_get(), end)) {
			st = readl(regs + REG_STATUS);
			break;
		}
		cpu_relax();
	}
	if (st != ST_HASH) {
		/* It may still write: keep module and buffers until reboot. */
		lost = true;
		__module_get(THIS_MODULE);
		pr_err("nk_srtp: engine failed, status %#x; off until restart\n", st);
		return -EIO;
	}
	dma_rmb();
	return 0;
}

static void desc_aes(u32 *d, dma_addr_t src, dma_addr_t dst, u32 len,
		     const u8 *key, const u8 *ctr, dma_addr_t next)
{
	memset(d, 0, DESC_WORDS * 4);
	d[0] = D_NEXT | D_AES | D_KEY | D_IV;
	d[1] = C_AES128_CTR;
	d[2] = lower_32_bits(next);
	d[3] = upper_32_bits(next);
	d[4] = lower_32_bits(src);
	d[5] = upper_32_bits(src);
	d[6] = lower_32_bits(dst);
	d[7] = upper_32_bits(dst);
	d[8] = len;
	memcpy(&d[10], key, 16);
	memcpy(&d[18], ctr, 16);
}

static void desc_sha1(u32 *d, dma_addr_t src, u32 len, const u32 *state)
{
	int i;

	memset(d, 0, DESC_WORDS * 4);
	d[0] = D_LAST | D_SHA | D_KEY;
	d[1] = C_SHA1_STATE;
	d[4] = lower_32_bits(src);
	d[5] = upper_32_bits(src);
	d[8] = len;
	for (i = 0; i < 5; i++)
		d[10 + i] = (__force u32)cpu_to_be32(state[i]);
}

/*
 * The packet is at m = out + shift, header in place and payload still in `in`.
 * Leaves the protected packet and its tag at m.
 */
static int protect(const struct session *s, const struct nk_srtp_packet *p,
		   u32 shift)
{
	u32 st[5], w[SHA1_WORKSPACE_WORDS], hashed, *sha = desc;
	u32 pay = p->len - p->hdr_len, whole = pay & ~15, i;
	u8 *m = out + shift, *tag = m + p->len;
	u8 ctr[16] = {}, ks[16], block[64] = {};
	int err;

	memcpy(ctr, p->iv, sizeof(p->iv));
	if (whole) {
		sha = desc + DESC_WORDS;
		desc_aes(desc, in_dma, out_dma + shift + p->hdr_len, whole,
			 s->key, ctr, desc_dma + DESC_WORDS * 4);
		dma_sync_single_for_device(&pdev->dev, in_dma, whole,
					   DMA_BIDIRECTIONAL);
	}
	if (pay > whole) {
		put_unaligned_be16(whole / 16, ctr + 14);
		aes_encrypt(&s->aes, ks, ctr);
		for (i = whole; i < pay; i++)
			m[p->hdr_len + i] = in[i] ^ ks[i & 15];
	}

	/* The rest of the inner hash: ROC and SHA-1 padding. */
	hashed = ALIGN(p->len + 4 + 9, 64);
	put_unaligned_be32(p->roc, tag);
	tag[4] = 0x80;
	memset(tag + 5, 0, hashed - p->len - 5 - 8);
	put_unaligned_be64((64 + p->len + 4) * 8, m + hashed - 8);
	desc_sha1(sha, out_dma + shift, hashed, s->inner);
	dma_sync_single_for_device(&pdev->dev, out_dma, shift + hashed,
				   DMA_BIDIRECTIONAL);
	err = engine_run();
	if (err)
		return err;
	for (i = 0; i < 5; i++)
		put_unaligned_le32(readl(regs + REG_SHA + 4 * i), block + 4 * i);
	dma_sync_single_for_cpu(&pdev->dev, out_dma, shift + hashed,
				DMA_BIDIRECTIONAL);

	block[20] = 0x80;
	put_unaligned_be16((64 + 20) * 8, block + 62);
	memcpy(st, s->outer, sizeof(st));
	sha1_transform(st, block, w);
	put_unaligned_be32(st[0], tag);
	put_unaligned_be32(st[1], tag + 4);
	put_unaligned_be16(st[2] >> 16, tag + 8);
	memzero_explicit(ks, sizeof(ks));
	return 0;
}

static int protect_user(const struct session *s, const struct nk_srtp_packet *p)
{
	u8 __user *buf = u64_to_user_ptr(p->buf);
	u32 shift;
	int err;

	if (p->reserved || p->hdr_len < 12 || p->hdr_len & 3 ||
	    p->len < p->hdr_len || p->len > NK_SRTP_MAX_LEN)
		return -EINVAL;
	BUILD_BUG_ON(12 + ALIGN(NK_SRTP_MAX_LEN + 4 + 9, 64) > PAGE_SIZE);
	/* The payload goes to a multiple of 16; hdr_len is a multiple of 4. */
	shift = -(u32)p->hdr_len & 15;

	if (lost)
		return -EIO;
	if (copy_from_user(out + shift, buf, p->hdr_len) ||
	    copy_from_user(in, buf + p->hdr_len, p->len - p->hdr_len))
		return -EFAULT;
	err = protect(s, p, shift);
	if (err)
		return err;
	if (copy_to_user(buf + p->hdr_len, out + shift + p->hdr_len,
			 p->len - p->hdr_len + NK_SRTP_TAG_LEN))
		return -EFAULT;
	return 0;
}

static long protect_batch(struct session *s, const void __user *arg)
{
	struct nk_srtp_packet p[NK_SRTP_MAX_BATCH];
	struct nk_srtp_batch b;
	int err = 0;
	u32 i;

	if (copy_from_user(&b, arg, sizeof(b)))
		return -EFAULT;
	if (b.reserved || !b.count || b.count > NK_SRTP_MAX_BATCH)
		return -EINVAL;
	if (copy_from_user(p, u64_to_user_ptr(b.packets), b.count * sizeof(p[0])))
		return -EFAULT;
	if (!s->keyed)
		return -ENOKEY;
	for (i = 0; i < b.count; i++) {
		/* Taken per packet, so that sessions take turns. */
		err = mutex_lock_interruptible(&engine_lock);
		if (err)
			break;
		err = protect_user(s, &p[i]);
		mutex_unlock(&engine_lock);
		if (err)
			break;
	}
	/* Not i ? i : err, which would turn err into a large positive long. */
	if (i)
		return i;
	return err;
}

static long set_key(struct session *s, const void __user *arg)
{
	u32 w[SHA1_WORKSPACE_WORDS];
	struct nk_srtp_key k;
	u8 pad[64];
	int err, i;

	err = -EFAULT;
	if (copy_from_user(&k, arg, sizeof(k)))
		goto out;
	err = -EINVAL;
	if (k.reserved)
		goto out;
	err = aes_expandkey(&s->aes, k.cipher_key, 16);
	if (err)
		goto out;
	memcpy(s->key, k.cipher_key, 16);
	for (i = 0; i < 64; i++)
		pad[i] = 0x36 ^ (i < 20 ? k.auth_key[i] : 0);
	sha1_init(s->inner);
	sha1_transform(s->inner, pad, w);
	for (i = 0; i < 64; i++)
		pad[i] = 0x5c ^ (i < 20 ? k.auth_key[i] : 0);
	sha1_init(s->outer);
	sha1_transform(s->outer, pad, w);
	s->keyed = true;
out:
	memzero_explicit(&k, sizeof(k));
	memzero_explicit(pad, sizeof(pad));
	memzero_explicit(w, sizeof(w));
	return err;
}

static long nk_srtp_ioctl(struct file *f, unsigned int cmd, unsigned long arg)
{
	struct session *s = f->private_data;
	long ret;

	ret = mutex_lock_interruptible(&s->lock);
	if (ret)
		return ret;
	switch (cmd) {
	case NK_SRTP_SET_KEY:
		ret = set_key(s, (void __user *)arg);
		break;
	case NK_SRTP_PROTECT:
		ret = protect_batch(s, (void __user *)arg);
		break;
	default:
		ret = -ENOTTY;
	}
	mutex_unlock(&s->lock);
	return ret;
}

static int nk_srtp_open(struct inode *inode, struct file *f)
{
	struct session *s = kzalloc(sizeof(*s), GFP_KERNEL);

	if (!s)
		return -ENOMEM;
	mutex_init(&s->lock);
	f->private_data = s;
	return 0;
}

static int nk_srtp_release(struct inode *inode, struct file *f)
{
	kfree_sensitive(f->private_data);
	return 0;
}

static const struct file_operations nk_srtp_fops = {
	.owner = THIS_MODULE,
	.open = nk_srtp_open,
	.release = nk_srtp_release,
	.unlocked_ioctl = nk_srtp_ioctl,
	.llseek = noop_llseek,
};

static struct miscdevice nk_srtp_misc = {
	.minor = MISC_DYNAMIC_MINOR,
	.name = "nk-srtp",
	.fops = &nk_srtp_fops,
	.mode = 0600,
};

static void engine_free(void)
{
	/* A lost engine pins the module, so this never frees its buffers. */
	buf_free(desc, desc_dma);
	buf_free(in, in_dma);
	buf_free(out, out_dma);
	if (regs)
		iounmap(regs);
	platform_device_unregister(pdev);
}

static int __init nk_srtp_init(void)
{
	struct platform_device_info info = {
		.name = "nk-srtp", .id = PLATFORM_DEVID_NONE,
		.dma_mask = DMA_BIT_MASK(32),
	};
	int err;

	pdev = platform_device_register_full(&info);
	if (IS_ERR(pdev))
		return PTR_ERR(pdev);
	err = dma_set_mask_and_coherent(&pdev->dev, DMA_BIT_MASK(32));
	if (err)
		goto out;
	err = -ENOMEM;
	regs = ioremap(ENGINE_BASE, 0x1000);
	desc = buf_alloc(&desc_dma);
	in = buf_alloc(&in_dma);
	out = buf_alloc(&out_dma);
	if (!regs || !desc || !in || !out)
		goto out;
	err = -EBUSY;
	if (readl(regs + REG_CTRL) & 1) {
		pr_err("nk_srtp: the engine is in use by something else\n");
		goto out;
	}
	saved_mask = readl(regs + REG_MASK);
	err = misc_register(&nk_srtp_misc);
	if (err)
		goto out;
	pr_info("nk_srtp: ready\n");
	return 0;
out:
	engine_free();
	return err;
}

static void __exit nk_srtp_exit(void)
{
	misc_deregister(&nk_srtp_misc);
	writel(0, regs + REG_CTRL);
	writel(7, regs + REG_STATUS);
	writel(saved_mask, regs + REG_MASK);
	engine_free();
}

module_init(nk_srtp_init);
module_exit(nk_srtp_exit);
MODULE_LICENSE("GPL");
MODULE_DESCRIPTION("SRTP protection on the SG2002 crypto engine");
