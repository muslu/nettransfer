# ntcp (nettransfer) — Proje Kuralları

> **Tek dosya, stdlib-only Go binary.** Sunucular arasında hızlı, kesintisiz,
> kaldığı yerden devam eden, güvenli dosya/klasör transferi.

## Hızlı Referans

| Konu | Değer |
|---|---|
| Kaynak | `ntcp.go` (~1700 satır, stdlib only) |
| Varsayılan port | **2396** |
| Part uzantısı | **`.emr`** (data) + **`.emr.bm`** (resume bitmap) |
| Blok boyutu | 4 MiB (CRC32C per chunk) |
| TLS | 1.3 zorunlu + TOFU pinning (`~/.ntcp/known_hosts`) |
| Token | 32-byte random, base64url; disk'te sadece SHA-256 hash |
| Repo | `https://github.com/muslu/nettransfer` |

## Build

```bash
go vet .
go build -o ntcp ntcp.go

# Cross-compile
GOOS=linux   GOARCH=amd64 go build -o ntcp-linux-amd64    ntcp.go
GOOS=darwin  GOARCH=arm64 go build -o ntcp-darwin-arm64   ntcp.go
GOOS=windows GOARCH=amd64 go build -o ntcp-windows-amd64.exe ntcp.go
```

CI (`.github/workflows/release.yml`) `v*` tag'lerde 6 platformu otomatik
derler ve GitHub Release oluşturur.

## Komutlar

| Komut | Açıklama |
|---|---|
| `ntcp <local> <host[:2396]> <token> [remote-dir] [--delete-after\|--rm]` | Gönder; `remote-dir` relative (sandbox altı) veya absolute (daemon doğrudan yazar). `..` yasak. `local` trailing slash → içerik direkt (rsync). `--delete-after` başarı sonrası lokali siler |
| `ntcp install` | Servis kur + ilk token üret |
| `ntcp init [BASE_DIR]` | Token modu seç (kalıcı / süreli TTL) |
| `ntcp token [--ttl 1h] [BASE_DIR]` | Yeni token üret |
| `ntcp daemon [BASE_DIR]` | Foreground (servis entry) |
| `ntcp uninstall` | Servisi kaldır |

## Dosya Yerleşimi (Server / BASE_DIR)

| OS | BASE_DIR |
|---|---|
| Linux | `/etc/ntcp/` |
| macOS | `/Library/Application Support/ntcp/` |
| Windows | `C:\ProgramData\ntcp\` |

İçerik: `cert.pem` `key.pem` `tokens.txt` `mode.txt` `data/`

Override: `NTCP_BASE=/tmp/x` (test için root gerektirmez).

## Token Modu (`mode.txt`)

```
# persistent (varsayılan)
mode=persistent

# veya TTL (her token X süre sonra otomatik geçersiz)
mode=ttl
default_ttl=24h
```

`tokens.txt` format (geriye-uyumlu):

```
# manuel added=2026-06-03T17:30:00Z ttl=24h
sha256:abc...def                                # süresiz
sha256:abc...def expires=2026-06-04T17:30:00Z   # TTL
```

Süresi geçen tokenlar daemon tarafından her 10 dk'da bir `gcExpired()`
ile temizlenir (atomic rewrite).

## Yayın & Kurulum

- **Releases:** `https://github.com/muslu/nettransfer/releases/latest/download/ntcp-<os>-<arch>[.exe]`
- **Linux/macOS:** `curl -fsSL 3kr.org/install | sudo sh`
- **Windows:** `irm 3kr.org/install.ps1 | iex`
- `3kr.org` shortener → `raw.githubusercontent.com/muslu/nettransfer/main/install.{sh,ps1}` (repo dışı yapılandırma)

## Servis Yönetimi (otomatik)

| OS | Mekanizma | Path |
|---|---|---|
| Linux | systemd | `/etc/systemd/system/ntcp.service` |
| macOS | launchd | `/Library/LaunchDaemons/com.ntcp.daemon.plist` |
| Windows | sc.exe service | service name: `ntcp` |

## Token Disiplini

Bu `CLAUDE.md` ve `.claude/memory/MEMORY.md` her oturumda otomatik yüklenir.
Token israfını önlemek için:

1. **Kalıcı kural** (port, uzantı, URL, komut) → buraya, tek satır.
2. **Dinamik karar** (neden, ne zaman, hangi commit) → `.claude/memory/<slug>.md` + `MEMORY.md`'ye tek satır pointer.
3. **`ntcp.go` 1700+ satır — re-read etme.** `grep -n` ile fonksiyonu bul, satır aralığını oku.
4. Her batch sonu **`MEMORY.md`'ye yeni satır** + ayrıntı dosyası ekle.
5. Yeni kural eklerken **önce burada var mı kontrol et**; tekrar yasak.
6. Memory dosyasını silerken `MEMORY.md` indexinden de pointer'ı kaldır.

## Wire Protokolü Versiyon

| Versiyon | Magic | Manifest entry |
|---|---|---|
| v0.1.x | `NTF4` (`0x4E544634`) | `rel u16len+str`, `size u64` |
| **v0.2.x** | **`NTF5`** (`0x4E544635`) | `rel u16len+str`, `size u64`, **`mtime_ns u64`** |

Geriye uyumsuz. v0.1 client ↔ v0.2 server (veya tersi) `bad_magic` ile reddedilir.
Yeni alan: server `size+mtime` ile içerik değişikliğini tespit eder; finalize sırasında client mtime'ı `Chtimes` ile geri yazar.

## Mutlak Kurallar

1. **stdlib-dışı dependency YASAK** — `go.mod` boş kalmalı.
2. **Tek dosya** — `ntcp.go` bölünmez; OS-özel kod `runtime.GOOS` switch ile aynı dosyada.
3. **Sabit kullan** — port/extension hardcode string yazma; `DefaultPort`, `PartExt`, `BitmapExt`.
4. **TLS 1.3 minimum** — `tls.VersionTLS13` düşürülmez.
5. **Raw token diske yazılmaz** — yalnız SHA-256. `tokens.txt` mode `0600`.
6. **Constant-time token comparison** — `subtle.ConstantTimeCompare`, erken çıkış yok.
7. **Path confinement** — server tarafında her `safeJoin(base, rel)` çağrısı zorunlu.
8. **Logger** — kullanıcı çıktısı için `fmt.Println`, servis log için `logf()`. Doğrudan `log` paketi yasak.
9. **`die()` kullan**, `panic()` yok.

## Yasaklar

- Docker / docker-compose — proje native binary; container'a gerek yok.
- `go.mod` içine 3rd-party dependency — stdlib disiplini.
- Birden fazla `.go` dosyası — proje TANIMI tek dosya.
- Port'u veya `.emr`'i string literal hardcode — sabit kullan.
- TLS 1.2'ye düşürme.
- `pickle`-benzeri unsafe serialize — sadece binary big-endian wire format.
- `fmt.Println` ile servis log — sadece kullanıcı diyaloğu.

## İlgili Dosyalar

| Yol | Açıklama |
|---|---|
| `ntcp.go` | Tek-dosya Go kaynağı |
| `go.mod` | `module github.com/muslu/nettransfer` |
| `install.sh` / `install.ps1` | Kurulum betikleri |
| `.github/workflows/release.yml` | 6-platform matrix build + Release |
| `.github/workflows/ci.yml` | go vet + build smoke (her push) |
| `.claude/agents/go-ntcp.md` | Go uzmanı subagent tanımı |
| `.claude/agents/github-ci.md` | CI/Release uzmanı subagent tanımı |
| `.claude/memory/MEMORY.md` | Dinamik karar indexi |
| `.claude/memory/*.md` | Karar detayları (feedback, project, reference) |
