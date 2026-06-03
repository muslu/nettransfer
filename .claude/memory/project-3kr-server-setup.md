---
name: project-3kr-server-setup
description: 3kr.org sunucu yapılandırması — Apache vhost + Let's Encrypt + curl install zinciri
metadata:
  type: project
---

2026-06-03'te `185.122.200.38` (root@3822) sunucusunda **Apache** üzerinde
`3kr.org` URL kısaltıcı kuruldu. **Nginx kurulmadı** — Apache zaten 80/443'te
7+ siteyi sunuyor (cem.pw, cemir.tr, djangoturkiye.com, esefix.net, muslu.org,
url.tl, muslu.murat.hasan.url.tl) ve mevcut Apache config'lerini bozmamak için
3kr.org Apache VirtualHost olarak eklendi.

**Sunucu envanteri (kurulum öncesi):**
- Ubuntu 18.04.6 LTS (Bionic Beaver) — eski ama çalışır
- Apache 2.4.57 — aktif, 7 vhost
- Certbot 0.27.0 — sertifika `/etc/letsencrypt/live/3kr.org/` 2019'da expire olmuş
- nginx, nala — yok
- mod_rewrite, mod_ssl, mod_headers — yüklü

**Yapılan dosya/değişiklikler:**

| Yol | Amaç |
|---|---|
| `/var/www/3kr.org/index.html` | Liste sayfası (yönlendirmeler) |
| `/etc/apache2/sites-available/3kr.org.conf` | HTTP vhost: ACME challenge + 80→443 redirect |
| `/etc/apache2/sites-available/3kr.org-le-ssl.conf` | HTTPS vhost: SSL + HSTS + /install /install.ps1 302 redirect |
| `/etc/letsencrypt/renewal-hooks/deploy/reload-apache.sh` | Yenileme sonrası `systemctl reload apache2` (755) |
| `certbot certonly --webroot -w /var/www/3kr.org -d 3kr.org -d www.3kr.org --force-renewal` | Yeni cert, 2026-09-01'e kadar |

**Otomatik yenileme:** `certbot.timer` (systemd) `OnCalendar=daily-twice` çalışıyor;
deploy hook Apache'yi reload eder. `/etc/cron.d/certbot` da yedek olarak aktif.

**Redirect zinciri:**

```
curl 3kr.org/install
  → 302 → https://raw.githubusercontent.com/muslu/nettransfer/main/install.sh
  → 200 → install.sh içeriği

curl 3kr.org/install.ps1
  → 302 → https://raw.githubusercontent.com/muslu/nettransfer/main/install.ps1
  → 200 → install.ps1 içeriği
```

**SSL config notu:** Ubuntu 18.04 certbot `/etc/letsencrypt/options-ssl-apache.conf`
üretmediği için SSL parametreleri (TLS1.2+ minimum, modern cipher suite, HSTS)
`3kr.org-le-ssl.conf` içine inline yazıldı.

**Why:** Kullanıcı `curl 3kr.org/install | sh` tek satırlık kurulum istedi.
GitHub Releases'a yönlendirme bu shortener üzerinden yapıldı.

**How to apply:**
- Server SSH: `ssh -p 3822 root@185.122.200.38` (parola tabanlı; bkz. [[reference-prod-server]] eklenecekse)
- Cert yenileme manuel test: `certbot renew --dry-run --cert-name 3kr.org`
- Apache config test: `apache2ctl configtest`
- Yeni redirect eklemek için: `/etc/apache2/sites-available/3kr.org-le-ssl.conf` içine `RedirectMatch 302 ^/path$ https://hedef` satırı.
- Apache vhost değişirse: `apache2ctl configtest && systemctl reload apache2`.

İlgili: [[reference-3kr-org]], [[reference-github-repo]], [[project-github-release]].
