---
name: feedback-memory-discipline
description: Her işlem MEMORY.md'ye eklenir; tekrarı önlemek için kalıcı kural CLAUDE.md'ye
metadata:
  type: feedback
---

Kullanıcı isteği: yapılan her işlem `.claude/memory/` altındaki dosyalara eklensin,
token israfını önlemek için kalıcı bilgi `CLAUDE.md`'ye yazılsın.

**Why:** Global CLAUDE.md'deki "Memory & Token Disiplini" bölümünün ntcp'ye
özel pratik uygulaması. ntcp.go 38KB; her oturumda re-read maliyetli. CLAUDE.md
+ MEMORY.md zaten konteksttedir, oradan referans almak ucuzdur.

**How to apply:**
- **Kalıcı kural** (port, uzantı, URL, komut) → proje kök `CLAUDE.md`, tek satır.
- **Dinamik karar** (neden, ne zaman, hangi commit?) → `memory/<slug>.md`, MEMORY.md'ye tek satır pointer.
- Her batch sonu MEMORY.md'ye yeni satır eklenir (tek cümle + dosya linki).
- `ntcp.go` re-read etme — `Grep` ile ilgili fonksiyonu bulup satır aralığı oku.
- Yeni kural eklerken önce CLAUDE.md'de var mı kontrol et (tekrar yasak).
- Aynı bilgi iki yerde varsa memory'den sil, sadece CLAUDE.md'de bırak.

İlgili: [[project-initial-build-2026-06-03]].
