/*
 * The per-row work of vf_tonemap_protoflix.c, built once per vector width:
 * generic code (8 lanes, SSE2 or NEON), AVX2 (8 lanes) and AVX-512 (16 lanes).
 * Included with these defined:
 *   VF, VI, VU16, VHALF   float, int32, uint16 vectors of LANES lanes, and a
 *                         float vector of LANES / 2 lanes
 *   LANES                 8 or 16
 *   DUPLO(v), DUPHI(v)    each of the low, high half's lanes twice, in order
 *   EVEN(v), ODD(v)       the even, odd lanes, as a VHALF
 *   JOIN(a, b)            two VHALF, end to end
 *   FUNC(name), TARGET, GATHER1(table, i), GATHER3(table, i, j, k, &x, &y,
 *   &z), DIV(a, b), MINF(a, b), MAXF(a, b), PUTN(dst, vi), and optionally
 *   OETF_CALC(v), the gamma computed instead of read from the table.
 *
 * This file is part of FFmpeg.
 *
 * FFmpeg is free software; you can redistribute it and/or
 * modify it under the terms of the GNU Lesser General Public
 * License as published by the Free Software Foundation; either
 * version 2.1 of the License, or (at your option) any later version.
 *
 * FFmpeg is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the GNU
 * Lesser General Public License for more details.
 *
 * You should have received a copy of the GNU Lesser General Public
 * License along with FFmpeg; if not, write to the Free Software
 * Foundation, Inc., 51 Franklin Street, Fifth Floor, Boston, MA 02110-1301 USA
 */

TARGET static av_always_inline VF FUNC(tmax)(VF a, VF b)
{
    return MAXF(a, b);
}

TARGET static av_always_inline VF FUNC(tclamp)(VF x, float lo, float hi)
{
    const VF l = (VF){ 0 } + lo, h = (VF){ 0 } + hi;
    return MINF(MAXF(x, l), h);
}

/* Index of a PQ code value in [0, 1] in the PQ table (linear light, 1 =
 * 100 nits), 13 bits by direct index: finer than the 12 bits PQ was designed
 * for, for one load from a table that stays in the first-level cache. */
TARGET static av_always_inline VI FUNC(pq_index)(VF v)
{
    return __builtin_convertvector(FUNC(tclamp)(v, 0, 1) * (float)PQ_STEPS + 0.5f, VI);
}

/* Index of HLG scene luminance in [0, 1] in the OOTF table. */
TARGET static av_always_inline VI FUNC(ootf_index)(VF v)
{
    return __builtin_convertvector(FUNC(tclamp)(v, 0, 1) * (float)OOTF_STEPS + 0.5f, VI);
}

/* Index of linear light in [0, 1] in the gamma table, by direct index over
 * 65536 steps: half a level of 8-bit output at worst, in the deepest
 * shadows. */
TARGET static av_always_inline VI FUNC(oetf_index)(VF v)
{
    return __builtin_convertvector(FUNC(tclamp)(v, 0, 1) * (float)OETF_STEPS + 0.5f, VI);
}

/*
 * Dolby Vision: LANES pixels' codes, reshaped by the RPU one lane at a time
 * (each may fall in another piece of the curve), to L'M'S'.
 */
TARGET static av_always_inline void FUNC(dovi)(const TonemapProtoFlixContext *s, VF y, VF cb, VF cr,
                                               VF *lo, VF *mo, VF *so)
{
    const DoviMap *d = &s->dovi;
    /* Back to the codes, over 2^10, as the RPU's pivots are. */
    const VF x[3] = {
        FUNC(tclamp)((y * 876 + 64) * (1.0f / 1024), d->lo[0], d->hi[0]),
        FUNC(tclamp)((cb * 896 + 512) * (1.0f / 1024), d->lo[1], d->hi[1]),
        FUNC(tclamp)((cr * 896 + 512) * (1.0f / 1024), d->lo[2], d->hi[2]),
    };
    /* MMR's terms: x, y, z and their products. */
    const VF t[7] = { x[0], x[1], x[2], x[0] * x[1], x[0] * x[2], x[1] * x[2], x[0] * x[1] * x[2] };
    VF out[3];
    for (int c = 0; c < 3; c++) {
        /* Which piece each lane falls in: the inner pivots it reaches. */
        VI piece = (VI){ 0 };
        for (int i = 1; i < d->pieces[c]; i++)
            piece -= (VI)(x[c] >= d->pivot[c][i]);
        /* Every piece for all lanes, each lane keeping its own: a handful of
         * pieces, where picking coefficients lane by lane costs more. */
        VF r = (VF){ 0 };
        for (int i = 0; i < d->pieces[c]; i++) {
            VF ri;
            if (!d->method[c][i]) {
                ri = (d->poly[c][i][2] * x[c] + d->poly[c][i][1]) * x[c] + d->poly[c][i][0];
            } else {
                VF p[7];
                memcpy(p, t, sizeof(p));
                ri = (VF){ 0 } + d->mmr_const[c][i];
                for (int j = 0; j < d->mmr_order[c][i]; j++) {
                    for (int k = 0; k < 7; k++)
                        ri += d->mmr[c][i][j][k] * p[k];
                    for (int k = 0; k < 7; k++)
                        p[k] *= t[k];
                }
            }
            if (d->pieces[c] == 1) {
                r = ri;
            } else {
                const VI m = (VI)(piece == i);
                r = (VF)(((VI)ri & m) | ((VI)r & ~m));
            }
        }
        out[c] = FUNC(tclamp)(r, 0, 1);
    }
    const VF a = out[0], b = out[1], c = out[2];
    *lo = d->m[0][0] * a + d->m[0][1] * b + d->m[0][2] * c - d->off[0];
    *mo = d->m[1][0] * a + d->m[1][1] * b + d->m[1][2] * c - d->off[1];
    *so = d->m[2][0] * a + d->m[2][1] * b + d->m[2][2] * c - d->off[2];
}

/* Normalised luma and chroma of LANES pixels, to tone-mapped linear BT.709
 * RGB in [0, 1]. The gamma comes after, for a whole block at once. mode is a
 * constant where this is inlined: the PQ path is the code it was without it. */
TARGET static av_always_inline void FUNC(map)(const TonemapProtoFlixContext *s, VF y, VF cb, VF cr,
                                              VF *ro, VF *go, VF *bo, const int mode)
{
    const VF tiny = (VF){ 0 } + 1e-6f;
    VF r, g, b;
    /* BT.2020 non-constant luminance, to R'G'B', then linear light: the
     * three channels' lookups in one run. */
    if (mode == MODE_DOVI) {
        /* Reshaped, to L'M'S', to linear LMS, to BT.2020 RGB. */
        VF l, m, s_;
        FUNC(dovi)(s, y, cb, cr, &l, &m, &s_);
        GATHER3(s->pq, FUNC(pq_index)(l), FUNC(pq_index)(m), FUNC(pq_index)(s_), &l, &m, &s_);
        const DoviMap *d = &s->dovi;
        r = d->lin[0][0] * l + d->lin[0][1] * m + d->lin[0][2] * s_;
        g = d->lin[1][0] * l + d->lin[1][1] * m + d->lin[1][2] * s_;
        b = d->lin[2][0] * l + d->lin[2][1] * m + d->lin[2][2] * s_;
        r = FUNC(tmax)(r, (VF){ 0 });
        g = FUNC(tmax)(g, (VF){ 0 });
        b = FUNC(tmax)(b, (VF){ 0 });
    } else if (mode == MODE_HLG) {
        const VI ri = FUNC(pq_index)(y + 1.4746f * cr), gi = FUNC(pq_index)(y - 0.164553f * cb - 0.571353f * cr),
                 bi = FUNC(pq_index)(y + 1.8814f * cb);
        /* Scene light, then the OOTF on its luminance: display light. */
        GATHER3(s->hlg, ri, gi, bi, &r, &g, &b);
        VF f = GATHER1(s->ootf, FUNC(ootf_index)(0.2627f * r + 0.6780f * g + 0.0593f * b));
        r *= f;
        g *= f;
        b *= f;
    } else {
        const VI ri = FUNC(pq_index)(y + 1.4746f * cr), gi = FUNC(pq_index)(y - 0.164553f * cb - 0.571353f * cr),
                 bi = FUNC(pq_index)(y + 1.8814f * cb);
        GATHER3(s->pq, ri, gi, bi, &r, &g, &b);
    }
    /* BT.2020 to BT.709 primaries. */
    VF R =  1.660491f * r - 0.587641f * g - 0.072850f * b;
    VF G = -0.124550f * r + 1.132900f * g - 0.008349f * b;
    VF B = -0.018151f * r - 0.100579f * g + 1.118730f * b;
    VF sig = FUNC(tmax)(FUNC(tmax)(R, G), FUNC(tmax)(B, tiny));
    /* hable(sig) / white / sig, in one division: cheaper than a lookup, whose
     * lanes must be taken out of the register and put back one by one. */
    const float a = 0.15f, b_ = 0.5f, c = 0.1f, d = 0.2f, e = 0.02f, f = 0.3f;
    VF num = sig * (a * sig + c * b_) + d * e;
    VF den = sig * (a * sig + b_) + d * f;
    VF k = DIV(num - (e / f) * den, den * s->white * sig);
    *ro = FUNC(tclamp)(R * k, 0, 1);
    *go = FUNC(tclamp)(G * k, 0, 1);
    *bo = FUNC(tclamp)(B * k, 0, 1);
}

/* Linear light in [0, 1] to gamma. */
TARGET static av_always_inline VF FUNC(gamma)(const TonemapProtoFlixContext *s, VF v)
{
#ifdef OETF_CALC
    return OETF_CALC(v);
#else
    return GATHER1(s->oetf, FUNC(oetf_index)(v));
#endif
}

/* 8-bit luma of LANES pixels, limited range. */
TARGET static av_always_inline void FUNC(put_luma)(uint8_t *dst, VF r, VF g, VF b)
{
    VF y = 16.5f + 219 * (0.2126f * r + 0.7152f * g + 0.0722f * b);
    PUTN(dst, __builtin_convertvector(y, VI));
}

/* Sum of each pair of neighbours: LANES lanes to LANES / 2. */
TARGET static av_always_inline VHALF FUNC(pairs)(VF v)
{
    return EVEN(v) + ODD(v);
}

/*
 * 2 * LANES pixels of two rows, under LANES chroma samples: luma as floats,
 * normalised; chroma spread under its two pixels. Mapped, written as luma,
 * and the chroma of each 2x2 block taken from the average of its colours, in
 * gamma, as a scaler would average the four outputs.
 */
TARGET static av_always_inline void FUNC(block)(const TonemapProtoFlixContext *s,
                                                const uint16_t *l0, const uint16_t *l1,
                                                const uint16_t *uc, const uint16_t *vc,
                                                uint8_t *o0, uint8_t *o1, uint8_t *ou, uint8_t *ov, const int mode)
{
    const float ys = 1.0f / 876, cs = 1.0f / 896;
    VU16 a, b, cu, cv;
    memcpy(&a, l0, sizeof(a));       memcpy(&b, l0 + LANES, sizeof(b));
    VF y0lo = (__builtin_convertvector(a, VF) - 64) * ys, y0hi = (__builtin_convertvector(b, VF) - 64) * ys;
    memcpy(&a, l1, sizeof(a));       memcpy(&b, l1 + LANES, sizeof(b));
    VF y1lo = (__builtin_convertvector(a, VF) - 64) * ys, y1hi = (__builtin_convertvector(b, VF) - 64) * ys;
    memcpy(&cu, uc, sizeof(cu));     memcpy(&cv, vc, sizeof(cv));
    VF cb = (__builtin_convertvector(cu, VF) - 512) * cs, cr = (__builtin_convertvector(cv, VF) - 512) * cs;
    VF cblo = DUPLO(cb), cbhi = DUPHI(cb), crlo = DUPLO(cr), crhi = DUPHI(cr);
    /* The block's linear light first, then its twelve gammas in one run:
     * independent of one another, they keep the processor busy, where each
     * one at the end of its own pixels' work waited on it (and, with AVX2's
     * 16 registers, spilled it). */
    VF c[3][4];
    VHALF sr[2], sg[2], sb[2];

    FUNC(map)(s, y0lo, cblo, crlo, &c[0][0], &c[1][0], &c[2][0], mode);
    FUNC(map)(s, y1lo, cblo, crlo, &c[0][1], &c[1][1], &c[2][1], mode);
    FUNC(map)(s, y0hi, cbhi, crhi, &c[0][2], &c[1][2], &c[2][2], mode);
    FUNC(map)(s, y1hi, cbhi, crhi, &c[0][3], &c[1][3], &c[2][3], mode);
    for (int ch = 0; ch < 3; ch++)
        for (int q = 0; q < 4; q++)
            c[ch][q] = FUNC(gamma)(s, c[ch][q]);

    FUNC(put_luma)(o0, c[0][0], c[1][0], c[2][0]);
    FUNC(put_luma)(o1, c[0][1], c[1][1], c[2][1]);
    FUNC(put_luma)(o0 + LANES, c[0][2], c[1][2], c[2][2]);
    FUNC(put_luma)(o1 + LANES, c[0][3], c[1][3], c[2][3]);
    sr[0] = FUNC(pairs)(c[0][0] + c[0][1]); sg[0] = FUNC(pairs)(c[1][0] + c[1][1]); sb[0] = FUNC(pairs)(c[2][0] + c[2][1]);
    sr[1] = FUNC(pairs)(c[0][2] + c[0][3]); sg[1] = FUNC(pairs)(c[1][2] + c[1][3]); sb[1] = FUNC(pairs)(c[2][2] + c[2][3]);

    VF mr = 0.25f * JOIN(sr[0], sr[1]);
    VF mg = 0.25f * JOIN(sg[0], sg[1]);
    VF mb = 0.25f * JOIN(sb[0], sb[1]);
    VF yl = 0.2126f * mr + 0.7152f * mg + 0.0722f * mb;
    VF ub = 128.5f + (224 / 1.8556f) * (mb - yl);
    VF vr = 128.5f + (224 / 1.5748f) * (mr - yl);
    PUTN(ou, __builtin_convertvector(FUNC(tclamp)(ub, 16, 240.99f), VI));
    PUTN(ov, __builtin_convertvector(FUNC(tclamp)(vr, 16, 240.99f), VI));
}

/* The even, odd lanes of two VU16 end to end: P010's chroma pairs split. */
#if LANES == 4
#define U16EVEN(a, b) __builtin_shufflevector(a, b, 0, 2, 4, 6)
#define U16ODD(a, b) __builtin_shufflevector(a, b, 1, 3, 5, 7)
#elif LANES == 8
#define U16EVEN(a, b) __builtin_shufflevector(a, b, 0, 2, 4, 6, 8, 10, 12, 14)
#define U16ODD(a, b) __builtin_shufflevector(a, b, 1, 3, 5, 7, 9, 11, 13, 15)
#else
#define U16EVEN(a, b) __builtin_shufflevector(a, b, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18, 20, 22, 24, 26, 28, 30)
#define U16ODD(a, b) __builtin_shufflevector(a, b, 1, 3, 5, 7, 9, 11, 13, 15, 17, 19, 21, 23, 25, 27, 29, 31)
#endif

/*
 * One pair of rows. Whole groups of 2 * LANES pixels are read and written in
 * place; the end of the row goes through small padded copies.
 */
TARGET static av_always_inline void FUNC(rows)(const TonemapProtoFlixContext *s, const AVFrame *in, AVFrame *out, int cy,
                                               const int mode)
{
    const int w = in->width, cw = (w + 1) >> 1;
    const int semi = in->format == AV_PIX_FMT_P010;
    const int y0 = cy * 2, y1 = FFMIN(y0 + 1, in->height - 1);
    const uint16_t *l0 = (const uint16_t *)(in->data[0] + y0 * in->linesize[0]);
    const uint16_t *l1 = (const uint16_t *)(in->data[0] + y1 * in->linesize[0]);
    const uint16_t *u = (const uint16_t *)(in->data[1] + cy * in->linesize[1]);
    const uint16_t *v = semi ? NULL : (const uint16_t *)(in->data[2] + cy * in->linesize[2]);
    uint8_t *o0 = out->data[0] + y0 * out->linesize[0];
    uint8_t *o1 = out->data[0] + y1 * out->linesize[0];
    uint8_t *ou = out->data[1] + cy * out->linesize[1];
    uint8_t *ov = out->data[2] + cy * out->linesize[2];
    /* P010 keeps its samples in the high bits, and chroma interleaved. */
    uint16_t t0[2 * LANES], t1[2 * LANES], tu[LANES], tv[LANES];
    uint8_t q0[2 * LANES], q1[2 * LANES], qu[LANES], qv[LANES];

    for (int c = 0; c < cw; c += LANES) {
        const int x = 2 * c, whole = c + LANES <= cw && x + 2 * LANES <= w;
        const uint16_t *p0 = l0 + x, *p1 = l1 + x, *pu, *pv;
        if (semi && whole) {
            /* The common case of P010 (the G2D's, the cards'), in vectors:
             * shifts, and the chroma pairs split. 10 % faster in AVX-512
             * than lane by lane (measured, 2026-11-12). */
            VU16 a, b, e, o;
            memcpy(&a, l0 + x, sizeof(a)); memcpy(&b, l0 + x + LANES, sizeof(b));
            a = a >> 6; b = b >> 6;
            memcpy(t0, &a, sizeof(a)); memcpy(t0 + LANES, &b, sizeof(b));
            memcpy(&a, l1 + x, sizeof(a)); memcpy(&b, l1 + x + LANES, sizeof(b));
            a = a >> 6; b = b >> 6;
            memcpy(t1, &a, sizeof(a)); memcpy(t1 + LANES, &b, sizeof(b));
            memcpy(&a, u + 2 * c, sizeof(a)); memcpy(&b, u + 2 * c + LANES, sizeof(b));
            e = U16EVEN(a, b) >> 6; o = U16ODD(a, b) >> 6;
            memcpy(tu, &e, sizeof(e)); memcpy(tv, &o, sizeof(o));
            p0 = t0; p1 = t1; pu = tu; pv = tv;
        } else if (semi || !whole) {
            for (int k = 0; k < 2 * LANES; k++) {
                const int xi = FFMIN(x + k, w - 1);
                t0[k] = semi ? l0[xi] >> 6 : l0[xi];
                t1[k] = semi ? l1[xi] >> 6 : l1[xi];
            }
            for (int k = 0; k < LANES; k++) {
                const int ci = FFMIN(c + k, cw - 1);
                tu[k] = semi ? u[2 * ci] >> 6 : u[ci];
                tv[k] = semi ? u[2 * ci + 1] >> 6 : v[ci];
            }
            p0 = t0; p1 = t1; pu = tu; pv = tv;
        } else {
            pu = u + c; pv = v + c;
        }
        if (whole) {
            FUNC(block)(s, p0, p1, pu, pv, o0 + x, o1 + x, ou + c, ov + c, mode);
        } else {
            FUNC(block)(s, p0, p1, pu, pv, q0, q1, qu, qv, mode);
            memcpy(o0 + x, q0, w - x);
            if (y1 != y0)
                memcpy(o1 + x, q1, w - x);
            memcpy(ou + c, qu, cw - c);
            memcpy(ov + c, qv, cw - c);
        }
    }
}

/* One pair of rows, PQ, HLG or Dolby Vision: each built apart, the choice made once. */
TARGET static void FUNC(tonemap_rows)(const TonemapProtoFlixContext *s, const AVFrame *in, AVFrame *out, int cy)
{
    if (s->is_dovi)
        FUNC(rows)(s, in, out, cy, MODE_DOVI);
    else if (s->is_hlg)
        FUNC(rows)(s, in, out, cy, MODE_HLG);
    else
        FUNC(rows)(s, in, out, cy, MODE_PQ);
}

#undef U16EVEN
#undef U16ODD
