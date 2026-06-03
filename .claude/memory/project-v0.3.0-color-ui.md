---
name: project-v0.3.0-color-ui
description: v0.3.0 — TTY-aware ANSI UI, ASCII banner, animasyonlu progress bar, token hot-reload
metadata:
  type: project
---

2026-06-03'te v0.3.0 yayınlandı. **Wire formatı değişmedi (NTF5 korunur)**; sadece UI ve runtime davranış iyileştirmeleri.

## Yeni özellikler

### 1. TTY-aware ANSI renkleri

- `init()` içinde `os.Stderr.Stat()` ile `ModeCharDevice` kontrol edilir.
- `isTTY=true` ise renk emit edilir; pipe/file/journald'de plain text — log'lar grep-friendly kalır.
- Helper'lar: `cBold`, `cDim`, `cRed`, `cGreen`, `cYellow`, `cBlue`, `cCyan`, `cBCyan` (her biri non-TTY'de no-op).

### 2. ASCII banner

ANSI Shadow font ile `ntcp` logosu. Yalnız `usage()`, `install()`, `initCmd()` interaktif komutlarında bastırılır. Daemon log'unda yok.

### 3. Animasyonlu progress bar

- Braille spinner: `⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏` cyan
- Yeşil dolu blok (`█`) + gri boş blok (`░`), 28 karakter genişlik
- Bold yüzde + sarı MiB/s + mavi ETA (mm:ss veya h:mm:ss)
- 120 ms tick → 8.3 fps (akıcı görünüm)
- Hide/show cursor (`\x1b[?25l` / `\x1b[?25h`)
- Non-TTY'de her tick bir satır plain text → log-friendly

### 4. Token store hot-reload

Önceki davranış: `ntcp token` ile yeni token eklenirse daemon restart edilmeden devreye girmiyordu. Çözüm: `TokenStore.Verify()` çağrısında `tokens.txt`'in `mtime`'i kontrol edilir, değişmişse `reloadLocked()` ile maps yeniden parse edilir.

```go
type TokenStore struct {
    ...
    lastMod time.Time
}

func (ts *TokenStore) Verify(token string) bool {
    ts.mu.Lock()
    defer ts.mu.Unlock()
    if fi, err := os.Stat(ts.path); err == nil && fi.ModTime().After(ts.lastMod) {
        ts.reloadLocked()
    }
    ...
}
```

**Why:** v0.2.0'da `ntcp init` yapan kullanıcılar yeni token'larıyla bağlanamıyor, `auth_failed` alıyordu. Daemon-restart workaround'u kötü UX.

**How to apply:**
- `sync.RWMutex` → `sync.Mutex`'e dönüştürüldü (read lock altında write yapamayız; reload write gerektirir).
- Maliyet: her Verify'da bir `os.Stat()` ~1µs — kabul edilebilir.

### 5. install.sh / install.ps1 banner + renk

- Bash: `if [ -t 2 ]` ile TTY tespit; `step()`, `okmsg()`, `warn()`, `errfail()` helper'ları.
- PowerShell: `Write-Host -ForegroundColor` ile renk; ASCII art (PowerShell'in ASCII glyph render'ı sınırlı, basitleştirilmiş ASCII kullanıldı).

İlgili: [[project-v0.2.0-mtime-and-remote-dir]], [[project-initial-build-2026-06-03]].
