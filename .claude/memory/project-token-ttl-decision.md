---
name: project-token-ttl-decision
description: ntcp init iki mod sunar — kalıcı (persistent) ve süreli (ttl); kullanıcı 'süreli TTL' seçti
metadata:
  type: project
---

`ntcp init` kullanıcıya iki seçenek sunar:

- **[1] Kalıcı** — token süresiz; sadece manuel silinince geçersiz olur.
- **[2] Süreli (TTL)** — token belirlenen süre (örn. `1h`, `24h`, `7d`) sonunda otomatik geçersiz.

Mod `<BASE_DIR>/mode.txt` dosyasına yazılır:

```
mode=ttl
default_ttl=24h
```

`tokens.txt` satır formatı (geriye-uyumlu):

- Eski / persistent: `sha256:<hex>`
- TTL: `sha256:<hex> expires=<RFC3339>`

**Why:** Kullanıcı one-shot (kullanım sonrası silme) yerine TTL'li tekrar kullanılabilir
tokenları tercih etti. Daha esnek (birden fazla transfer aynı tokenla) ama güvenli
(saat bazlı otomatik expire).

**How to apply:**
- `TokenStore.Verify()` her doğrulamada `time.Now().After(expires)` kontrolü yapar — constant-time.
- Daemon başlangıcında ve her 10 dk'da `gcExpired()` tetiklenir; expired hash'ler temizlenir, tokens.txt atomic rewrite.
- `ntcp token --ttl 0` mode.txt'i ezerek kalıcı token üretir (override imkânı).
- `parseDuration` `time.ParseDuration`'a "Nd" gün ekiyle genişletildi (7d → 168h).

İlgili: [[project-initial-build-2026-06-03]].
