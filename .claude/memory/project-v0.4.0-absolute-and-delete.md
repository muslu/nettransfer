---
name: project-v0.4.0-absolute-and-delete
description: v0.4.0 — absolute remote-dir, rsync-style trailing slash, --delete-after flag
metadata:
  type: project
---

2026-06-03'te v0.4.0 yayınlandı. Wire formatı değişmedi (NTF5).

## 1. Absolute remote-dir

Önceki: `[remote-dir]` zorunlu **relative**'di, `/etc/ntcp/data/` sandbox'ı altına yazardı.

Şimdi: absolute path da kabul ediliyor → daemon o yola doğrudan yazıyor.

```
ntcp ./nltk_data/ 1.2.3.4 TOKEN /var/log/nltk/      # → /var/log/nltk/<file>
ntcp ./build.tar  1.2.3.4 TOKEN /srv/releases/      # → /srv/releases/build.tar
```

Implementation:
- `safeJoin(dataDir, rel)` → `resolveTarget(dataDir, rel)`
  - `IsAbs(rel)` → `filepath.Clean(rel)` (sandbox bypass — daemon UID yetkisiyle yazar)
  - `relative` → mevcut sandbox `safeJoin` mantığı
  - `..` her durumda reddedilir
- Client-side `strings.HasPrefix(dest, "/")` reddi kaldırıldı; `..` reddi kaldı.
- systemd unit'inde `ProtectSystem=full` + `ReadWritePaths=/etc/ntcp` → `/var/`, `/home/`, `/tmp/`, `/srv/`, `/opt/` zaten yazılabilir. `/usr/`, `/boot/`, `/etc/<diğer>` hâlâ read-only. Gerekirse `ReadWritePaths` listesine eklenir.

## 2. rsync-style trailing slash

`local` path'in son karakteri `/` veya `\` ise: top dir adı dest'e EKLENMEZ.

```
ntcp src/  host TOKEN /tgt/   → /tgt/<files>          (contents only)
ntcp src   host TOKEN /tgt/   → /tgt/src/<files>      (includes top)
```

Implementation:
- `hasTrailingSep(local string) bool` helper
- `buildManifest` directory branch: `includeTop = !hasTrailingSep(local)`
- Single-file branch davranışı korundu.

## 3. `--delete-after` / `--rm` flag

Transfer **tamamen başarılı** olursa (sender retry'lar başarılı + server `finalized=N` döndü) lokal kaynak silinir (`os.RemoveAll`). Başarısız transferde lokal kaynak **korunur**.

```
ntcp build.tar 1.2.3.4 TOKEN --delete-after    # tek dosya
ntcp dist/     1.2.3.4 TOKEN /var/www/ --rm    # klasör + abs target
```

Implementation:
- `main()` flag parser: `--delete-after` veya `--rm` herhangi konumda.
- `runTransfer(..., deleteAfter bool)` yeni parametre.
- Sadece success branch'inde `os.RemoveAll(local)` çağrılır.
- Hata olursa `warnMsg("--delete-after: %v")`, transfer success damgalı olduğu için kullanıcı dosyayı manuel silebilir.
- Logf "complete" sonrası okMsg("removed local source: ...") basılır.

## Güvenlik notları

- **Trust shift**: Token sahibi artık server'da daemon UID'nin yazma izni olan **her yere** yazabilir. Mevcut `/etc/ntcp/data/` sandbox'ı default kullanım, ama isteğe bağlı genişler.
- `..` her iki tarafta da reddedilir — canonicalization saldırılarına karşı.
- `--delete-after` ile lokal kaynak SADECE success'te silinir — yarıda kalan transfer veri kaybına yol açmaz.

## Kapsam dışı (v0.4.0'da YOK)

- Token başına yetki listesi (per-token allowed paths) — ileride opt-in olabilir.
- `NTCP_DATA_DIR` env değişikliği — gerekmedi (artık absolute dest çözüm).

İlgili: [[project-v0.3.0-color-ui]], [[project-v0.2.0-mtime-and-remote-dir]].
