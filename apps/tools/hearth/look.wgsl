// The burning gas seen by the camera of bake.frag, stopped by whatever stands before it.
struct Look { low: vec3f, zoom: f32, size: vec3f, share: f32, frame: vec4f, pixels: vec2f, seed: f32, pad: f32 }
@group(0) @binding(0) var<uniform> k: Look;
@group(0) @binding(1) var lin: sampler;
@group(0) @binding(2) var gas: texture_3d<f32>;
@group(0) @binding(3) var far: texture_2d<f32>;
struct V { @builtin(position) p: vec4f }
@vertex fn vs(@builtin(vertex_index) i: u32) -> V { return V(vec4f(vec2f(f32((i << 1u) & 2u), f32(i & 2u)) * 2.0 - 1.0, 0.0, 1.0)); }

fn glow(t: f32) -> vec3f {        // light of hot soot, as a camera set for a room at night sees it
    return mix(mix(vec3f(0.55, 0.040, 0.002), vec3f(1.0, 0.18, 0.013), smoothstep(0.25, 0.66, t)), vec3f(1.0, 0.31, 0.050), smoothstep(0.62, 1.0, t));
}
@fragment fn fs(@builtin(position) q: vec4f) -> @location(0) vec4f {
    let uv = vec2f(q.x / k.pixels.x, 1.0 - q.y / k.pixels.y) * k.frame.zw + k.frame.xy;
    let ro = vec3f(0.0, 0.80, 4.30); let f = normalize(vec3f(0.0, 0.565, 0.0) - ro); let r = normalize(cross(f, vec3f(0.0, 1.0, 0.0))); let u = cross(r, f);
    let rd = normalize(f * k.zoom + r * (uv.x - 0.5) * 16.0 / 9.0 + u * (uv.y - 0.5));
    let hi = k.low + k.size; let t0 = (k.low - ro) / rd; let t1 = (hi - ro) / rd;
    let s = min(t0, t1); let e = max(t0, t1);
    let dim = vec2f(textureDimensions(far)); let px = vec2i(vec2f(uv.x, uv.y) * dim);
    let wall = textureLoad(far, clamp(px, vec2i(0), vec2i(dim) - 1), 0).x;
    var t = max(max(s.x, s.y), s.z); let end = min(min(min(e.x, e.y), e.z), wall);
    let h = 0.0035; var light = vec3f(0.0); var clear = 1.0;
    t += h * fract(sin(dot(q.xy, vec2f(12.9898, 78.233)) + k.seed) * 43758.5453);
    while (t < end) {
        let p = ro + rd * t; let g = textureSampleLevel(gas, lin, (p - k.low) / k.size, 0.0);
        // What the flame leaves: a thin smoke, seen only by the light of the fire under it.
        let smoke = smoothstep(0.015, 0.22, g.y) * smoothstep(0.03, 0.0, g.x) * (0.35 + 1.1 * g.w) * smoothstep(0.35, 0.75, p.y);
        if (smoke > 0.002) {
            let stop = 1.0 - exp(-smoke * 2.2 * h);
            light += clear * stop * vec3f(1.0, 0.42, 0.15) * (0.10 + 0.30 * exp(-(p.y - 0.45) * 2.4));
            clear *= 1.0 - stop;
        }
        if (g.x > 0.004) {
            // Soot forms a moment after the gas leaves the wood, and burns away at the skin.
            let soot = smoothstep(0.015, 0.20, g.x) * smoothstep(0.02, 0.22, g.z) * (0.55 + 0.9 * g.w);
            let hot = clamp(g.y * (0.80 + 0.30 * smoothstep(0.0, 0.3, g.z)) - 0.32 * smoothstep(0.35, 0.95, g.z) + 0.10 * (g.w - 0.5), 0.0, 1.0);
            let d = soot * 9.0 * h; let stop = 1.0 - exp(-d);
            light += clear * stop * glow(hot) * (0.07 + 4.4 * hot * hot * hot * hot);
            // Just off the wood: thin and blue.
            light += clear * h * smoothstep(0.03, 0.2, g.x) * smoothstep(0.10, 0.0, g.z) * vec3f(0.03, 0.10, 0.42) * 1.4;
            clear *= 1.0 - stop;
            if (clear < 0.02) { break; }
        }
        t += h;
    }
    return vec4f(light, 1.0 - clear) * k.share;
}

@group(0) @binding(4) var sum: texture_2d<f32>;
@fragment fn keep(@builtin(position) q: vec4f) -> @location(0) vec4f { return vec4f(sqrt(clamp(textureLoad(sum, vec2i(q.xy), 0).rgb / 4.0, vec3f(0.0), vec3f(1.0))), 1.0); }
