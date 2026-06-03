# MEMORY — nettransfer (ntcp)

Proje-yerel hafıza indeksi. Her satır bir memory dosyasına işaret eder.
Detay dosyada; burada **tek satır pointer + hook** (~150 karakter altı).

> Kalıcı kurallar (port, uzantı, URL, komutlar) proje kök `CLAUDE.md`'de.
> Burada sadece dinamik karar geçmişi + dış sistem pointer'ları.

## Project

- [GitHub release pipeline + 3kr.org redirect](project-github-release.md) — yayın hedefi, URL şeması, 6-platform matrix
- [Token TTL modu kararı](project-token-ttl-decision.md) — neden TTL, mode.txt formatı, default 24h
- [İlk yapım — 2026-06-03](project-initial-build-2026-06-03.md) — port 2396 + .emr + TTL + GitHub Actions tek seferde eklendi
- [3kr.org sunucu kurulum](project-3kr-server-setup.md) — 185.122.200.38, Apache vhost + Let's Encrypt + /install 302 redirect
- [v0.2.0 mtime + remote-dir + wire NTF5](project-v0.2.0-mtime-and-remote-dir.md) — content drift tespiti, alt klasör seçimi
- [v0.3.0 renkli UI + hot-reload](project-v0.3.0-color-ui.md) — ANSI banner, animasyonlu progress, token store hot-reload
- [v0.4.0 absolute remote-dir + --delete-after](project-v0.4.0-absolute-and-delete.md) — sandbox-out yazma, rsync trailing slash, lokal silme

## User

_(henüz kayıt yok)_

## Feedback

- [Port 2396 sabit](feedback-port-2396.md) — neden 9000 değil, IANA çakışma kontrolü
- [Part uzantısı .emr](feedback-emr-extension.md) — branding + .part çakışmalarını engelle
- [Her işlem MEMORY.md'ye + CLAUDE.md token disiplini](feedback-memory-discipline.md) — global CLAUDE.md kuralı, ntcp özelinde uygulama

## Reference

- [3kr.org URL şeması](reference-3kr-org.md) — /install ve /install.ps1 hedefleri (repo dışı)
- [GitHub repo URL'si](reference-github-repo.md) — github.com/muslu/nettransfer, raw URL'leri
