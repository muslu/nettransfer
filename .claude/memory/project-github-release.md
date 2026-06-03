---
name: project-github-release
description: ntcp yayın altyapısı — GitHub Actions matrix build + Releases + 3kr.org redirect
metadata:
  type: project
---

Yayın akışı (2026-06-03 itibarıyla):

1. `git tag v0.1.0 && git push origin v0.1.0` → `.github/workflows/release.yml` tetiklenir.
2. Matrix build: 6 platform paralel (linux/amd64+arm64, darwin/amd64+arm64, windows/amd64+386).
3. `softprops/action-gh-release@v2` ile GitHub Release otomatik oluşturulur, generate_release_notes ile changelog.
4. Public URL: `https://github.com/muslu/nettransfer/releases/latest/download/ntcp-<os>-<arch>[.exe]`.
5. install.sh + install.ps1 bu URL'leri default `BASE_URL` olarak kullanır.

**Why:** Kullanıcı GitHub'a taşımayı seçti (GitLab yerine), 3kr.org URL kısaltıcı
ile son kullanıcı için sade kurulum: `curl 3kr.org/install | sh`.

**How to apply:**
- Yeni platform desteği için `release.yml` matrix.include'a + install.sh ARCH detection.
- Manual dispatch ile tag olmadan da build edilebilir (sadece artifact).
- Release notes manuel düzenlenmiyor; conventional commit zorunlu değil.
- 3kr.org panel ayarı repo dışı; kullanıcı `/install` ve `/install.ps1` yollarını raw.githubusercontent.com'a yönlendirir.

İlgili: [[reference-3kr-org]], [[reference-github-repo]], [[project-initial-build-2026-06-03]].
