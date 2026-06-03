---
name: memory-audit
description: CLAUDE.md ile .claude/memory/ altındaki dosyaları karşılaştırır, tekrar eden içerikleri tespit eder, satır ve token kazancı için sadeleştirme önerir.
---

# Skill: Memory Audit

CLAUDE.md her oturumda otomatik yüklenir. Aynı bilginin `.claude/memory/`
altında ayrı bir dosyada **birebir** veya **büyük ölçüde** tekrar etmesi
saf token israfıdır: hem CLAUDE.md uzar, hem memory indeksi şişer, hem
recall sırasında ikinci dosya da context'e girer.

Bu skill iki kaynağı karşılaştırır, çakışan içerikleri raporlar, kullanıcı
onayı ile sadeleştirir.

## Kullanım

```
/memory-audit           # tüm memory dosyalarını tara
/memory-audit <slug>    # tek bir dosyayı denetle (ör. feedback-debian-trixie)
/memory-audit --apply   # önceki rapora göre değişiklikleri doğrudan uygula
```

Varsayılan **dry-run** — değişiklik yapmaz, sadece plan üretir.
`--apply` verilirse onay sonrası dosyaları siler / kısaltır, `MEMORY.md`'yi
ve gerekirse `CLAUDE.md`'yi günceller.

## Yapacakları

### 1. Kaynakları oku

- `CLAUDE.md` — tek parça (kök dizinde)
- `.claude/memory/MEMORY.md` — indeks
- `.claude/memory/*.md` (MEMORY.md hariç) — tüm memory dosyaları

`Glob` ile dosya listesini al, her birini `Read` ile aç (memory dosyaları
küçük, tam okumak güvenli).

### 2. Her memory dosyası için örtüşme skoru çıkar

Mekanik karşılaştırma değil — **anlam bazlı** karşılaştırma:

- **Tam örtüşme (full)** — Memory'nin tüm somut kuralı + sebebi CLAUDE.md'de
  zaten yazılı. Memory hiçbir ek bilgi eklemiyor.
  → **Aksiyon:** Memory dosyasını sil, `MEMORY.md`'den satırı kaldır.
- **Büyük örtüşme (high)** — Ana kural CLAUDE.md'de, ama memory **Why**
  veya **How to apply** kısmında CLAUDE.md'de geçmeyen 1–2 ufak detay
  içeriyor (örn. spesifik bir helper fonksiyon adı, tarih, ilişkili
  incident).
  → **Aksiyon:** Memory'yi sadece o özgün kısma indir (10 satır altı).
  CLAUDE.md'deki kuralın tekrarını sil, sadece "**Why:** …" + "**How to
  apply:** …" özgün satırlarını bırak.
- **Kısmi örtüşme (partial)** — Memory'nin yarısı CLAUDE.md'de, yarısı
  CLAUDE.md'de hiç geçmeyen ek bilgi. Bu durum nadirdir; **dokunma** ama
  raporda işaretle.
- **Hiç örtüşme (none)** — Memory'deki bilgi CLAUDE.md'de yok.
  → **Aksiyon:** Yok. Memory olduğu gibi kalır.

### 3. Ters yönde kontrol et (opsiyonel — CLAUDE.md sadeleştirme)

CLAUDE.md'de aynı kural memory ile birlikte yazılıysa ve memory daha
detaylıysa → CLAUDE.md'deki kuralın **tek satıra inebileceğini** öner
(memory dosyasına link bırak: `bkz. [[feedback-xyz]]`). Bu, her oturumda
otomatik yüklenen CLAUDE.md token'ını kalıcı azaltır.

Tek başına uygulamaz; öneri olarak raporla.

### 4. Rapor formatı

```
## Memory Audit Raporu (YYYY-MM-DD HH:MM)

Toplam: 21 memory dosyası, 18'i feedback, 2'si project, 1'i ref/user.

### Tam örtüşme (sil) — 4 dosya
- feedback-debian-trixie.md ↔ CLAUDE.md rule #20 (8 satır kazanç)
- feedback-multi-tier-haproxy.md ↔ rule #28 (12 satır)
- feedback-server-folder-layout.md ↔ rule #23 (10 satır)
- feedback-todo-disiplini.md ↔ "TODO Disiplini" bölümü (9 satır)

Toplam satır kazancı: 39 | Tahmini token kazancı: ~520

### Yüksek örtüşme (kısalt) — 3 dosya
- feedback-install-scripts.md → sadece "Why" satırını bırak (14 → 4 satır)
- feedback-ddos-protection.md → 5 katman özetini sil, sadece tatbikat
  notunu bırak
- feedback-sharding-geopart.md → 3-2-1 yedek detayını sil

### Hiç örtüşme (dokunma) — 12 dosya
- feedback-mcp-env-examples.md
- project-mds-restructure.md
- ...

### CLAUDE.md sadeleştirme önerileri (opsiyonel)
- Rule #33 (DDoS 5 katman) çok uzun. → `bkz. [[feedback-ddos-protection]]`
  bırakıp CLAUDE.md'den ~22 satır düşürülebilir.

### Toplam tahmini kazanç
- Memory tarafı: 67 satır, ~870 token
- CLAUDE.md tarafı (opsiyonel): 22 satır, ~280 token
```

### 5. Onay & uygulama

Rapor sonunda kullanıcıya **`AskUserQuestion`** ile sor:

- "Tam örtüşme grubunu silelim mi?" (4 dosya listesi)
- "Yüksek örtüşmeleri kısaltalım mı?" (3 dosya listesi)
- "CLAUDE.md sadeleştirme önerilerini uygulayalım mı?" (opsiyonel)

Her grubu **ayrı seçimle** sor — kullanıcı sadece silmeyi onaylayıp
kısaltmayı reddedebilir. Onaylanan aksiyonları uygula:

1. Silinecek dosyalar → `Bash rm` veya silme tool'u
2. Kısaltılacak dosyalar → `Write` ile yeni içerik
3. `MEMORY.md` indeksinden silinen satırları kaldır
4. CLAUDE.md değişiklikleri → `Edit` ile

### 6. TODO.md güncellemesi

İş bitince `TODO.md`'ye `## YYYY-MM-DD HH:MM — Memory audit` başlığı
ekle, hangi dosyaların silindiğini / kısaltıldığını listele
(CLAUDE.md → "TODO Disiplini" gereği).

## Yasaklar

- **Onaysız silme yok.** Kullanıcı her grup için ayrı onay vermeli.
- **Sadece "ufak değişiklik" diye memory tipini değiştirme.** Tip
  (`feedback`/`project`/`user`/`reference`) sadeleştirme ile değişmez.
- **`MEMORY.md`'nin formatını bozma** — başlık + tek satırlık link listesi
  düzenini koru.
- **`Why:` ve `How to apply:` satırlarını koru** kısaltırken — feedback
  memory'sinin yapısal kuralıdır (CLAUDE.md memory yazma rehberinde).
- **Hiç örtüşme yoksa dokunma** — overly aggressive sadeleştirme yapma.
- **Karşılaştırma için subagent çağırma** — dosyalar küçük, doğrudan
  Read + sezgisel karar daha doğru sonuç verir.

## Çıktı

- Rapor (yukarıdaki formatta)
- (`--apply` ile) onaylı değişikliklerin diff özeti
- Toplam satır + tahmini token kazancı
- Kullanıcıya: "Başka bir kural daha CLAUDE.md'den taşınsın mı?" sorusu
