---
name: project-v0.2.0-mtime-and-remote-dir
description: v0.2.0 — wire NTF5 (mtime_ns), content-drift tespiti, remote-dir CLI arg
metadata:
  type: project
---

2026-06-03'te v0.2.0 yayınlandı. **İki kritik özellik + geriye uyumsuz wire bump:**

## 1. mtime tabanlı içerik tespiti

Önceki bug: `size` eşitse `FsComplete` (skip). Aynı dosya adı + aynı boyut + farklı içerik (örn. CSS'de inline edit) durumunda sunucudaki eski içerik kalıyordu.

Çözüm: manifest entry'sine `mtime_ns u64` eklendi. Server:

```go
sameSize  := st.Size() == int64(e.size)
sameMtime := uint64(st.ModTime().UnixNano()) == e.mtimeNs
if sameSize && sameMtime { FsComplete }    // skip
else { e.target ve .emr artıkları silinir, sıfırdan transfer }
```

Finalize sonrası `os.Chtimes(finalPath, mtime, mtime)` ile kaynak mtime'ı korunur — sonraki transferde eşleşir.

## 2. remote-dir CLI argümanı

`ntcp <local> <host> <token> [remote-dir]` — 4. opsiyonel arg. Server'da `safeJoin(dataDir, remote-dir)` ile alt yola yazar. `..` ve absolute path reddedilir (sandbox).

```bash
ntcp build/ 1.2.3.4 TOKEN releases/v1/     # → <data>/releases/v1/build/...
ntcp index.css 1.2.3.4 TOKEN css/main.css  # → <data>/css/main.css (rename)
```

`buildManifest` zaten `dest` param destekliyordu — sadece `main()` ve `runTransfer()` imzasında geçişi tamamlandı.

## 3. Wire bump NTF4 → NTF5

```go
WireMagic = uint32(0x4E544635)
```

**Geriye uyumsuz**: v0.1 client → v0.2 server "bad_magic" alır (server log) ve tersi. Tüm tarafları upgrade etmek gerekir.

**Why:** mtime kontrolü için manifest formatı genişletildi. Versiyon ayrımı yapmadan parse karışırdı. Tek seferlik break daha güvenli.

**How to apply:**
- Yeni server kurulumu: `git tag v0.2.0 && git push github v0.2.0` → GitHub Actions binary üretir → `latest/download/` v0.2.0'ı gösterir.
- Mevcut v0.1.x sunucular: lokal binary'i yeni sürümle değiştir, `systemctl restart ntcp`. Eski .emr artıkları yeni server tarafında transparently kullanılır (bitmap formatı değişmedi).
- TokenStore'da daemon-runtime token reload yok — `ntcp token` veya `init` daemon dışında yapılırsa daemon restart gerekir. Bu eski bir sınırlama (v0.1.x'ten beri), v0.3 için TODO.

İlgili: [[project-initial-build-2026-06-03]], [[project-3kr-server-setup]].
