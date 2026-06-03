---
name: reference-3kr-org
description: 3kr.org URL kısaltıcı — /install ve /install.ps1 yönlendirme hedefleri (repo dışı)
metadata:
  type: reference
---

`3kr.org` kullanıcının sahip olduğu URL kısaltıcı servisi. Yönlendirmeler
**repo dışı** yapılır; bu dosyada sadece hedefler not edilir.

| Kısa URL | Hedef |
|---|---|
| `https://3kr.org/install` | `https://raw.githubusercontent.com/muslu/nettransfer/main/install.sh` |
| `https://3kr.org/install.ps1` | `https://raw.githubusercontent.com/muslu/nettransfer/main/install.ps1` |

**Kurulum (son kullanıcı):**

```bash
# Linux / macOS
curl -fsSL 3kr.org/install | sudo sh

# Windows (yönetici PowerShell)
irm 3kr.org/install.ps1 | iex
```

**Önemli:** 3kr.org artık URL-shortener servisi değil; **kendi sunucumuzda
(`185.122.200.38`) Apache VirtualHost** üzerinden serve ediliyor. 302 redirect
Apache `RedirectMatch` ile yapılır. Detay: [[project-3kr-server-setup]].

Default branch (`main`) raw URL'i kullanılır — release tag'li install yerine
her zaman güncel install script'i alır. Script kendisi GitHub Releases'tan
binary indirir.

İlgili: [[project-github-release]], [[reference-github-repo]], [[project-3kr-server-setup]].
