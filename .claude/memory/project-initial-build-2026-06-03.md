---
name: project-initial-build-2026-06-03
description: 2026-06-03 ilk yapım — port 2396, .emr, TTL, GitHub Actions, .claude restructure
metadata:
  type: project
---

2026-06-03'te tek oturumda tamamlanan ilk yapım:

**Kod değişiklikleri** (ntcp.go ~1523 → ~1700+ satır):
- `DefaultPort` 9000 → **2396**
- Yeni sabitler: `PartExt = ".emr"`, `BitmapExt = ".emr.bm"`, `GCInterval = 10m`
- `TokenStore` TTL desteği: `expires map[[sha256.Size]byte]time.Time`
- `AppendNew(comment, ttl)` imza değişikliği
- `Verify()` constant-time expiry check
- `gcExpired()` — atomic tokens.txt rewrite
- `ModeConfig` + `loadModeConfig/saveModeConfig` (mode.txt I/O)
- `parseDuration` — "Nd" gün desteği
- `initCmd` — interaktif token modu seçimi
- `tokenCmd` — `--ttl <duration>` flag desteği
- Daemon başlangıcında periyodik GC goroutine
- `usage()` ve `main()` switch güncellemesi

**Yeni dosyalar:**
- `go.mod` (module github.com/muslu/nettransfer, go 1.22)
- `.github/workflows/release.yml` (6-platform matrix + GitHub Release)
- `.github/workflows/ci.yml` (go vet + build smoke)
- `CLAUDE.md` (proje kök, kalıcı kural kaynağı)
- `.claude/agents/go-ntcp.md`, `.claude/agents/github-ci.md`
- 7 memory dosyası + yeni MEMORY.md

**Silindi:**
- `.claude/agents/{devops-sre,go-backend,dokuman}.md` (MakdosCloud kalıntısı)
- `.claude/skills/faz-durumu/` (mds/ referansı ntcp'de yok)

**Güncellendi:**
- `install.sh`, `install.ps1` — BASE_URL → github.com/muslu/nettransfer/releases
- Her iki script sonuna `ntcp init` ipucu eklendi

**Why:** Kullanıcı tek mesajda port + .emr + ntcp init (TTL) + GitHub Actions + 3kr.org redirect + .claude restructure istedi. Plan modunda ExitPlanMode ile onaylandı.

**How to apply:**
- Build doğrulaması: `go vet . && go build -o /tmp/ntcp ntcp.go`
- Smoke: `/tmp/ntcp` → usage'da port 2396 + init görünmeli.
- Sonraki iş: git remote ekleme (`git remote add github https://github.com/muslu/nettransfer.git`) + ilk tag (`git tag v0.1.0`).
