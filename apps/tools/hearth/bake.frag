#version 300 es
// The hearth, path traced once on a computer: what the TV then only relights. Nothing here runs on the TV.
precision highp float;
precision highp int;
#define NOEL 0   // 1 with ?noel: the same hearth, dressed for Christmas
uniform vec2 uSize;
uniform uint uSample;
layout(location = 0) out vec4 oLight;   // light received from the foot of the flames: left, middle, right; from the embers
layout(location = 1) out vec4 oHigh;    // from the height of the flames: left, middle, right; from the string of small lamps
layout(location = 2) out vec4 oAlbedo;  // colour of the surface, and how much it glows by itself
layout(location = 3) out vec4 oMask;    // a small lamp, polish of the hearth stone, distance, 1

/* Random numbers and noise */
uvec4 seed;
void nextSeed() { seed = seed * 1664525u + 1013904223u; seed.x += seed.y * seed.w; seed.y += seed.z * seed.x; seed.z += seed.x * seed.y; seed.w += seed.y * seed.z; seed ^= seed >> 16u; seed.x += seed.y * seed.w; seed.y += seed.z * seed.x; seed.z += seed.x * seed.y; seed.w += seed.y * seed.z; }
float rnd() { nextSeed(); return float(seed.x >> 8u) / 16777216.0; }
float h1(vec3 p) { uvec3 q = uvec3(ivec3(floor(p)) + 32768); q *= uvec3(1597334673u, 3812015801u, 2798796415u); uint n = (q.x ^ q.y ^ q.z) * 1597334673u; n ^= n >> 15u; n *= 2246822519u; return float(n >> 8u) / 16777216.0; }
vec3 h3(vec3 p) { return vec3(h1(p), h1(p + 71.0), h1(p + 137.0)); }
float noise(vec3 p) {
    vec3 i = floor(p), f = p - i; f = f * f * f * (f * (f * 6.0 - 15.0) + 10.0);
    return mix(mix(mix(h1(i), h1(i + vec3(1,0,0)), f.x), mix(h1(i + vec3(0,1,0)), h1(i + vec3(1,1,0)), f.x), f.y),
               mix(mix(h1(i + vec3(0,0,1)), h1(i + vec3(1,0,1)), f.x), mix(h1(i + vec3(0,1,1)), h1(i + vec3(1,1,1)), f.x), f.y), f.z);
}
float fbm(vec3 p) { float a = 0.5, s = 0.0; for (int i = 0; i < 5; i++) { s += a * noise(p); p = p * 2.03 + 17.1; a *= 0.5; } return s; }
/* Nearest cell, distance to its edge, and the cell's own number */
vec3 cells(vec3 p) {
    vec3 i = floor(p), f = p - i; float d1 = 9.0, d2 = 9.0; float id = 0.0;
    for (int z = -1; z <= 1; z++) for (int y = -1; y <= 1; y++) for (int x = -1; x <= 1; x++) {
        vec3 g = vec3(x, y, z); vec3 r = g + h3(i + g) - f; float d = dot(r, r);
        if (d < d1) { d2 = d1; d1 = d; id = h1(i + g + 9.0); } else if (d < d2) d2 = d;
    }
    return vec3(sqrt(d1), sqrt(d2) - sqrt(d1), id);
}

/* The scene, in metres: x to the right, y up, z towards the room. The wall's face is at z = 0. */
const float HALF = 1.02;
float archTop(float x) { return 1.20 - 0.16 * (x * x) / (HALF * HALF); }
float opening(vec2 p) { return max(abs(p.x) - HALF, (p.y - archTop(p.x)) * 0.96); }

/* The stones of the wall: distance to the nearest joint, and the stone's number */
vec2 stones(vec2 p) {
    float o = opening(p);
    if (p.y > 0.93 && o < 0.33) {                              // the arch's wedge stones
        vec2 c = p - vec2(0.0, -2.05); float a = atan(c.x, c.y) * 17.5 + 0.5; float n = floor(a);
        float j = min(fract(a), 1.0 - fract(a)) / 17.5 * length(c);
        return vec2(min(j, abs(0.33 - o)), n + 300.0);
    }
    float row = p.y / 0.305 + 0.12; float r = floor(row);
    float w = 0.52 + 0.22 * h1(vec3(r, 4.0, 1.0));
    float c = p.x / w + h1(vec3(r, 9.0, 2.0)) * 3.0;
    c += 0.16 * sin(floor(c) * 2.4 + r);
    float n = floor(c);
    float jy = min(fract(row), 1.0 - fract(row)) * 0.305, jx = min(fract(c), 1.0 - fract(c)) * w;
    float j = min(jy, jx);
    if (p.y > 0.93) j = min(j, abs(o - 0.33));
    return vec2(j, n * 13.0 + r * 57.0);
}
float wallRelief(vec2 p, out float id) {
    vec2 q = p + 0.014 * (vec2(noise(vec3(p * 9.0, 1.0)), noise(vec3(p * 9.0, 5.0))) - 0.5);
    vec2 s = stones(q); id = s.y;
    float edge = smoothstep(-0.004, 0.034, s.x + 0.016 * (fbm(vec3(p * 14.0, 4.0)) - 0.5));
    float body = 0.030 * h1(vec3(s.y, 3.0, 3.0)) + 0.034 * fbm(vec3(p * 5.0, s.y)) + 0.011 * fbm(vec3(p * 24.0, s.y)) + 0.004 * noise(vec3(p * 95.0, 2.0));
    // Dressed smooth where the opening is cut.
    float cut = smoothstep(0.0, 0.07, opening(p));
    return mix(-0.012, edge * 0.010 + body * (0.45 + 0.55 * edge) - 0.03, cut);
}
/* Bricks of the firebox: u along the wall, y up */
vec2 bricks(vec2 p) {
    float row = p.y / 0.074; float r = floor(row);
    float c = p.x / 0.225 + 0.5 * mod(r, 2.0); float n = floor(c);
    return vec2(min(min(fract(row), 1.0 - fract(row)) * 0.074, min(fract(c), 1.0 - fract(c)) * 0.225), n * 7.0 + r * 31.0);
}
float brickRelief(vec2 p, float k) {
    vec2 s = bricks(p + 0.010 * (vec2(fbm(vec3(p * 17.0, k)), fbm(vec3(p * 17.0, k + 9.0))) - 0.5));
    float chip = 0.7 * smoothstep(0.55, 0.75, fbm(vec3(p * 13.0, k + 4.0)));
    return smoothstep(0.001, 0.017, s.x) * (0.007 + 0.009 * h1(vec3(s.y, k, 1.0))) * (1.0 - chip) + 0.013 * fbm(vec3(p * 30.0, k));
}

struct Log { vec3 a, b; float r, burn; };
Log logAt(int i) {
    if (i == 0) return Log(vec3(-0.80, 0.235, -0.53), vec3(0.76, 0.250, -0.50), 0.132, 0.95);
    if (i == 1) return Log(vec3(-0.70, 0.215, -0.20), vec3(0.79, 0.205, -0.25), 0.108, 0.75);
    if (i == 2) return Log(vec3(-0.60, 0.385, -0.27), vec3(0.46, 0.500, -0.46), 0.098, 0.85);
    if (i == 3) return Log(vec3(0.08, 0.330, -0.16), vec3(0.72, 0.500, -0.50), 0.062, 0.80);
    return Log(vec3(-0.80, 0.330, -0.44), vec3(-0.14, 0.560, -0.34), 0.050, 0.90);
}
vec4 gLog; // along the log, char, depth of the cracks, on a cut end
float logDist(vec3 p, int i, bool fine) {
    Log l = logAt(i); vec3 ba = l.b - l.a; float len = length(ba); vec3 w = ba / len;
    float u = dot(p - l.a, w); vec3 c = l.a + w * u;
    vec3 U = normalize(cross(w, vec3(0, 1, 0))), V = cross(U, w);
    // A branch is never straight, nor round.
    float t = clamp(u / len, 0.0, 1.0);
    c += (U * (noise(vec3(u * 3.1, float(i), 1.0)) - 0.5) + V * (noise(vec3(u * 3.1, float(i), 7.0)) - 0.5)) * 0.055 * sin(t * 3.14159);
    vec3 q = p - c; q -= w * dot(q, w); float r = length(q);
    float side = r - l.r * (1.0 + 0.13 * (noise(vec3(vec2(dot(q, U), dot(q, V)) / l.r * 0.9, u * 2.0 + float(i) * 5.0)) - 0.5) - 0.07 * t);
    float cap = max(-u, u - len);
    float d = length(max(vec2(side, cap) + 0.007, 0.0)) + min(max(side, cap) + 0.007, 0.0) - 0.007;
    if (!fine || d > 0.045) return d * 0.8 - (fine ? 0.0 : 0.012);
    vec3 n = q / max(r, 1e-4); float a = atan(dot(n, V), dot(n, U));
    vec2 m = vec2(dot(n, U), dot(n, V)); vec3 loc = vec3(dot(q, U), dot(q, V), u);
    // Charred where the fire bites: the middle, and the sides turned to it.
    float burn = clamp(l.burn * (1.15 - 1.7 * abs(t - 0.5)) + 0.7 * (fbm(loc * 6.0 + float(i) * 11.0) - 0.5), 0.0, 1.0);
    burn = smoothstep(0.25, 0.75, burn);
    float onEnd = smoothstep(-0.006, 0.0, cap) * smoothstep(0.0, -0.01, side);
    // Bark: long plates split along the wood.
    vec3 bp = vec3(m * l.r * 21.0, u * 5.5); bp += 0.7 * vec3(noise(bp * 1.7), noise(bp * 1.7 + 9.0), 0.0);
    vec3 bark = cells(bp); float plates = smoothstep(0.02, 0.32, bark.y);
    // Charcoal: small blocks, shrunk apart.
    vec3 cp = vec3(m * l.r * 34.0, u * 7.0); cp += 1.3 * vec3(fbm(cp * 0.9), fbm(cp * 0.9 + 31.0), fbm(cp * 0.9 + 67.0));
    float splits = abs(2.0 * noise(cp) - 1.0);
    vec3 cq = vec3(m * l.r * 11.0, u * 38.0) + 1.6 * vec3(fbm(cp * 0.7 + 5.0), 0.0, fbm(cp * 0.6 + 13.0));
    float cross_ = abs(2.0 * noise(cq) - 1.0) + 0.35 * noise(cp * 0.7 + 3.0);
    float blocks = smoothstep(0.0, 0.16, splits) * smoothstep(0.02, 0.22, cross_);
    float relief = mix(plates * 0.017 + 0.007 * fbm(loc * 60.0), blocks * 0.013 + 0.003 * noise(loc * 120.0), burn);
    float rings = 0.0025 * sin(r * 620.0 + 6.0 * noise(loc * 30.0)) - 0.012 * smoothstep(0.05, 0.0, abs(fract(a * 1.1 + noise(vec3(r * 30.0, float(i), 0.0)) * 0.25) - 0.5)) * smoothstep(0.0, l.r, r);
    relief = mix(relief, 0.012 + rings, onEnd);
    gLog = vec4(u, burn, mix(1.0 - plates, 1.0 - blocks, burn), onEnd);
    return (d + 0.012 - relief) * 0.6;
}
vec3 gBed; // the coal's number, how much bed there is, distance to the coal's edge
float bedDist(vec3 p, bool fine) {
    vec2 e = (p.xz - vec2(0.0, -0.31)) / vec2(0.90, 0.40);
    float m = 0.115 * exp(-dot(e, e) * 1.6) + 0.018 * noise(vec3(p.xz * 7.0, 3.0));
    float d = p.y - m;
    if (!fine || d > 0.07) return d * 0.7 - 0.02;
    vec3 c = cells(vec3(p.x * 21.0, p.y * 21.0, p.z * 21.0) + 0.6 * noise(p * 30.0));
    float here = exp(-dot(e, e) * 1.1);
    float lump = (smoothstep(0.0, 0.30, c.y) * 0.030 + smoothstep(0.85, 0.1, c.x) * 0.014 + 0.012 * c.z) * here;   // broken coals, not pebbles
    gBed = vec3(c.z, here, c.y);
    return (d - lump - 0.009 * fbm(p * 55.0) * here) * 0.45;
}
float capsule(vec3 p, vec3 a, vec3 b, float r) { vec3 q = p - a, d = b - a; return length(q - d * clamp(dot(q, d) / dot(d, d), 0.0, 1.0)) - r; }
float iron(vec3 p) {
    p.x = abs(p.x) - 0.56;
    float d = capsule(p, vec3(0, 0.03, 0.03), vec3(0, 0.37, 0.03), 0.0145);
    d = min(d, length(p - vec3(0, 0.415, 0.03)) - 0.040);
    d = min(d, length((p - vec3(0, 0.366, 0.03)) * vec3(1, 2.2, 1)) / 1.6 - 0.018);
    d = min(d, length((p - vec3(0, 0.200, 0.03)) * vec3(1, 1.6, 1)) / 1.4 - 0.019);
    d = min(d, capsule(p, vec3(0, 0.082, 0.03), vec3(0, 0.082, -0.62), 0.0135));
    vec3 q = vec3(abs(p.x), p.y, p.z);
    d = min(d, capsule(q, vec3(0, 0.085, 0.03), vec3(0.075, 0.045, 0.035), 0.0135));
    d = min(d, capsule(q, vec3(0.075, 0.045, 0.035), vec3(0.092, 0.008, 0.04), 0.0125));
    return d;
}

#if NOEL
/* Christmas: a fir garland along the arch with small lamps and glass balls; two parcels, two balls and a cone on the stone. */
const float GREEN = 7.0, LAMP = 8.0, BALL = 9.0, GIFT = 6.3, CONE = 6.6, AXIS = 0.066, REACH = 1.34, EVERY = 0.112;
vec3 gCol; float gShine;
vec3 along(vec3 p) {                                            // along the garland, away from the opening, to the room
    float side = abs(p.x) - HALF, top = (p.y - archTop(p.x)) * 0.96;
    return vec3(top > side ? p.x : sign(p.x) * (HALF + AXIS + archTop(HALF) + AXIS - p.y), max(side, top) - AXIS, p.z - 0.075);
}
vec3 onAxis(float s) { return abs(s) < HALF + AXIS ? vec3(s, archTop(s) + AXIS / 0.96, 0.075) : vec3(sign(s) * (HALF + AXIS), archTop(HALF) + AXIS - (abs(s) - HALF - AXIS), 0.075); }
vec3 lampAt(float k) {
    float s = clamp((k + 0.45 * (h1(vec3(k, 3, 1)) - 0.5)) * EVERY, -REACH, REACH), a = 1.1 * (h1(vec3(k, 7, 2)) - 0.5) + 0.25; vec3 c = onAxis(s);
    vec3 out_ = abs(s) < HALF + AXIS ? vec3(0, 1, 0) : vec3(sign(s), 0, 0);
    return c + (out_ * sin(a) + vec3(0, 0, 1) * cos(a)) * 0.096 * (1.0 - 0.60 * smoothstep(-0.20, -0.03, abs(s) - REACH));
}
float firDist(vec3 p) {
    vec3 g = along(p); float r = length(g.yz), end = abs(g.x) - REACH; float far_ = max(r - 0.135, end - 0.05);
    if (far_ > 0.03) return far_;
    const float dir = 1.0;   // all one way, as they are wound: no seam in the middle
    float a = atan(g.y, g.z), d = max(r - 0.012, end); gCol = vec3(0.05, 0.035, 0.02);
    for (int ring = 0; ring < 2; ring++) for (int o = -1; o <= 1; o++) {
        // One twig: it leaves the stem and leans towards the garland's end.
        float step_ = 0.030, sIn = g.x - dir * r * (0.75 + 0.5 * float(ring)), i = floor(sIn / step_ + 0.5) + float(o);
        float arms = 7.0, turn = h1(vec3(i, float(ring), 5.0)), at = (a / 6.28318 + turn) * arms, j = floor(at); float da = (fract(at) - 0.5) / arms * 6.28318;
        float big = h1(vec3(i, mod(j, arms), float(ring) + 1.0)), len = (0.068 + 0.058 * big) * (1.0 - 0.80 * smoothstep(-0.12, 0.03, end + 0.07 * (big - 0.5)));   // thinner to its ends
        float q1 = r * da + 0.010 * sin(r * 55.0 + big * 20.0), q2 = (sIn - i * step_ + 0.010 * (big - 0.5)) * 0.72;
        float rho = length(vec2(q1, q2)), phi = atan(q1, q2) / 6.28318 * 7.0 + big, reach = 0.025 * smoothstep(len + 0.016, len - 0.030, r) * smoothstep(0.0, 0.03, r);
        float t = (r * 1.35 - rho * 0.95) / 0.0112 + 0.5 * mod(floor(phi), 2.0);
        float needle = length(vec2((fract(t) - 0.5) * 0.0112 * 0.8, (fract(phi) - 0.5) / 7.0 * 6.28318 * rho)) - 0.0014;
        float n = max(max(needle, rho - reach), r - len), twig = max(rho - 0.0018, r - len);
        if (n < d) { d = n; gCol = mix(vec3(0.030, 0.088, 0.036), vec3(0.082, 0.165, 0.066), smoothstep(0.004, 0.018, rho) * (0.4 + 0.6 * big)); }
        if (twig < d) { d = twig; gCol = vec3(0.10, 0.06, 0.035); }
    }
    return max(d, end - 0.06) * 0.42;
}
vec3 turned(vec3 p, float a) { float c = cos(a), s = sin(a); return vec3(c * p.x - s * p.z, p.y, s * p.x + c * p.z); }
float boxDist(vec3 q, vec3 h, float r) { vec3 e = abs(q) - h + r; return length(max(e, 0.0)) + min(max(e.x, max(e.y, e.z)), 0.0) - r; }
float giftDist(vec3 p, vec3 at, float a, vec3 h, vec3 paper, vec3 band) {
    vec3 q = turned(p - at, a); float ribbon = min(abs(q.x + 0.012), abs(q.z)), d = boxDist(q, h, 0.004) - 0.0022 * smoothstep(0.0125, 0.0105, ribbon) - 0.0012 * noise(q * vec3(40, 9, 40));
    vec3 c = ribbon < 0.0115 ? band : paper * (0.85 + 0.3 * step(0.5, fract((q.x + q.y + q.z) * 22.0)));
    vec3 b = q - vec3(-0.012, h.y + 0.016, 0.0); b.x = abs(b.x) - 0.024; b = vec3(b.x * 0.9 + b.y * 0.35, b.y * 0.9 - b.x * 0.35, b.z);     // the bow, two loops
    float loop_ = length(vec2(length(b.xy * vec2(0.75, 1.3)) - 0.017, max(abs(b.z) - 0.008, 0.0))) - 0.0022;
    if (loop_ < d) { d = loop_; c = band; }
    if (d < 0.004) { gCol = c; gShine = c == band ? 1.0 : 0.25; }
    return d * 0.8;
}
vec4 ballAt(int i) {
    float s = i == 0 ? -0.95 : i == 1 ? -0.60 : i == 2 ? -0.23 : i == 3 ? 0.14 : i == 4 ? 0.52 : 0.90;
    if (i < 6) return vec4(s, archTop(s) + 0.006 - 0.016 * float(i & 1), 0.118, i == 1 || i == 4 ? 0.046 : 0.037);
    return i == 6 ? vec4(-0.93, 0.032, 0.30, 0.047) : vec4(-0.815, 0.021, 0.36, 0.036);
}
vec2 decor(vec3 p) {
    vec2 best = vec2(9.0, GREEN); float o = opening(p.xy);
    if (p.z > -0.10 && p.z < 0.30 && o > -0.14 && o < 0.28 && p.y > 0.75) {
        best.x = firDist(p); float s = along(p).x, k = floor(s / EVERY + 0.5);
        for (int i = -1; i <= 1; i++) { float d = length((p - lampAt(clamp(k + float(i), -11.0, 11.0)))) - 0.0082; if (d < best.x) best = vec2(d, LAMP); }
    } else best.x = max(max(max(-0.10 - p.z, p.z - 0.30), max(-0.14 - o, o - 0.28)), 0.75 - p.y) + 0.02;
    for (int i = 0; i < 8; i++) {
        vec4 b = ballAt(i); vec3 q = p - b.xyz; float d = length(q) - b.w; float cap = max(length(q.xz) - 0.0085, abs(q.y - b.w - 0.003) - 0.007);
        if (min(d, cap) < best.x) { best = vec2(min(d, cap), BALL); gCol = cap < d || i == 1 || i == 3 || i == 5 || i == 7 ? vec3(0.80, 0.50, 0.16) : vec3(0.62, 0.030, 0.028); }
    }
    if (p.y < 0.35 && p.z > 0.05) {
        float d = min(giftDist(p, vec3(1.00, 0.066, 0.27), 0.42, vec3(0.108, 0.080, 0.085), vec3(0.42, 0.022, 0.025), vec3(0.74, 0.50, 0.20)), giftDist(p, vec3(0.80, 0.033, 0.39), -0.30, vec3(0.066, 0.046, 0.055), vec3(0.030, 0.115, 0.060), vec3(0.72, 0.62, 0.48)));
        if (d < best.x) best = vec2(d, GIFT);
        vec3 q = turned(p - vec3(-0.70, 0.022, 0.42), 0.5); float u = clamp(q.x / 0.052, -1.0, 1.0), w = length(q.yz), a = atan(q.y, q.z), body = 0.030 * sqrt(max(1.0 - u * u, 0.0)) * (1.0 - 0.28 * u);
        float n = q.x * 95.0, scale_ = fract(n + 0.0) , leaf = 0.5 + 0.5 * cos(a * 8.0 + floor(n) * 3.14159);
        float cone = (length(vec3(max(abs(q.x) - 0.050, 0.0), max(w - body - 0.007 * scale_ * leaf, 0.0), 0.0)) - 0.0008) * 0.5;
        if (cone < best.x) { best = vec2(cone, CONE); gCol = mix(vec3(0.10, 0.052, 0.028), vec3(0.34, 0.21, 0.12), scale_ * leaf); }
    }
    return best;
}
#endif

const float WALL = 1.0, BRICK = 2.0, SLAB = 3.0, BED = 4.0, IRON = 5.0, FLOOR = 6.0, LOGS = 10.0;
vec2 near(vec2 a, vec2 b) { return a.x < b.x ? a : b; }
vec2 map(vec3 p, bool fine) {
    // The wall with its opening, the stone edges worn round.
    float o = opening(p.xy) + (fine && abs(p.z) < 0.4 ? 0.010 * (fbm(vec3(p.xy * 9.0, p.z * 9.0)) - 0.5) : 0.0);
    float id, face = p.z;
    if (p.z < 0.10 && p.z > -0.12) face = p.z - (fine ? wallRelief(p.xy, id) : -0.012);
    vec2 inside = vec2(face, -o) ; float k = 0.022;
    float wall = min(max(inside.x + k, inside.y + k), 0.0) + length(max(inside + k, 0.0)) - k;
    if (p.z < -0.17) wall = max(wall, -(p.z + 0.17));
    vec2 r = vec2(wall * 0.7, WALL);
    // The firebox: splayed sides and a back, in brick.
    if (p.z < 0.12) {
        float depth = clamp(-p.z, 0.0, 0.9);
        float halfW = 1.07 - 0.24 * depth;
        float s = (halfW - abs(p.x)) * 0.97, b = p.z + 0.80 - 0.10 * smoothstep(0.7, 1.4, p.y);
        if (fine && s < 0.05) s -= brickRelief(vec2(p.z * 1.03, p.y), sign(p.x) + 3.0);
        if (fine && b < 0.05) b -= brickRelief(p.xy, 1.0);
        r = near(r, vec2(max(min(s, b), p.z - 0.0) * 0.7, BRICK));
        r = near(r, vec2(max(bedDist(p, fine), p.z), BED));
    }
    // The hearth stone comes forward into the room.
    vec3 q = p - vec3(0.0, -0.10, 0.02); float slabTop = fine && abs(p.y) < 0.03 ? 0.0035 * fbm(vec3(p.xz * 7.0, 1.0)) + 0.0012 * noise(vec3(p.xz * 60.0, 1.0)) : 0.0;
    vec3 e = abs(q) - vec3(1.62, 0.085 + slabTop, 0.66);
    if (fine) e += 0.010 * (noise(p * 14.0) - 0.5) * smoothstep(0.05, 0.0, abs(max(e.x, e.z)));
    r = near(r, vec2(length(max(e, 0.0)) + min(max(e.x, max(e.y, e.z)), 0.0) - 0.013, SLAB));
    r = near(r, vec2(p.y + 0.31, FLOOR));
#if NOEL
    if (fine && p.z > -0.12 && p.z < 1.0) r = near(r, decor(p));
#endif
    if (p.z < 0.2 && p.y < 0.6) {
        r = near(r, vec2(iron(p) * 0.9, IRON));
        for (int i = 0; i < 5; i++) r = near(r, vec2(logDist(p, i, fine), LOGS + float(i)));
    } else r.x = min(r.x, max(p.z - 0.2, p.y - 0.6) + 0.02);   // no step over the edge of what was left out: it cut holes in the iron
    return r;
}
/* Colour of a surface; w: how much it glows (cracks of the charcoal, embers of the bed). */
vec4 surface(vec3 p, vec3 n, float id) {
#if NOEL
    if (id > FLOOR && id < LOGS) { decor(p); return vec4(id == LAMP ? vec3(0.8) : id == GREEN ? gCol * (0.75 + 0.5 * noise(p * 60.0)) : gCol, 0.0); }
#endif
    if (id >= LOGS) {
        logDist(p, int(id - LOGS), true); vec4 g = gLog; Log l = logAt(int(id - LOGS));
        vec3 bark = mix(vec3(0.115, 0.072, 0.045), vec3(0.25, 0.185, 0.135), fbm(p * vec3(26, 26, 9)));
        vec3 wood = mix(vec3(0.40, 0.25, 0.13), vec3(0.24, 0.13, 0.06), noise(vec3(length(p.yz) * 90.0, 1.0, 1.0)));
        float ash = smoothstep(0.50, 0.75, fbm(p * 22.0 + 4.0)) * smoothstep(0.1, 0.8, n.y);
        vec3 coal = mix(vec3(0.030, 0.026, 0.025), vec3(0.42, 0.40, 0.38), ash * 0.85);
        vec3 c = mix(mix(bark, bark * 0.35, g.z), mix(wood, wood * 0.35, 0.0), g.w);
        c = mix(c, coal, g.y * mix(1.0, 0.85, g.w));
        // Glowing from below and inside: hottest in the cracks over the bed.
        float low = smoothstep(0.52, 0.12, p.y) * smoothstep(0.95, 0.25, abs(p.x));
        float lit = smoothstep(0.42, 0.66, fbm(p * 7.0 + 3.0) + 0.20 * low);        // here and there, not everywhere
        float hot = g.y * lit * smoothstep(0.70, 1.0, g.z) * (0.10 + 0.70 * low) * smoothstep(0.30, 0.60, fbm(p * 45.0)) + g.y * low * smoothstep(0.10, -0.9, n.y) * 1.25 * smoothstep(0.38, 0.68, fbm(p * vec3(34.0, 70.0, 70.0))) * (0.30 + 0.70 * smoothstep(0.25, 0.85, g.z));
        return vec4(c, clamp(hot, 0.0, 1.0));
    }
    if (id == WALL) {
        float s; wallRelief(p.xy, s); vec2 j = stones(p.xy + 0.014 * (vec2(noise(vec3(p.xy * 9.0, 1.0)), noise(vec3(p.xy * 9.0, 5.0))) - 0.5));
        vec3 c = mix(vec3(0.36, 0.315, 0.265), vec3(0.50, 0.43, 0.345), h1(vec3(s, 1, 8)));
        c = mix(c, vec3(0.33, 0.30, 0.285), 0.55 * h1(vec3(s, 5, 2)));
        c *= 0.72 + 0.5 * fbm(vec3(p.xy * 11.0, s)); c *= mix(0.80, 1.0, smoothstep(0.0, 0.02, j.x));
        float soot = smoothstep(0.30, 0.0, opening(p.xy)) * smoothstep(0.7, 1.25, p.y) * smoothstep(1.2, 0.2, abs(p.x));
        soot = max(soot * (0.55 + 0.6 * fbm(vec3(p.xy * 6.0, 2.0))), smoothstep(0.02, -0.03, p.z) * 0.80);
        return vec4(c * mix(1.0, 0.16, clamp(soot, 0.0, 1.0)), 0.0);
    }
    if (id == BRICK) {
        bool back = p.z < -0.64 && abs(n.z) > 0.4; vec2 u = back ? p.xy : vec2(p.z * 1.03, p.y); float k = back ? 1.0 : sign(p.x) + 3.0;
        vec2 b = bricks(u + 0.010 * (vec2(fbm(vec3(u * 17.0, k)), fbm(vec3(u * 17.0, k + 9.0))) - 0.5));
        vec3 c = mix(vec3(0.25, 0.135, 0.095), vec3(0.36, 0.22, 0.16), h1(vec3(b.y, k, 4))); c *= 0.7 + 0.6 * fbm(vec3(u * 38.0, k));
        c = mix(c * 0.75 + 0.03, c, smoothstep(0.002, 0.012, b.x));
        float soot = clamp(smoothstep(-0.10, 0.52, p.y + 0.75 * (fbm(vec3(p.xy * 5.0, 7.0)) - 0.5) - 0.42 * max(abs(p.x) - 0.35, 0.0)) + 0.30, 0.0, 1.0);
        return vec4(mix(c, vec3(0.032, 0.028, 0.026), soot * 0.94), 0.0);
    }
    if (id == SLAB) {
        vec3 c = mix(vec3(0.20, 0.18, 0.165), vec3(0.31, 0.275, 0.24), fbm(vec3(p.xz * 4.0, 1.0))) * (0.8 + 0.4 * noise(vec3(p.xz * 70.0, 2.0)));
        float ash = smoothstep(0.32, -0.05, p.z + 0.25 * fbm(vec3(p.xz * 5.0, 2.0))) * smoothstep(1.1, 0.5, abs(p.x));
        return vec4(mix(c, vec3(0.36, 0.34, 0.325), ash * 0.55), 0.0);
    }
    if (id == BED) {
        bedDist(p, true); vec3 c = mix(vec3(0.30, 0.285, 0.275), vec3(0.05, 0.045, 0.043), smoothstep(0.25, 0.7, h1(vec3(gBed.x * 991.0, 1, 1))) * gBed.y);
        float under = smoothstep(0.86, 0.2, length((p.xz - vec2(0.0, -0.30)) / vec2(0.84, 0.37)));
        // Glowing in the gaps and where the crust has broken; ash veils the tops.
        float crust = smoothstep(0.40, 0.60, fbm(p * 42.0) + 0.16 * (h1(vec3(gBed.x * 577.0, 2, 2)) - 0.5) + 0.10 * n.y), gap = smoothstep(0.24, 0.02, gBed.z);
        float hot = under * max(gap * 0.80, (1.0 - crust) * (0.25 + 0.75 * smoothstep(0.30, 0.90, gBed.x))) * (0.40 + 0.95 * fbm(p * 90.0));
        c = mix(c, vec3(0.40, 0.385, 0.37), 0.55 * smoothstep(0.5, 0.95, n.y) * smoothstep(0.45, 0.65, fbm(p * 60.0 + 9.0)));
        return vec4(c, clamp(hot * 1.2, 0.0, 1.0));
    }
    if (id == IRON) return vec4(vec3(0.115, 0.105, 0.098) * (0.8 + 0.5 * noise(p * 90.0)), 0.0);
    return vec4(0.13, 0.085, 0.055, 0.0) * (0.7 + 0.5 * fbm(vec3(p.x * 2.0, p.z * 14.0, 1.0)));
}

/* The lights, each a cloud of points: the foot of the flames, the bed, the height of the flames, the small lamps. */
float share; // how much one point stands for its whole light
vec3 lightAt(int i, vec3 p) {
    share = 1.0;
    vec3 u = vec3(rnd(), rnd(), rnd()); float z = u.x * 2.0 - 1.0, a = u.y * 6.28318, r = sqrt(1.0 - z * z);
    vec3 s = vec3(r * cos(a), z, r * sin(a)) * pow(u.z, 0.3333);
#if NOEL
    if (i == 7) {   // near the garland, the lamps at hand; further, any of them
        vec3 g = along(p); float close = step(length(g.yz), 0.30), k = close > 0.5 ? clamp(floor(g.x / EVERY + 0.5) + floor(rnd() * 5.0) - 2.0, -11.0, 11.0) : floor(rnd() * 23.0) - 11.0;
        share = close > 0.5 ? 5.0 / 23.0 * 2.2 : 2.2; return lampAt(k) + s * 0.030;
    }
#endif
    return i == 0 ? vec3(-0.40, 0.47, -0.36) + s * vec3(0.19, 0.15, 0.10) : i == 1 ? vec3(0.0, 0.52, -0.38) + s * vec3(0.20, 0.17, 0.11)
        : i == 2 ? vec3(0.40, 0.47, -0.37) + s * vec3(0.19, 0.15, 0.10) : i == 3 ? vec3(0.0, 0.155, -0.36) + s * vec3(0.62, 0.02, 0.24)
        : i == 4 ? vec3(-0.34, 0.86, -0.38) + s * vec3(0.15, 0.17, 0.09) : i == 5 ? vec3(0.0, 0.90, -0.40) + s * vec3(0.15, 0.19, 0.09) : vec3(0.34, 0.86, -0.38) + s * vec3(0.15, 0.17, 0.09);
}
vec3 around(vec3 n) { float a = rnd() * 6.28318, z = rnd() * 2.0 - 1.0, r = sqrt(1.0 - z * z); return normalize(n + 0.999 * vec3(r * cos(a), r * sin(a), z)); }

const int LIGHTS = 7 + NOEL;
const int GO = 0, SLOPE = 1, SHADOW = 2;

void main() {
    seed = uvec4(uvec2(gl_FragCoord.xy), uSample, uint(gl_FragCoord.x) * 7919u + uSample * 104729u); nextSeed(); nextSeed();
    vec2 j = vec2(rnd() + rnd(), rnd() + rnd()) - 1.0;
    vec2 uv = (gl_FragCoord.xy + j * 0.75 - uSize * 0.5) / uSize.y;
    vec3 ro = vec3(0.0, 0.80, 4.30), at = vec3(0.0, 0.565, 0.0); vec3 f = normalize(at - ro), r = normalize(cross(f, vec3(0, 1, 0))), up = cross(r, f);
    vec3 rd = normalize(f * 2.62 + r * uv.x + up * uv.y);
    oLight = vec4(0); oHigh = vec4(0); oAlbedo = vec4(0); oMask = vec4(0, 0, 9, 1);

    // One loop and one call to map() for the whole path: written with a function per ray, the shader took minutes to
    // compile (every call is inlined on Windows).
    vec3 o = ro, d = rd, p = ro, n = vec3(0), slope = vec3(0); float t = 0.001, far = 9.0, id = 0.0, gain = 0.0, w = 1.0;
    vec4 sum = vec4(0), sumHigh = vec4(0); float shine = 0.0, tight = 1.0, iron = 0.0; float outside = 0.0; vec3 first = vec3(0); int mode = GO, tap = 0, light = 0, bounce = 0, steps = 0; bool next = false;
    for (int i = 0; i < 4200; i++) {
        float e = 0.00055 * (bounce == 0 ? 2.6 : 1.4);
        vec3 k = 0.5773 * (2.0 * vec3((((tap + 3) >> 1) & 1), ((tap >> 1) & 1), (tap & 1)) - 1.0);
        vec3 q = mode == SLOPE ? p + k * e : o + d * t;
        vec2 m = map(q, true);
        next = false;
        if (mode == GO) {
#if NOEL
            float hit = 0.00035 * (m.y == GREEN ? 1.4 : 1.0 + t);   // needles are thinner than what is let go elsewhere
#else
            float hit = 0.00035 * (1.0 + t);
#endif
            if (m.x < hit) { p = q; id = m.y; mode = SLOPE; tap = 0; slope = vec3(0); }
            else {
                t += m.x; steps++;
                if (t > far || steps > (bounce == 0 ? 420 : 130)) {
                    // Out in the room, the light that went there comes back soft and faint.
                    if (bounce > 0 && t > far) { sum += w * 0.085 * vec4(1.0, 1.0, 1.0, 0.35) * smoothstep(-0.6, 1.0, d.z); sumHigh += w * 0.085 * vec4(1.0, 1.0, 1.0, 0.5) * smoothstep(-0.6, 1.0, d.z); }
                    break;
                }
            }
        } else if (mode == SLOPE) {
            slope += k * m.x; tap++;
            if (tap == 4) {
                n = normalize(slope); vec4 c = surface(p, n, id);
                if (bounce == 0) {
                    oAlbedo = c; first = p; outside = id == WALL ? 1.0 : id == SLAB || id == FLOOR ? 2.0 : id == BRICK && p.z > -0.08 && opening(p.xy) > 0.02 ? 1.0 : 0.0;   // the brick between the stones too
                    // What shines: iron, charred wood, fired brick; the fire runs over them as it moves.
                    float grey = max(dot(c.rgb, vec3(0.6, 0.35, 0.05)), 0.02);
                    shine = id == IRON ? 0.30 / grey : id >= LOGS ? 0.030 / grey : id == BRICK ? 0.014 / grey : 0.0; tight = id == IRON ? 34.0 : id >= LOGS ? 16.0 : 9.0;
                    if (id == IRON) iron = 0.03 + 0.14 * pow(1.0 - max(dot(-rd, n), 0.0), 2.0);
                    float lamp = 0.0;
#if NOEL
                    if (id == BALL) { shine = 0.85; tight = 150.0; } else if (id == GIFT) { shine = 0.35 * gShine; tight = 30.0; } else if (id == GREEN) { shine = 0.02 / grey; tight = 12.0; }
                    lamp = id == LAMP ? 1.0 : 0.0;
#endif
                    oMask = vec4(lamp, id == SLAB ? pow(1.0 - max(dot(-rd, n), 0.0), 3.0) * smoothstep(0.9, 1.0, n.y) : 0.0, t, 1);
                } else w *= dot(c.rgb, vec3(0.45, 0.45, 0.10));
                mode = SHADOW; light = -1; next = true;
            }
        } else {
            if (m.x < 0.0004) next = true;
            else { t += max(m.x, 0.0015); if (t > far) { sum += w * gain * vec4(equal(ivec4(0, 1, 2, 3), ivec4(light))); sumHigh += w * gain * vec4(equal(ivec4(4, 5, 6, 7), ivec4(light))); next = true; } }
        }
        if (next) {
            light++;
            if (light == LIGHTS) {
                bounce++; if (bounce == 4 || w < 0.004) break;
                o = p + n * 0.002; d = bounce == 1 && tight > 100.0 ? normalize(reflect(rd, n) + 0.06 * around(n)) : around(n); t = 0.001; far = 6.0; steps = 0; mode = GO;
            } else {
                vec3 l = lightAt(light, p) - p; float t2 = dot(l, l); far = sqrt(t2); d = l / far; float c = dot(n, d);
                if (light == 3) c *= clamp(0.25 - d.y, 0.0, 1.0);          // the bed shines upwards
                float gloss = bounce == 0 && shine > 0.0 ? shine * (tight + 8.0) / 25.0 * pow(max(dot(n, normalize(d - rd)), 0.0), tight) : 0.0;
                gain = min(max(c, 0.0) * (1.0 + gloss) / (t2 + 0.02), bounce == 0 ? 60.0 : 14.0) * share; o = p + n * 0.002; t = 0.004; far = c > 0.0 ? far - 0.02 : 0.0;
            }
        }
    }
    if (outside > 0.5) { float k = first.z > 0.03 && first.y < 0.05 ? 0.10 + 0.75 * exp(-first.z * 4.2) * smoothstep(1.35, 0.45, abs(first.x)) : 0.022 + 0.55 * exp(-max(opening(first.xy), 0.0) * 13.0); sum *= k; sumHigh *= vec4(k, k, k, first.z < 0.03 ? 0.05 : 0.12); }   // the wall stays in the dark
    if (iron > 0.0) sum += vec4(1.0, 1.0, 1.0, 0.3) * iron;   // the room gives iron a dim outline
    oLight = sum; oHigh = sumHigh;
}
