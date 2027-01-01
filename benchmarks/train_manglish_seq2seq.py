"""Build human-typed Manglish variant lexicon + train compact BiGRU+Attention Char Seq2Seq
on AI4Bharat Aksharantar / Google Dakshina Malayalam data.

Exports:
  - assets/manglish_lexicon.tsv.gz   (top 45k human-typed words with up to 3 frequency-ranked variants)
  - assets/manglish_seq2seq.bin.gz   (FP16 neural char Seq2Seq weights for unseen words & compounds)
"""

import gzip, json, random, re, struct, sys, time, unicodedata
from collections import Counter, defaultdict
from pathlib import Path
import numpy as np
import torch
from torch import nn
import torch.nn.functional as F

torch.set_num_threads(4)
torch.manual_seed(42)
random.seed(42)
np.random.seed(42)

CHILLU_MAP = {
    "\u0d23\u0d4d\u200d": "\u0d7a",
    "\u0d28\u0d4d\u200d": "\u0d7b",
    "\u0d30\u0d4d\u200d": "\u0d7c",
    "\u0d32\u0d4d\u200d": "\u0d7d",
    "\u0d33\u0d4d\u200d": "\u0d7e",
    "\u0d15\u0d4d\u200d": "\u0d7f",
}

def norm_ml(s: str) -> str:
    s = unicodedata.normalize("NFC", s.strip())
    for k, v in CHILLU_MAP.items():
        s = s.replace(k, v)
    return s

def is_clean_ml(s: str) -> bool:
    return 1 <= len(s) <= 28 and all(0x0D00 <= ord(c) <= 0x0D7F or c in "\u200c\u200d" for c in s)

def is_clean_en(s: str) -> bool:
    return 1 <= len(s) <= 32 and bool(re.fullmatch(r"[a-z]+", s))

# Conversational preference score for sorting variants when frequencies tie
def conversational_bonus(w: str) -> float:
    # Prefer natural single vowels over excessive doubling ("njan" > "njaan")
    doubled = len(re.findall(r"(aa|ee|oo|uu)", w))
    return -0.15 * doubled


class CharSeq2Seq(nn.Module):
    def __init__(self, src_vocab, tgt_vocab, emb=64, enc_hid=112, dec_hid=128):
        super().__init__()
        self.src_vocab = src_vocab
        self.tgt_vocab = tgt_vocab
        self.emb = emb
        self.enc_hid = enc_hid
        self.dec_hid = dec_hid

        self.src_emb = nn.Embedding(src_vocab, emb, padding_idx=0)
        self.enc_gru = nn.GRU(emb, enc_hid, batch_first=True, bidirectional=True)
        self.bridge = nn.Linear(enc_hid * 2, dec_hid)

        self.tgt_emb = nn.Embedding(tgt_vocab, emb, padding_idx=0)
        # Bahdanau attention
        self.attn_enc = nn.Linear(enc_hid * 2, dec_hid, bias=False)
        self.attn_dec = nn.Linear(dec_hid, dec_hid, bias=True)
        self.attn_v = nn.Linear(dec_hid, 1, bias=False)

        self.dec_gru = nn.GRUCell(emb + enc_hid * 2, dec_hid)
        self.out_proj = nn.Linear(dec_hid + enc_hid * 2, tgt_vocab)

    def encode(self, src, src_lens):
        e = self.src_emb(src)
        packed = nn.utils.rnn.pack_padded_sequence(e, src_lens.cpu(), batch_first=True, enforce_sorted=False)
        out_p, h = self.enc_gru(packed)
        enc_out, _ = nn.utils.rnn.pad_packed_sequence(out_p, batch_first=True, total_length=src.size(1))
        # h: (2, B, enc_hid) -> concat fwd & bwd
        h_cat = torch.cat([h[0], h[1]], dim=-1)
        dec_h = torch.tanh(self.bridge(h_cat))
        enc_proj = self.attn_enc(enc_out)  # (B, S, dec_hid)
        return enc_out, enc_proj, dec_h

    def forward(self, src, src_lens, tgt_in):
        enc_out, enc_proj, dec_h = self.encode(src, src_lens)
        src_mask = (src == 0)  # (B, S)
        B, T = tgt_in.shape
        logits = []
        for t in range(T):
            y_emb = self.tgt_emb(tgt_in[:, t])
            energy = torch.tanh(enc_proj + self.attn_dec(dec_h).unsqueeze(1))
            scores = self.attn_v(energy).squeeze(-1).masked_fill(src_mask, -1e9)
            alpha = F.softmax(scores, dim=-1)
            ctx = torch.bmm(alpha.unsqueeze(1), enc_out).squeeze(1)
            dec_h = self.dec_gru(torch.cat([y_emb, ctx], dim=-1), dec_h)
            logits.append(self.out_proj(torch.cat([dec_h, ctx], dim=-1)))
        return torch.stack(logits, dim=1)

    @torch.no_grad()
    def greedy_decode(self, src_ids, max_len=36):
        src = torch.tensor([src_ids], dtype=torch.long)
        lens = torch.tensor([len(src_ids)], dtype=torch.long)
        enc_out, enc_proj, dec_h = self.encode(src, lens)
        tok = 1  # BOS
        out = []
        for _ in range(max_len):
            y_emb = self.tgt_emb(torch.tensor([tok], dtype=torch.long))
            energy = torch.tanh(enc_proj + self.attn_dec(dec_h).unsqueeze(1))
            scores = self.attn_v(energy).squeeze(-1)
            alpha = F.softmax(scores, dim=-1)
            ctx = torch.bmm(alpha.unsqueeze(1), enc_out).squeeze(1)
            dec_h = self.dec_gru(torch.cat([y_emb, ctx], dim=-1), dec_h)
            nxt = int(self.out_proj(torch.cat([dec_h, ctx], dim=-1))[0].argmax().item())
            if nxt == 2 or nxt == 0:  # EOS or PAD
                break
            out.append(nxt)
            tok = nxt
        return out


def main():
    data_dir = Path(sys.argv[1])
    assets_dir = Path(sys.argv[2])
    assets_dir.mkdir(parents=True, exist_ok=True)

    # 1. Stream mal_train.json (prioritizing Dakshina human pairs, plus high-quality IndicCorp/Samanantar)
    print("Scanning Aksharantar mal_train.json...", flush=True)
    word_variants = defaultdict(Counter)
    dakshina_pairs = []
    other_pairs = []
    t0 = time.perf_counter()

    with (data_dir / "mal_train.json").open("r", encoding="utf8") as f:
        for idx, line in enumerate(f):
            obj = json.loads(line)
            ml = norm_ml(obj["native word"])
            en = obj["english word"].strip().lower()
            src = obj.get("source", "")
            if not is_clean_ml(ml) or not is_clean_en(en):
                continue
            weight = 4 if src == "Dakshina" else (2 if src in ("Samanantar", "Wikidata") else 1)
            word_variants[ml][en] += weight
            if src == "Dakshina":
                dakshina_pairs.append((ml, en))
            elif len(other_pairs) < 80000 and idx % 7 == 0:
                other_pairs.append((ml, en))
            if idx >= 1200000:
                break

    print(f"Scanned in {time.perf_counter()-t0:.1f}s: unique_ml={len(word_variants):,}, dakshina={len(dakshina_pairs):,}, sampled_other={len(other_pairs):,}", flush=True)

    # Export top 45,000 human-typed words with up to 3 ranked variants to assets/manglish_lexicon.tsv.gz
    ranked_words = sorted(
        word_variants.items(),
        key=lambda kv: (sum(kv[1].values()), len(kv[1])),
        reverse=True,
    )[:45000]

    lex_lines = []
    for ml, cnt in ranked_words:
        top3 = sorted(
            cnt.items(),
            key=lambda kv: (kv[1], conversational_bonus(kv[0])),
            reverse=True,
        )[:3]
        lex_lines.append(ml + "\t" + ",".join(w for w, _ in top3))
    lex_bytes = ("\n".join(lex_lines) + "\n").encode("utf8")
    lex_out = assets_dir / "manglish_lexicon.tsv.gz"
    lex_out.write_bytes(gzip.compress(lex_bytes, compresslevel=9))
    print(f"Exported {lex_out} ({len(ranked_words):,} words, {lex_out.stat().st_size:,} bytes gz)", flush=True)

    # 2. Build character vocabularies
    src_chars = sorted({c for ml, _ in dakshina_pairs + other_pairs for c in ml})
    # 0=PAD, 1=UNK, 2..=src_chars
    src_stoi = {c: i + 2 for i, c in enumerate(src_chars)}
    # Target: 0=PAD, 1=BOS, 2=EOS, 3..28 = 'a'..'z'
    tgt_itos = ["<pad>", "<bos>", "<eos>"] + [chr(ord("a") + i) for i in range(26)]
    tgt_stoi = {c: i for i, c in enumerate(tgt_itos)}

    def enc_src(s):
        return [src_stoi.get(c, 1) for c in s]

    def enc_tgt(s):
        return [1] + [tgt_stoi[c] for c in s] + [2]

    # Load held-out Dakshina validation set from mal_valid.json
    val_pairs = []
    with (data_dir / "mal_valid.json").open("r", encoding="utf8") as f:
        for line in f:
            obj = json.loads(line)
            if obj.get("source") != "Dakshina":
                continue
            ml = norm_ml(obj["native word"])
            en = obj["english word"].strip().lower()
            if is_clean_ml(ml) and is_clean_en(en):
                val_pairs.append((ml, en))
    val_map = defaultdict(set)
    for ml, en in val_pairs:
        val_map[ml].add(en)
    val_eval = [(ml, list(ens)) for ml, ens in list(val_map.items())[:1000]]
    print(f"Held-out Dakshina validation words: {len(val_eval)}", flush=True)

    # Training set: deduplicated Dakshina (2x weight) + diverse IndicCorp/Samanantar (~85k pairs total)
    rng = random.Random(42)
    rng.shuffle(other_pairs)
    train_pairs = dakshina_pairs + other_pairs[:36000]
    print(f"Training CharSeq2Seq on {len(train_pairs):,} pairs (src_vocab={len(src_chars)+2}, tgt_vocab={len(tgt_itos)})...", flush=True)

    model = CharSeq2Seq(len(src_chars) + 2, len(tgt_itos), emb=64, enc_hid=112, dec_hid=128)
    n_params = sum(p.numel() for p in model.parameters())
    print(f"Model parameters: {n_params:,} (~{n_params*2//1024} KB in fp16)", flush=True)

    opt = torch.optim.AdamW(model.parameters(), lr=0.0025, weight_decay=1e-4)
    sched = torch.optim.lr_scheduler.CosineAnnealingLR(opt, T_max=8)
    ce = nn.CrossEntropyLoss(ignore_index=0)

    def make_batch(batch):
        srcs = [torch.tensor(enc_src(ml), dtype=torch.long) for ml, _ in batch]
        tgts = [torch.tensor(enc_tgt(en), dtype=torch.long) for _, en in batch]
        src_lens = torch.tensor([len(x) for x in srcs], dtype=torch.long)
        src_pad = nn.utils.rnn.pad_sequence(srcs, batch_first=True, padding_value=0)
        tgt_pad = nn.utils.rnn.pad_sequence(tgts, batch_first=True, padding_value=0)
        return src_pad, src_lens, tgt_pad[:, :-1], tgt_pad[:, 1:]

    t_train = time.perf_counter()
    for epoch in range(1, 9):
        rng.shuffle(train_pairs)
        model.train()
        tot_loss = 0.0
        steps = 0
        for i in range(0, len(train_pairs), 128):
            batch = train_pairs[i : i + 128]
            src_pad, src_lens, tgt_in, tgt_out = make_batch(batch)
            logits = model(src_pad, src_lens, tgt_in)
            loss = ce(logits.reshape(-1, logits.size(-1)), tgt_out.reshape(-1))
            opt.zero_grad()
            loss.backward()
            torch.nn.utils.clip_grad_norm_(model.parameters(), 2.0)
            opt.step()
            tot_loss += loss.item()
            steps += 1
        sched.step()

        # Quick eval on 200 held-out Dakshina words every 2 epochs
        if epoch in (2, 4, 6, 8):
            model.eval()
            exact = 0
            for ml, refs in val_eval[:250]:
                ids = model.greedy_decode(enc_src(ml))
                pred = "".join(tgt_itos[j] for j in ids if j >= 3)
                if pred in refs:
                    exact += 1
            print(f"Epoch {epoch}/8: loss={tot_loss/steps:.4f}, val_exact={exact}/250 ({100*exact/250:.1f}%), elapsed={time.perf_counter()-t_train:.1f}s", flush=True)
        else:
            print(f"Epoch {epoch}/8: loss={tot_loss/steps:.4f}, elapsed={time.perf_counter()-t_train:.1f}s", flush=True)

    # Qualitative check on user's exact screenshot sentences + tricky intervocalic voicing words!
    model.eval()
    test_words = [
        "മച്ചാനെ", "മച്ചാനേ", "എങ്ങനെ", "പോകുന്ന", "ജീവിതമൊക്കെ",
        "വിശേഷം", "സുഖമല്ലേ", "പഠിച്ചു", "മടങ്ങി", "കമ്പ്യൂട്ടർ",
        "പങ്കെടുത്തു", "കോളേജിൽ", "പറഞ്ഞുകൊണ്ടിരിക്കുകയാണ്",
    ]
    print("\nNeural Seq2Seq predictions (unseen/direct):", flush=True)
    for w in test_words:
        ids = model.greedy_decode(enc_src(norm_ml(w)))
        pred = "".join(tgt_itos[j] for j in ids if j >= 3)
        print(f"  {w} -> {pred}", flush=True)

    # 3. Export compact FP16 binary format ("MGL1") for pure-Go Beam-4 inference
    sd = model.state_dict()
    tensor_order = [
        "src_emb.weight",
        "enc_gru.weight_ih_l0", "enc_gru.weight_hh_l0", "enc_gru.bias_ih_l0", "enc_gru.bias_hh_l0",
        "enc_gru.weight_ih_l0_reverse", "enc_gru.weight_hh_l0_reverse", "enc_gru.bias_ih_l0_reverse", "enc_gru.bias_hh_l0_reverse",
        "bridge.weight", "bridge.bias",
        "tgt_emb.weight",
        "attn_enc.weight",
        "attn_dec.weight", "attn_dec.bias",
        "attn_v.weight",
        "dec_gru.weight_ih", "dec_gru.weight_hh", "dec_gru.bias_ih", "dec_gru.bias_hh",
        "out_proj.weight", "out_proj.bias",
    ]
    buf = bytearray(b"MGL1")
    buf += struct.pack("<IIIIII", 1, len(src_chars) + 2, len(tgt_itos), 64, 112, 128)
    # Write src_chars UTF-32 codepoints
    buf += struct.pack("<I", len(src_chars))
    for c in src_chars:
        buf += struct.pack("<I", ord(c))
    # Write all weights in FP16 little-endian
    for name in tensor_order:
        arr = sd[name].detach().cpu().numpy().astype("<f2").ravel()
        buf += arr.tobytes()

    out_bin = assets_dir / "manglish_seq2seq.bin.gz"
    out_bin.write_bytes(gzip.compress(bytes(buf), compresslevel=9))
    print(f"\nExported {out_bin} (raw={len(buf):,} bytes, gz={out_bin.stat().st_size:,} bytes)", flush=True)


if __name__ == "__main__":
    main()
