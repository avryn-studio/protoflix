// Burning gas in three dimensions, among the logs of bake.frag. Metres and seconds; x right, y up, z to the room.
// gas: x how rich in fuel (1 leaving the wood, 0 plain air), y heat, z age since it left the wood, w a grain it carries.
struct Now { size: vec3f, time: f32, low: vec3f, cell: f32, step: f32, power: f32, first: f32, pad: f32 }
@group(0) @binding(0) var<uniform> now: Now;
@group(0) @binding(1) var lin: sampler;
@group(0) @binding(2) var a: texture_3d<f32>;
@group(0) @binding(3) var b: texture_3d<f32>;
@group(0) @binding(4) var c: texture_3d<f32>;
@group(0) @binding(5) var wide: texture_storage_3d<rgba16float, write>;
@group(0) @binding(6) var one: texture_storage_3d<r32float, write>;
@group(0) @binding(7) var solid: texture_3d<f32>;

fn hash(p: vec3f) -> f32 { let q = vec3u(vec3i(floor(p)) + 32768) * vec3u(1597334673u, 3812015801u, 2798796415u); var n = (q.x ^ q.y ^ q.z) * 1597334673u; n ^= n >> 15u; n *= 2246822519u; return f32(n >> 8u) / 16777216.0; }
fn noise(p: vec3f) -> f32 {
    let i = floor(p); var f = p - i; f = f * f * (3.0 - 2.0 * f); let e = vec2f(0.0, 1.0);
    return mix(mix(mix(hash(i), hash(i + e.yxx), f.x), mix(hash(i + e.xyx), hash(i + e.yyx), f.x), f.y),
               mix(mix(hash(i + e.xxy), hash(i + e.yxy), f.x), mix(hash(i + e.xyy), hash(i + e.yyy), f.x), f.y), f.z);
}
fn place(i: vec3u) -> vec3f { return now.low + (vec3f(i) + 0.5) * now.cell; }
fn uvw(p: vec3f) -> vec3f { return (p - now.low) / (now.size * now.cell); }
fn at(i: vec3i) -> vec3i { return clamp(i, vec3i(0), vec3i(now.size) - 1); }

fn bar(p: vec3f, s: vec3f, e: vec3f, r: f32) -> f32 {
    let d = e - s; let l = length(d); let w = d / l; let u = dot(p - s, w); let q = vec2f(length(p - s - w * u) - r, max(-u, u - l));
    return length(max(q, vec2f(0.0))) + min(max(q.x, q.y), 0.0);
}
fn logs(p: vec3f) -> f32 {
    var d = bar(p, vec3f(-0.80, 0.235, -0.53), vec3f(0.76, 0.250, -0.50), 0.130);
    d = min(d, bar(p, vec3f(-0.70, 0.215, -0.20), vec3f(0.79, 0.205, -0.25), 0.106));
    d = min(d, bar(p, vec3f(-0.60, 0.385, -0.27), vec3f(0.46, 0.500, -0.46), 0.096));
    d = min(d, bar(p, vec3f(0.08, 0.330, -0.16), vec3f(0.72, 0.500, -0.50), 0.060));
    return min(d, bar(p, vec3f(-0.80, 0.330, -0.44), vec3f(-0.14, 0.560, -0.34), 0.048));
}
fn bed(p: vec3f) -> f32 { let e = (p.xz - vec2f(0.0, -0.31)) / vec2f(0.90, 0.40); return p.y - 0.115 * exp(-dot(e, e) * 1.6) - 0.02; }

// x: distance to the nearest solid; y: how much gas the wood gives off there, before time is counted.
@compute @workgroup_size(4, 4, 4) fn shape(@builtin(global_invocation_id) i: vec3u) {
    let p = place(i); let l = logs(p); let g = bed(p);
    let d = min(l, g);
    let shell = smoothstep(0.026, 0.004, d) * step(0.0, d);
    // The heart of the pile burns, over the bed; the ends of the logs only char.
    let heart = smoothstep(0.66, 0.30, abs(p.x)) * smoothstep(-0.70, -0.60, p.z) * smoothstep(-0.05, -0.20, p.z) * smoothstep(0.62, 0.40, p.y) * mix(0.10, 1.0, smoothstep(-0.14, -0.27, p.z));
    textureStore(wide, i, vec4f(d, shell * heart * select(0.14, 1.0, l < g), 0.0, 0.0));
}

// a: air
fn trace(p: vec3f, dt: f32) -> vec3f {
    let v = textureSampleLevel(a, lin, uvw(p), 0.0).xyz;
    let m = textureSampleLevel(a, lin, uvw(p - 0.5 * dt * v), 0.0).xyz;
    return p - dt * m;
}

// Gas moved once: a air, b gas.
@compute @workgroup_size(4, 4, 4) fn carry(@builtin(global_invocation_id) i: vec3u) {
    textureStore(wide, i, textureSampleLevel(b, lin, uvw(trace(place(i), now.step)), 0.0));
}

fn seep(p: vec3f, wood: f32) -> f32 {
    let t = now.time;
    let r = p + 0.05 * vec3f(noise(p * 23.0), 0.0, noise(p * 23.0 + 40.0));     // no straight front between burning and not
    let slow = noise(vec3f(r.x * 5.5, p.y * 4.0 + t * 0.11, r.z * 5.0 + 3.0)); let quick = noise(vec3f(r.x * 15.0 + 7.0, p.y * 9.0 + t * 0.38, r.z * 12.0));
    let breath = 0.05 * (noise(vec3f(t * 0.17, 5.0, 1.0)) - 0.5);
    return wood * smoothstep(0.42, 0.62, 0.70 * slow + 0.30 * quick + breath + now.power - 0.025);
}

// Gas moved, what the first pass blurred given back, then burnt: a air, b gas before, c gas moved once.
@compute @workgroup_size(4, 4, 4) fn burn(@builtin(global_invocation_id) i: vec3u) {
    let p = place(i); let s = textureLoad(solid, i, 0);
    let origin = trace(p, now.step); let back = trace(p, -now.step);
    var g = textureLoad(c, i, 0) + 0.5 * (textureLoad(b, i, 0) - textureSampleLevel(c, lin, uvw(back), 0.0));
    let q = vec3i(floor((origin - now.low) / now.cell - 0.5));
    var lo = vec4f(1e9); var hi = vec4f(-1e9);
    for (var k = 0; k < 8; k++) { let n = textureLoad(b, at(q + vec3i(k & 1, (k >> 1) & 1, k >> 2)), 0); lo = min(lo, n); hi = max(hi, n); }
    g = clamp(g, lo, hi);
    // Air eats the flame from its skin inwards: quick where the gas is thin, slow in the rich heart.
    let rate = 1.55 + 2.6 * smoothstep(0.55, 0.05, g.x);
    let x = max(g.x - now.step * rate * step(0.0001, g.x), 0.0);
    // The heat is highest where fuel meets air, just inside the skin; it leaves the flame with the smoke.
    let hot = smoothstep(0.0, 0.16, x) * (1.0 - 0.42 * smoothstep(0.35, 1.0, x));
    var heat = max(g.y - now.step * (0.9 * g.y + 2.2 * g.y * g.y * g.y), 0.0);
    heat = mix(heat, max(heat, hot), 1.0 - exp(-now.step * 30.0));
    g = vec4f(x, heat, g.z + now.step, g.w);
    let e = seep(p, s.y) * (0.75 + 0.5 * noise(vec3f(p.xz * 45.0, now.time * 3.0)));
    let k = 1.0 - exp(-now.step * 32.0 * e);
    g.x = mix(g.x, 1.0, k); g.y = mix(g.y, 0.7, k * 0.6); g.z = mix(g.z, 0.0, k);
    g.w = mix(g.w, noise(vec3f(p * 40.0 + vec3f(0.0, now.time * 5.0, 0.0))), k);
    if (s.x < 0.0) { g = vec4f(0.0); }
    textureStore(wide, i, g);
}

// a air, b gas. The turning of the air, to give small eddies back.
@compute @workgroup_size(4, 4, 4) fn turning(@builtin(global_invocation_id) i: vec3u) {
    let j = vec3i(i); let e = vec2i(1, 0);
    let dx = textureLoad(a, at(j + e.xyy), 0).xyz - textureLoad(a, at(j - e.xyy), 0).xyz;
    let dy = textureLoad(a, at(j + e.yxy), 0).xyz - textureLoad(a, at(j - e.yxy), 0).xyz;
    let dz = textureLoad(a, at(j + e.yyx), 0).xyz - textureLoad(a, at(j - e.yyx), 0).xyz;
    let w = vec3f(dy.z - dz.y, dz.x - dx.z, dx.y - dy.x) / (2.0 * now.cell);
    textureStore(wide, i, vec4f(w, length(w)));
}

// a air, b gas, c turning.
@compute @workgroup_size(4, 4, 4) fn blow(@builtin(global_invocation_id) i: vec3u) {
    let p = place(i); let s = textureLoad(solid, i, 0); let j = vec3i(i); let e = vec2i(1, 0);
    var v = textureSampleLevel(a, lin, uvw(trace(p, now.step)), 0.0).xyz;
    let g = textureLoad(b, i, 0);
    v.y += now.step * 6.6 * g.y;
    let w = textureLoad(c, i, 0);
    var n = vec3f(textureLoad(c, at(j + e.xyy), 0).w - textureLoad(c, at(j - e.xyy), 0).w, textureLoad(c, at(j + e.yxy), 0).w - textureLoad(c, at(j - e.yxy), 0).w, textureLoad(c, at(j + e.yyx), 0).w - textureLoad(c, at(j - e.yyx), 0).w);
    n = n / (length(n) + 0.5);
    v += now.step * 0.12 * now.cell * 60.0 * cross(n, w.xyz) * smoothstep(0.02, 0.3, g.y);
    // The room's air is almost still; the flue draws it straight up, and what sways between the flames soon rests.
    let calm = 1.0 - smoothstep(0.02, 0.35, g.y);
    v -= now.step * vec3f(v.x, 0.0, v.z) * (0.15 + 1.5 * calm);
    v.y += now.step * 1.6 * max(0.32 - v.y, 0.0);
    let q = p * 4.2; let t = now.time * 0.3;
    v += now.step * 0.95 * (vec3f(noise(q + vec3f(t, 0.0, 7.0)), 0.5, noise(q + vec3f(3.0, -t, 1.0))) - 0.5) * vec3f(1.0, 0.0, 1.0);
    v *= 1.0 - 0.25 * now.step;
    // Walls behind, at the sides and below; open to the room and to the flue.
    if (s.x < 0.0) { v = vec3f(0.0); }
    let near_ = smoothstep(0.0, 0.012, s.x); v *= mix(0.75, 1.0, near_);
    if (i.y < 2u) { v.y = max(v.y, 0.0); }
    if (i.x < 2u) { v.x = max(v.x, 0.0); } if (i.x + 2u >= u32(now.size.x)) { v.x = min(v.x, 0.0); }
    if (i.z < 2u) { v.z = max(v.z, 0.0); }
    textureStore(wide, i, vec4f(clamp(v, vec3f(-7.0), vec3f(7.0)), 0.0));
}

// a air, b gas.
@compute @workgroup_size(4, 4, 4) fn piling(@builtin(global_invocation_id) i: vec3u) {
    let j = vec3i(i); let e = vec2i(1, 0);
    var d = (textureLoad(a, at(j + e.xyy), 0).x - textureLoad(a, at(j - e.xyy), 0).x + textureLoad(a, at(j + e.yxy), 0).y - textureLoad(a, at(j - e.yxy), 0).y + textureLoad(a, at(j + e.yyx), 0).z - textureLoad(a, at(j - e.yyx), 0).z) * 0.5 * now.cell;
    // Gas that catches fire swells.
    let g = textureLoad(b, i, 0); d -= 3.5 * smoothstep(0.02, 0.2, g.x) * smoothstep(0.35, 0.05, g.z) * now.cell * now.cell;
    textureStore(one, i, vec4f(d, 0.0, 0.0, 0.0));
}

// a pressure, b what piles up.
fn press(j: vec3i, here: f32) -> f32 {
    let n = vec3i(now.size);
    if (j.y >= n.y || j.z >= n.z) { return 0.0; }
    if (any(j < vec3i(0)) || j.x >= n.x || textureLoad(solid, j, 0).x < 0.0) { return here; }
    return textureLoad(a, j, 0).x;
}
@compute @workgroup_size(4, 4, 4) fn settle(@builtin(global_invocation_id) i: vec3u) {
    let j = vec3i(i); let e = vec2i(1, 0); let h = textureLoad(a, i, 0).x;
    let s = press(j + e.xyy, h) + press(j - e.xyy, h) + press(j + e.yxy, h) + press(j - e.yxy, h) + press(j + e.yyx, h) + press(j - e.yyx, h);
    textureStore(one, i, vec4f((s - textureLoad(b, i, 0).x) / 6.0, 0.0, 0.0, 0.0));
}

// a pressure, b air.
@compute @workgroup_size(4, 4, 4) fn even(@builtin(global_invocation_id) i: vec3u) {
    let j = vec3i(i); let e = vec2i(1, 0); let h = textureLoad(a, i, 0).x;
    let g = vec3f(press(j + e.xyy, h) - press(j - e.xyy, h), press(j + e.yxy, h) - press(j - e.yxy, h), press(j + e.yyx, h) - press(j - e.yyx, h)) / (2.0 * now.cell);
    var v = textureLoad(b, i, 0).xyz - g;
    if (textureLoad(solid, i, 0).x < 0.0) { v = vec3f(0.0); }
    textureStore(wide, i, vec4f(v, 0.0));
}
