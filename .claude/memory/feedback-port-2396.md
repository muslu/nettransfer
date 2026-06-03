---
name: feedback-port-2396
description: ntcp varsayılan port'u 2396 — kullanıcı tarafından açıkça seçildi
metadata:
  type: feedback
---

`DefaultPort = 2396` (önceki: 9000).

**Why:** Kullanıcı 9000 yerine 2396'yı tercih etti. 9000 IANA'da resmi olarak
"CSlistener" + birçok app default'u (Portainer, PHP-FPM status, Jenkins eski).
2396 daha az çakışma riski.

**How to apply:**
- `ntcp.go` içinde sadece `DefaultPort` sabiti üzerinden referans verilir.
- `NTCP_PORT` env değişkeni override imkânı sunar; sabit hardcode YASAK.
- İstemci `host[:port]` formatında port belirtmediyse `DefaultPort` kullanılır.
- Install scriptleri ve service unit dosyaları port'u environment/argüman üzerinden geçer; YAML/systemd unit içinde `2396` literali yazılmaz.

İlgili: [[reference-github-repo]], [[project-initial-build-2026-06-03]].
