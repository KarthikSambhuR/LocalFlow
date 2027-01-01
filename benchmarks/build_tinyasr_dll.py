"""Reproducibly build LocalFlow's enhanced tinyasr.dll with native M1 (Dual-Gate Head) + M2 (English Trie LM)."""

import shutil, subprocess, sys
from pathlib import Path

CODEMIX_RS = r'''//! Native M1 (Hard-Zero Dual-Gate Neural Head) + M2 (Shallow English Prefix-Trie LM) for Malayalam-English code-mixing.
//! Pure safe Rust, zero external dependencies.

use alloc::string::String;
use alloc::vec;
use alloc::vec::Vec;
use core::sync::atomic::{AtomicBool, AtomicI32, Ordering};
use std::sync::RwLock;

use crate::model::Token;

// Exact PyTorch GELU: 0.5 * x * (1 + erf(x / sqrt(2)))
#[inline]
fn gelu(x: f32) -> f32 {
    // Abramowitz & Stegun 7.1.26 erf approximation (max error < 1.5e-7)
    let z = x * core::f32::consts::FRAC_1_SQRT_2;
    let sign = if z < 0.0 { -1.0f32 } else { 1.0f32 };
    let az = z.abs();
    let t = 1.0 / (1.0 + 0.3275911 * az);
    let poly = t * (0.254829592
        + t * (-0.284496736
        + t * (1.421413741
        + t * (-1.453152027
        + t * 1.061405429))));
    let erf = sign * (1.0 - poly * (-az * az).exp());
    0.5 * x * (1.0 + erf)
}

pub struct DualGateHead {
    dim: usize,
    hid: usize,
    n_ctc: usize,
    norm_w: Vec<f32>,
    norm_b: Vec<f32>,
    proj_w: Vec<f32>,   // [hid, dim]
    proj_b: Vec<f32>,   // [hid]
    conv_w: Vec<f32>,   // [hid, hid/4, 5]
    conv_b: Vec<f32>,   // [hid]
    ctc_w: Vec<f32>,    // [n_ctc, hid]
    ctc_b: Vec<f32>,    // [n_ctc]
    utt0_w: Vec<f32>,   // [64, hid*2]
    utt0_b: Vec<f32>,   // [64]
    utt3_w: Vec<f32>,   // [3, 64]
    utt3_b: Vec<f32>,   // [3]
}

impl DualGateHead {
    pub fn from_bytes(data: &[u8]) -> Option<Self> {
        if data.len() < 20 || &data[0..4] != b"TCM1" {
            return None;
        }
        let u32_at = |off: usize| -> usize {
            u32::from_le_bytes([data[off], data[off + 1], data[off + 2], data[off + 3]]) as usize
        };
        let version = u32_at(4);
        if version != 1 {
            return None;
        }
        let dim = u32_at(8);
        let hid = u32_at(12);
        let n_ctc = u32_at(16);
        if dim != 512 || hid == 0 || hid % 4 != 0 || n_ctc < 4 {
            return None;
        }
        let mut off = 20usize;
        let mut take = |n: usize| -> Option<Vec<f32>> {
            let bytes = n.checked_mul(4)?;
            let slice = data.get(off..off + bytes)?;
            off += bytes;
            let mut out = Vec::with_capacity(n);
            for chunk in slice.chunks_exact(4) {
                out.push(f32::from_le_bytes([chunk[0], chunk[1], chunk[2], chunk[3]]));
            }
            Some(out)
        };
        let norm_w = take(dim)?;
        let norm_b = take(dim)?;
        let proj_w = take(hid * dim)?;
        let proj_b = take(hid)?;
        let conv_w = take(hid * (hid / 4) * 5)?;
        let conv_b = take(hid)?;
        let ctc_w = take(n_ctc * hid)?;
        let ctc_b = take(n_ctc)?;
        let utt0_w = take(64 * hid * 2)?;
        let utt0_b = take(64)?;
        let utt3_w = take(3 * 64)?;
        let utt3_b = take(3)?;
        Some(Self {
            dim, hid, n_ctc,
            norm_w, norm_b, proj_w, proj_b, conv_w, conv_b,
            ctc_w, ctc_b, utt0_w, utt0_b, utt3_w, utt3_b,
        })
    }

    /// Runs M1 inference on encoder frames (te x 512).
    /// Returns (route: 0=ml_raw, 1=ml_bias, 2=en, per-frame bias [en_bias, ml_bias]).
    pub fn infer(&self, enc: &[f32], te: usize) -> (i32, Vec<[f32; 2]>) {
        if te == 0 || enc.len() < te * self.dim {
            return (0, Vec::new());
        }
        let d = self.dim;
        let h = self.hid;
        let grp_ch = h / 4;

        // 1. LayerNorm(512) + Linear(512->96) + GELU
        let mut h1 = vec![0.0f32; te * h];
        let mut xn = vec![0.0f32; d];
        for t in 0..te {
            let row = &enc[t * d..(t + 1) * d];
            let mut mean = 0.0f32;
            for &v in row { mean += v; }
            mean /= d as f32;
            let mut var = 0.0f32;
            for &v in row {
                let dv = v - mean;
                var += dv * dv;
            }
            var /= d as f32;
            let inv = 1.0 / (var + 1e-5).sqrt();
            for j in 0..d {
                xn[j] = (row[j] - mean) * inv * self.norm_w[j] + self.norm_b[j];
            }
            let out = &mut h1[t * h..(t + 1) * h];
            for o in 0..h {
                let w = &self.proj_w[o * d..(o + 1) * d];
                let mut acc = self.proj_b[o];
                for j in 0..d {
                    acc += xn[j] * w[j];
                }
                out[o] = gelu(acc);
            }
        }

        // 2. Grouped Conv1d(96->96, k=5, pad=2, groups=4) + GELU + residual
        let mut h2 = vec![0.0f32; te * h];
        for t in 0..te {
            for oc in 0..h {
                let g = oc / grp_ch;
                let ic_base = g * grp_ch;
                let w_oc = &self.conv_w[oc * grp_ch * 5..(oc + 1) * grp_ch * 5];
                let mut acc = self.conv_b[oc];
                for ic_off in 0..grp_ch {
                    let ic = ic_base + ic_off;
                    let w_ic = &w_oc[ic_off * 5..(ic_off + 1) * 5];
                    for k in 0..5usize {
                        let ti = t as isize + k as isize - 2;
                        if ti >= 0 && (ti as usize) < te {
                            acc += h1[(ti as usize) * h + ic] * w_ic[k];
                        }
                    }
                }
                h2[t * h + oc] = h1[t * h + oc] + gelu(acc);
            }
        }

        // 3. Frame CTC logits -> softmax -> en/ml frame probabilities
        let mut en_raw = vec![0.0f32; te];
        let mut ml_raw = vec![0.0f32; te];
        let mut logits = vec![0.0f32; self.n_ctc];
        for t in 0..te {
            let feat = &h2[t * h..(t + 1) * h];
            let mut max_l = f32::NEG_INFINITY;
            for c in 0..self.n_ctc {
                let w = &self.ctc_w[c * h..(c + 1) * h];
                let mut acc = self.ctc_b[c];
                for j in 0..h { acc += feat[j] * w[j]; }
                logits[c] = acc;
                if acc > max_l { max_l = acc; }
            }
            let mut sum_e = 0.0f32;
            for c in 0..self.n_ctc {
                let e = (logits[c] - max_l).exp();
                logits[c] = e;
                sum_e += e;
            }
            let inv_s = 1.0 / sum_e;
            ml_raw[t] = (logits[1] + logits[2]) * inv_s;
            let mut en_s = 0.0f32;
            for c in 3..self.n_ctc { en_s += logits[c]; }
            en_raw[t] = en_s * inv_s;
        }

        // Smooth 1D with avg_pool1d(kernel=7, stride=1, pad=3)
        let smooth7 = |v: &[f32]| -> Vec<f32> {
            let n = v.len();
            if n < 7 { return v.to_vec(); }
            let mut out = vec![0.0f32; n];
            for i in 0..n {
                let mut s = 0.0f32;
                for k in 0..7usize {
                    let j = i as isize + k as isize - 3;
                    if j >= 0 && (j as usize) < n {
                        s += v[j as usize];
                    }
                }
                out[i] = s / 7.0;
            }
            out
        };
        let en = smooth7(&en_raw);
        let ml = smooth7(&ml_raw);

        let mut max_en = 0.0f32;
        let mut sum_en = 0.0f32;
        for &v in &en {
            if v > max_en { max_en = v; }
            sum_en += v;
        }
        let mean_en = sum_en / te as f32;

        // 4. Utterance 3-way classifier: [mean_pool(h2), max_pool(h2)] -> 64 -> 3
        let mut pool = vec![0.0f32; h * 2];
        for j in 0..h {
            let mut s = 0.0f32;
            let mut mx = f32::NEG_INFINITY;
            for t in 0..te {
                let v = h2[t * h + j];
                s += v;
                if v > mx { mx = v; }
            }
            pool[j] = s / te as f32;
            pool[h + j] = mx;
        }
        let mut u0 = [0.0f32; 64];
        for o in 0..64 {
            let w = &self.utt0_w[o * (h * 2)..(o + 1) * (h * 2)];
            let mut acc = self.utt0_b[o];
            for j in 0..(h * 2) { acc += pool[j] * w[j]; }
            u0[o] = gelu(acc);
        }
        let mut u3 = [0.0f32; 3];
        let mut max_u = f32::NEG_INFINITY;
        for o in 0..3 {
            let w = &self.utt3_w[o * 64..(o + 1) * 64];
            let mut acc = self.utt3_b[o];
            for j in 0..64 { acc += u0[j] * w[j]; }
            u3[o] = acc;
            if acc > max_u { max_u = acc; }
        }
        let e0 = (u3[0] - max_u).exp();
        let e1 = (u3[1] - max_u).exp();
        let e2 = (u3[2] - max_u).exp();
        let inv_u = 1.0 / (e0 + e1 + e2);
        let p_ml = e0 * inv_u;
        let p_en = e2 * inv_u;

        // Hard-zero 3-way routing thresholds (validated in rc_train_m1.py)
        const TAU_EN: f32 = 0.80;
        const TAU_ML: f32 = 0.75;
        const TAU_FRAME: f32 = 0.22;
        const DEADZONE: f32 = 0.15;

        if p_en >= TAU_EN && mean_en >= 0.35 {
            return (2, Vec::new());
        }
        if p_ml >= TAU_ML && max_en < TAU_FRAME {
            return (0, Vec::new());
        }

        // Mixed: dead-zone gated per-frame bias (0.0 on Malayalam frames)
        let mut bias = Vec::with_capacity(te);
        for t in 0..te {
            let odds = ((en[t] + 0.015) / (ml[t] + 0.015)).ln().clamp(-2.0, 2.0);
            let pos = ((odds - DEADZONE).max(0.0) / (1.0 - DEADZONE * 0.5)).min(2.0);
            bias.push([0.48 * pos, -0.20 * pos]);
        }
        (1, bias)
    }
}

pub struct EnTrie {
    next: Vec<[u32; 26]>,
    word: Vec<u8>,
    pub word_bonus: f32,
    pub oov_pen: f32,
    pub prefix_pen: f32,
}

impl EnTrie {
    pub fn from_utf8(txt: &str, word_bonus: f32, oov_pen: f32, prefix_pen: f32) -> Self {
        let mut trie = Self {
            next: vec![[0u32; 26]],
            word: vec![0u8],
            word_bonus,
            oov_pen,
            prefix_pen,
        };
        trie.add_words_utf8(txt);
        trie
    }

    pub fn add_words_utf8(&mut self, txt: &str) -> usize {
        let mut added = 0usize;
        for line in txt.lines() {
            let w = line.trim();
            if w.is_empty() { continue; }
            let mut cur = 0usize;
            let mut ok = true;
            for b in w.bytes() {
                let lb = b.to_ascii_lowercase();
                if !lb.is_ascii_lowercase() { ok = false; break; }
                let ci = (lb - b'a') as usize;
                if self.next[cur][ci] == 0 {
                    let nid = self.next.len() as u32;
                    self.next[cur][ci] = nid;
                    self.next.push([0u32; 26]);
                    self.word.push(0);
                }
                cur = self.next[cur][ci] as usize;
            }
            if ok && self.word[cur] == 0 {
                self.word[cur] = 1;
                added += 1;
            }
        }
        added
    }

    #[inline]
    fn walk(&self, s: &[u8]) -> Option<usize> {
        let mut cur = 0usize;
        for &b in s {
            if !b.is_ascii_lowercase() { return None; }
            let nxt = self.next[cur][(b - b'a') as usize];
            if nxt == 0 { return None; }
            cur = nxt as usize;
        }
        Some(cur)
    }

    #[inline]
    pub fn is_prefix(&self, s: &[u8]) -> bool {
        self.walk(s).is_some()
    }

    #[inline]
    pub fn is_word(&self, s: &[u8]) -> bool {
        self.walk(s).map_or(false, |u| self.word[u] != 0)
    }

    #[inline]
    pub fn score_step(&self, pieces: &[String], id: u32, toks: &[Token]) -> f32 {
        let piece = &pieces[id as usize];
        if piece.starts_with('<') {
            return 0.0;
        }
        // Reconstruct trailing lowercase ASCII word from toks
        let mut parts: [&str; 12] = [""; 12];
        let mut nparts = 0usize;
        for tk in toks.iter().rev() {
            let p = &pieces[tk.id as usize];
            if p.starts_with('<') { break; }
            let (starts_word, body) = if let Some(rest) = p.strip_prefix('\u{2581}') {
                (true, rest)
            } else {
                (false, p.as_str())
            };
            if body.is_empty() || !body.bytes().all(|b| b.is_ascii_alphabetic()) {
                break;
            }
            if nparts < parts.len() {
                parts[nparts] = body;
                nparts += 1;
            }
            if starts_word {
                break;
            }
        }
        let mut cur = [0u8; 48];
        let mut cur_len = 0usize;
        for idx in (0..nparts).rev() {
            for b in parts[idx].bytes() {
                if cur_len < cur.len() {
                    cur[cur_len] = b.to_ascii_lowercase();
                    cur_len += 1;
                }
            }
        }

        let (p_starts_word, p_body) = if let Some(rest) = piece.strip_prefix('\u{2581}') {
            (true, rest)
        } else {
            (false, piece.as_str())
        };
        let p_is_ascii = !p_body.is_empty() && p_body.bytes().all(|b| b.is_ascii_alphabetic());

        let mut delta = 0.0f32;
        if !p_starts_word && p_is_ascii {
            if cur_len > 0 {
                let mut comb = cur;
                let mut comb_len = cur_len;
                for b in p_body.bytes() {
                    if comb_len < comb.len() {
                        comb[comb_len] = b.to_ascii_lowercase();
                        comb_len += 1;
                    }
                }
                if comb_len >= 3 && !self.is_prefix(&comb[..comb_len]) {
                    delta -= self.prefix_pen;
                }
            }
        } else {
            if cur_len >= 3 {
                if self.is_word(&cur[..cur_len]) {
                    delta += self.word_bonus;
                } else {
                    delta -= self.oov_pen;
                }
            }
            if p_starts_word && p_is_ascii && p_body.len() >= 3 {
                let mut nxt = [0u8; 32];
                let mut nlen = 0usize;
                for b in p_body.bytes() {
                    if nlen < nxt.len() {
                        nxt[nlen] = b.to_ascii_lowercase();
                        nlen += 1;
                    }
                }
                if !self.is_prefix(&nxt[..nlen]) {
                    delta -= self.prefix_pen;
                }
            }
        }
        delta
    }
}

static HEAD: RwLock<Option<DualGateHead>> = RwLock::new(None);
static TRIE: RwLock<Option<EnTrie>> = RwLock::new(None);
static ENABLED: AtomicBool = AtomicBool::new(false);
static LAST_ROUTE: AtomicI32 = AtomicI32::new(-1);

std::thread_local! {
    static ACTIVE_BIAS: std::cell::RefCell<Vec<[f32; 2]>> = const { std::cell::RefCell::new(Vec::new()) };
    static ACTIVE_LEX: std::cell::Cell<bool> = const { std::cell::Cell::new(false) };
}

pub fn load_head(bytes: &[u8]) -> bool {
    if let Some(head) = DualGateHead::from_bytes(bytes) {
        if let Ok(mut g) = HEAD.write() {
            *g = Some(head);
            return true;
        }
    }
    false
}

pub fn load_lexicon(utf8: &str, word_bonus: f32, oov_pen: f32, prefix_pen: f32) -> bool {
    let trie = EnTrie::from_utf8(utf8, word_bonus, oov_pen, prefix_pen);
    if let Ok(mut g) = TRIE.write() {
        *g = Some(trie);
        return true;
    }
    false
}

pub fn add_lexicon_words(utf8: &str) -> i32 {
    if let Ok(mut g) = TRIE.write() {
        if let Some(ref mut trie) = *g {
            return trie.add_words_utf8(utf8) as i32;
        }
    }
    0
}

pub fn set_enabled(on: bool) {
    ENABLED.store(on, Ordering::SeqCst);
    if on {
        LAST_ROUTE.store(-1, Ordering::SeqCst);
    }
}

pub fn last_route() -> i32 {
    LAST_ROUTE.load(Ordering::SeqCst)
}

pub struct ScopeGuard;

impl Drop for ScopeGuard {
    fn drop(&mut self) {
        ACTIVE_BIAS.with(|b| b.borrow_mut().clear());
        ACTIVE_LEX.with(|l| l.set(false));
    }
}

/// Called at the start of Model::search. If code-mixing is enabled for Malayalam and head is loaded,
/// runs M1 dual-gate inference on `enc` and activates per-frame bias + M2 trie only when mixed.
pub fn enter_search(enc: &[f32], te: usize, lang_code: &str) -> ScopeGuard {
    if !ENABLED.load(Ordering::Relaxed) || !lang_code.eq_ignore_ascii_case("ml") {
        return ScopeGuard;
    }
    let result = HEAD.read().ok().and_then(|g| g.as_ref().map(|h| h.infer(enc, te)));
    if let Some((route, bias)) = result {
        // Combine across multiple VAD segments in one file:
        // -1 (init) -> route; if any segment is mixed (1), keep 1; if mix of ml_raw (0) & en (2), mark mixed (1).
        let prev = LAST_ROUTE.load(Ordering::SeqCst);
        let merged = match (prev, route) {
            (-1, r) => r,
            (a, b) if a == b => a,
            _ => 1,
        };
        LAST_ROUTE.store(merged, Ordering::SeqCst);
        if route == 1 {
            ACTIVE_BIAS.with(|b| *b.borrow_mut() = bias);
            ACTIVE_LEX.with(|l| l.set(true));
        }
    }
    ScopeGuard
}

#[inline]
pub fn beam_delta(pieces: &[String], frame: usize, id: u32, toks: &[Token]) -> f32 {
    if id == 0 {
        return 0.0;
    }
    let mut delta = 0.0f32;
    let piece = &pieces[id as usize];
    if piece.starts_with('<') {
        return 0.0;
    }
    ACTIVE_BIAS.with(|b| {
        let br = b.borrow();
        if let Some(v) = br.get(frame) {
            if piece.bytes().any(|c| c.is_ascii_alphabetic()) {
                delta += v[0];
            } else if piece.chars().any(|c| ('\u{0d00}'..='\u{0d7f}').contains(&c)) {
                delta += v[1];
            }
        }
    });
    if ACTIVE_LEX.with(|l| l.get()) {
        if let Ok(g) = TRIE.read() {
            if let Some(ref trie) = *g {
                delta += trie.score_step(pieces, id, toks);
            }
        }
    }
    delta
}
'''

FFI_ADDITIONS = r'''
/// Load M1 Hard-Zero Dual-Gate Head weights (TCM1 binary format). Returns 1 on success, 0 on failure.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn tinyasr_codemix_load(data: *const u8, len: usize) -> i32 {
    let Some(b) = (unsafe { bytes(data, len) }) else {
        return 0;
    };
    if crate::codemix::load_head(b) { 1 } else { 0 }
}

/// Load M2 English Prefix-Trie lexicon (UTF-8 newline-delimited lowercase words).
/// Penalties are passed as integer milli-units (e.g. 300 = 0.30) for clean integer-register Windows x64 FFI.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn tinyasr_codemix_set_lexicon(
    data: *const u8,
    len: usize,
    word_bonus_milli: i32,
    oov_pen_milli: i32,
    prefix_pen_milli: i32,
) -> i32 {
    let Some(b) = (unsafe { bytes(data, len) }) else {
        return 0;
    };
    let Ok(s) = core::str::from_utf8(b) else {
        return 0;
    };
    let wb = word_bonus_milli as f32 / 1000.0;
    let op = oov_pen_milli as f32 / 1000.0;
    let pp = prefix_pen_milli as f32 / 1000.0;
    if crate::codemix::load_lexicon(s, wb, op, pp) { 1 } else { 0 }
}

/// Incrementally insert user dictionary / learned / screen words into the active M2 English Prefix-Trie.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn tinyasr_codemix_add_words(data: *const u8, len: usize) -> i32 {
    let Some(b) = (unsafe { bytes(data, len) }) else {
        return 0;
    };
    let Ok(s) = core::str::from_utf8(b) else {
        return 0;
    };
    crate::codemix::add_lexicon_words(s)
}

/// Enable (1) or disable (0) M1+M2 Malayalam-English code-mixing for subsequent decodes.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn tinyasr_codemix_set_enabled(enabled: i32) {
    crate::codemix::set_enabled(enabled != 0);
}

/// Returns the last M1 routing decision: -1 = not run, 0 = pure Malayalam (untouched), 1 = code-mixed, 2 = pure English.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn tinyasr_codemix_last_route() -> i32 {
    crate::codemix::last_route()
}
'''


def main():
    scratch = Path(sys.argv[1]).resolve()
    repo = Path(sys.argv[2]).resolve()
    build_dir = scratch.parent / "lf_tiny_dll_build"
    if build_dir.exists():
        shutil.rmtree(build_dir)
    shutil.copytree(scratch / "mini", build_dir, ignore=shutil.ignore_patterns("target"))
    # Restore pristine original model.rs (no scratch LAB_BIAS/LAB_TOK_BIAS)
    shutil.copy2(scratch / "model.rs", build_dir / "src" / "model.rs")
    main_rs = build_dir / "src" / "main.rs"
    if main_rs.exists():
        main_rs.unlink()

    # 1. Update Cargo.toml to build cdylib (tinyasr.dll)
    cargo = build_dir / "Cargo.toml"
    ct = cargo.read_text(encoding="utf8")
    ct = ct.replace('crate-type = ["rlib", "staticlib"]', 'crate-type = ["cdylib"]')
    cargo.write_text(ct, encoding="utf8")

    # 2. Write src/codemix.rs and register in src/lib.rs
    (build_dir / "src" / "codemix.rs").write_text(CODEMIX_RS, encoding="utf8")
    lib_rs = build_dir / "src" / "lib.rs"
    lt = lib_rs.read_text(encoding="utf8")
    assert "mod model;" in lt or "pub mod model;" in lt
    lt = lt.replace("pub mod model;", "pub mod model;\n#[cfg(feature = \"std\")]\npub mod codemix;")
    if "mod codemix;" not in lt:
        lt = lt.replace("mod model;", "mod model;\n#[cfg(feature = \"std\")]\npub mod codemix;")
    lib_rs.write_text(lt, encoding="utf8")

    # 3. Patch src/model.rs cleanly: enter_search in Model::search + beam_delta in beam_rnnt & beam_tdt
    model_rs = build_dir / "src" / "model.rs"
    mt = model_rs.read_text(encoding="utf8")

    # Hook enter_search at start of Model::search
    search_anchor = "pub fn search(&self, enc: &[f32], te: usize, lang: usize, beam: usize, serial_dec: bool, ctx: Option<&crate::context::ContextGraph>) -> Vec<Token> {"
    assert mt.count(search_anchor) == 1
    mt = mt.replace(
        search_anchor,
        search_anchor
        + '\n        #[cfg(feature = "std")]\n        let _cm_guard = crate::codemix::enter_search(enc, te, self.langs.get(lang).map_or("", |l| l.code.as_str()));',
    )

    # Hook beam_delta in beam_rnnt
    rnnt_anchor = "let mut score = hy.logp + v - lse;"
    assert mt.count(rnnt_anchor) == 1
    mt = mt.replace(
        rnnt_anchor,
        rnnt_anchor + '\n                    #[cfg(feature = "std")]\n                    { score += crate::codemix::beam_delta(&self.pieces, i, ids[k], &hy.toks); }',
    )

    # Hook beam_delta in beam_tdt
    tdt_anchor = "for (idx, &val) in lt.iter().enumerate() {"
    assert mt.count(tdt_anchor) == 1
    mt = mt.replace(
        tdt_anchor,
        tdt_anchor + '\n                        #[cfg(feature = "std")]\n                        let val = val + crate::codemix::beam_delta(&self.pieces, i, ids[idx], &hy.toks);',
    )
    model_rs.write_text(mt, encoding="utf8")

    # 4. Patch calibrated per-word acoustic confidence (text.rs -> lib.rs -> file.rs / session.rs / tinypar.rs -> ffi.rs JSON)
    text_rs = build_dir / "src" / "text.rs"
    tt = text_rs.read_text(encoding="utf8")
    assert "pub lp: f32," in tt
    tt = tt.replace(
        "pub lp: f32,",
        "pub lp: f32,\n    pub lp_sum: f32,\n    pub lp_min: f32,\n    pub lp_cnt: u32,\n    pub conf: f32,",
        1,
    )
    tt = tt.replace(
        "last.lp = k.logp;",
        "last.lp = k.logp;\n                if p.chars().any(char::is_alphanumeric) {\n                    last.lp_sum += k.logp;\n                    if k.logp < last.lp_min { last.lp_min = k.logp; }\n                    last.lp_cnt += 1;\n                    let mean_lp = last.lp_sum / (last.lp_cnt as f32);\n                    last.conf = (0.5 * mean_lp + 0.5 * last.lp_min).exp().clamp(0.01, 1.0);\n                }",
        1,
    )
    tt = tt.replace(
        'out.push(W { w: p.replace(\'▁\', ""), t, te: t, tw: t, lp: k.logp, ts: alloc::vec![(0, t)], join: false })',
        'out.push(W { w: p.replace(\'▁\', ""), t, te: t, tw: t, lp: k.logp, lp_sum: k.logp, lp_min: k.logp, lp_cnt: 1, conf: k.logp.exp().clamp(0.01, 1.0), ts: alloc::vec![(0, t)], join: false })',
        1,
    )
    tt = tt.replace(
        'lp: w.lp, ts: alloc::vec![(0, t)], join: k > 0 || w.join })',
        'lp: w.lp, lp_sum: w.lp_sum, lp_min: w.lp_min, lp_cnt: w.lp_cnt, conf: w.conf, ts: alloc::vec![(0, t)], join: k > 0 || w.join })',
    )
    text_rs.write_text(tt, encoding="utf8")

    lt2 = lib_rs.read_text(encoding="utf8")
    lt2 = lt2.replace("    pub join: bool,\n}", "    pub join: bool,\n    pub conf: f32,\n}", 1)
    lib_rs.write_text(lt2, encoding="utf8")

    for rs_name in ["file.rs", "session.rs"]:
        rp = build_dir / "src" / rs_name
        rt = rp.read_text(encoding="utf8")
        rt = rt.replace("join: w.join }", "join: w.join, conf: w.conf }")
        rt = rt.replace('join: false }', 'join: false, conf: 1.0 }')
        rp.write_text(rt, encoding="utf8")

    tp = build_dir / "src" / "tinypar.rs"
    tpt = tp.read_text(encoding="utf8")
    tpt = tpt.replace("join: true,\n                });", "join: true,\n                    conf: 1.0,\n                });")
    tpt = tpt.replace("join: false })", "join: false, conf: 1.0 })")
    tp.write_text(tpt, encoding="utf8")

    # 5. Append 5 C-API functions + serialize "conf" in ffi.rs::words()
    ffi_rs = build_dir / "src" / "ffi.rs"
    ft = ffi_rs.read_text(encoding="utf8")
    ft = ft.replace(
        'o.push_str(if w.join { ",\\"join\\":true}" } else { "}" });',
        'o.push_str(",\\"conf\\":");\n        push_fixed(o, w.conf, 3);\n        o.push_str(if w.join { ",\\"join\\":true}" } else { "}" });',
        1,
    )
    ft = ft.replace("join: true }]),", "join: true, conf: 1.0 }]),")
    test_anchor = "#[cfg(test)]"
    idx = ft.rfind(test_anchor)
    assert idx != -1
    ft = ft[:idx] + FFI_ADDITIONS + "\n" + ft[idx:]
    ffi_rs.write_text(ft, encoding="utf8")

    # 5. Build tinyasr.dll
    print("Building tinyasr.dll (release, features=std c-api)...", flush=True)
    subprocess.run(
        ["cargo", "build", "--release", "--offline", "--features", "std c-api"],
        cwd=build_dir,
        check=True,
    )
    dll_src = build_dir / "target" / "release" / "tinyasr.dll"
    assert dll_src.exists(), f"Missing built DLL at {dll_src}"
    print(f"Built {dll_src} ({dll_src.stat().st_size:,} bytes)", flush=True)

    for dst in [repo / "lib" / "dll" / "tinyasr.dll", repo / "build" / "bin" / "tinyasr.dll"]:
        if dst.parent.exists():
            shutil.copy2(dll_src, dst)
            print(f"Installed -> {dst}", flush=True)


if __name__ == "__main__":
    main()
