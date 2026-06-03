# ntcp — nettransfer

> İki sunucu arasında **hızlı, kesintisiz, kaldığı yerden devam eden, güvenli**
> dosya ve klasör transferi. Tek dosya Go binary, stdlib-only, dış bağımlılık yok.

[![release](https://github.com/muslu/nettransfer/actions/workflows/release.yml/badge.svg)](https://github.com/muslu/nettransfer/actions/workflows/release.yml)
[![ci](https://github.com/muslu/nettransfer/actions/workflows/ci.yml/badge.svg)](https://github.com/muslu/nettransfer/actions/workflows/ci.yml)

---

## Özellikler

- **Tek komut transfer** — `ntcp dosya ip.ad.re.si token` — fazlası yok
- **Kaldığı yerden devam** — 4 MiB blok bitmap'i (`.emr.bm`) ile kesinti sonrası sadece eksik bloklar gönderilir
- **TLS 1.3 + TOFU pinning** — kendinden imzalı sertifika, `~/.ntcp/known_hosts` benzeri pinleme
- **SHA-256 token store** — raw token asla diske yazılmaz; constant-time karşılaştırma
- **TTL token modu** — `ntcp init` ile kalıcı / süreli (1h, 24h, 7d) token seçimi; süre dolan token otomatik geçersizleşir
- **Çoklu blok paralel decode** — `runtime.NumCPU()` kadar worker, `pwrite` ile güvenli yazım
- **CRC32-Castagnoli** her blok için hatalı veri tespiti
- **Cross-platform** — Linux, macOS, Windows tek binary; systemd / launchd / Windows Service entegrasyonu
- **Rate limit + bağlantı tavanı** — flood koruması (60 istek/IP/dk, 100 eşzamanlı bağlantı)
- **Path confinement** — server tarafında alıcı klasörü dışına yazılamaz

## Kurulum

### Linux / macOS

```bash
curl -fsSL 3kr.org/install | sudo sh
```

### Windows (yönetici PowerShell)

```powershell
irm 3kr.org/install.ps1 | iex
```

### Manuel indirme

`https://github.com/muslu/nettransfer/releases/latest/download/ntcp-<os>-<arch>[.exe]` — Linux/macOS için chmod +x, Windows için doğrudan çalıştırın.

Desteklenen platformlar: `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/386`.

## Hızlı Başlangıç

### Alıcı sunucu (bir kez)

```bash
# Kurulum servis olarak kaydeder, ilk token'ı bastırır
sudo ntcp install

# (opsiyonel) Token modunu seç — kalıcı veya süreli TTL
sudo ntcp init
```

`ntcp install` sonrası ekrana basılan token'ı not edin. Ek token üretmek için `sudo ntcp token --ttl 1h`.

### Gönderen makine

```bash
ntcp /yol/dosya 1.2.3.4 <token>
# port belirterek
ntcp /yol/klasor 1.2.3.4:2396 <token>
# sunucudaki ALT klasöre (sandbox altı)
ntcp /yol/build/ 1.2.3.4 <token> releases/2026-06-03/
# sunucudaki ABSOLUTE yola (sandbox dışı)
ntcp /yol/nltk_data/ 1.2.3.4 <token> /var/log/nltk/
# tek dosyayı yeniden adlandırarak yaz
ntcp /yol/index.css 1.2.3.4 <token> css/main.css
# başarılı transfer sonrası lokal kaynağı sil
ntcp /yol/build.tar 1.2.3.4 <token> --delete-after
```

- Bir klasör verilirse içeriği yinelemeli olarak kopyalanır.
- Aynı komut tekrar çalıştırılırsa kesilen transfer kaldığı yerden devam eder.
- 4. opsiyonel `remote-dir` argümanı sunucudaki hedef yolu seçer:
  - **Relative** (`releases/v1/`) → `<server data dir>/releases/v1/<file>` (sandbox altı).
  - **Absolute** (`/var/log/nltk/`) → daemon doğrudan o yola yazar (daemon UID'nin yetkisi varsa).
  - `..` her iki tarafta da reddedilir.
- **rsync-style trailing slash**: lokal `src/` (slash var) → içerik direkt dest'e. `src` (slash yok) → `src` top dir adı dest'e eklenir.
- Dosya **boyutu aynı ama içeriği değiştiyse** (örn. CSS'de inline edit), server mtime farkını tespit edip yeniden gönderir.
- **`--delete-after`** (alias: `--rm`) — sadece tüm dosyalar başarıyla teslim edilirse lokal kaynak silinir.

## Komutlar

| Komut | Açıklama |
|---|---|
| `ntcp <local> <host[:2396]> <token>` | Dosya/klasör gönder (asgari kullanım) |
| `ntcp install` | Servis kur + ilk token üret |
| `ntcp init [BASE_DIR]` | Token modu seç (kalıcı / süreli TTL) |
| `ntcp token [--ttl 1h] [BASE_DIR]` | Yeni token üret |
| `ntcp daemon [BASE_DIR]` | Foreground (servis entry) |
| `ntcp uninstall` | Servisi kaldır |

## Token Modları

`ntcp init` interaktif olarak iki seçenek sunar:

| Mod | Davranış |
|---|---|
| **Kalıcı** | Token süresiz geçerli, manuel silinene kadar kullanılır |
| **Süreli (TTL)** | Token belirtilen süre (`1h`, `24h`, `7d`) sonunda otomatik geçersiz olur |

Mod `<BASE_DIR>/mode.txt` dosyasına kaydedilir. Süresi geçen tokenlar daemon tarafından her 10 dk'da bir temizlenir (`tokens.txt` atomic rewrite). `ntcp token --ttl 0` mode'u ezerek tek seferlik kalıcı token üretir.

## Yapılandırma

### Ortam Değişkenleri

| Değişken | Varsayılan | Açıklama |
|---|---|---|
| `NTCP_PORT` | `2396` | Dinleme / bağlantı portu |
| `NTCP_BASE` | OS'a göre değişir | Server data dizini |
| `NTCP_INSECURE` | (boş) | `1` ise TOFU pinning atlanır (yalnız test) |
| `NTCP_FINGERPRINT` | (boş) | Sunucu sertifikası için SHA-256 pin |

### Server Data Dizini (BASE_DIR)

| OS | BASE_DIR |
|---|---|
| Linux | `/etc/ntcp/` |
| macOS | `/Library/Application Support/ntcp/` |
| Windows | `C:\ProgramData\ntcp\` |

İçerik: `cert.pem`, `key.pem`, `tokens.txt`, `mode.txt`, `data/` (alınan dosyalar).

## Wire Protokolü

| Katman | Detay |
|---|---|
| TCP keep-alive | 30 sn |
| TLS | 1.3 zorunlu, kendinden imzalı sertifika |
| Magic | `0x4E544634` ("NTF4") |
| Token | 32 byte random, base64url ile gönderilir |
| Manifest | `[count u32][name_len u16][name][size u64]…` |
| Resume reply | her dosya için `FsComplete` / `FsFresh` / `FsPartial` (bitmap) |
| Chunk header | 20 byte: `file_index u32`, `offset u64`, `length u32`, `crc32c u32` |
| Blok boyutu | 4 MiB |
| End marker | `file_index = 0xFFFFFFFF` |

## Servis Yönetimi

| OS | Mekanizma | Yol |
|---|---|---|
| Linux | systemd | `/etc/systemd/system/ntcp.service` |
| macOS | launchd | `/Library/LaunchDaemons/com.ntcp.daemon.plist` |
| Windows | sc.exe | service name: `ntcp` |

`sudo ntcp install` her şeyi otomatik yapar; manuel adım gerekmez.

## Kaynak Kod / Geliştirme

```bash
git clone https://github.com/muslu/nettransfer.git
cd nettransfer
go vet .
go build -o ntcp ntcp.go

# Cross-compile
GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o ntcp-linux-amd64    ntcp.go
GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o ntcp-darwin-arm64   ntcp.go
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o ntcp-windows-amd64.exe ntcp.go
```

Proje tek `ntcp.go` dosyasından oluşur (~1800 satır). `go.mod` boştur (sadece module + go satırı) — dış dependency yok.

## CI / Release

`.github/workflows/release.yml` her `v*` tag push'unda 6 platformu paralel derler ve GitHub Release oluşturur (otomatik changelog ile). Manuel tetikleme `workflow_dispatch` ile mümkün.

```bash
git tag v0.1.0
git push origin v0.1.0
# → GitHub Actions build + release
```

## Güvenlik Notları

- Raw token diske **asla** yazılmaz — sadece SHA-256 hash (`tokens.txt`, mode 0600).
- Token doğrulama constant-time (`subtle.ConstantTimeCompare`), her hash AND'lenir.
- Self-signed sertifika TOFU ile pinlenir (`~/.ntcp/known_hosts`). İlk bağlantı kabul edilir; sonraki bağlantılarda fingerprint mismatch fail eder.
- Server tarafında her dosya yolu `safeJoin(base, rel)` ile alıcı klasörüne hapsedilir; `..` ve absolute path reddedilir.
- Per-IP rate limit (60/dk) ve maksimum eşzamanlı bağlantı (100) flood'a karşı koruma.

## Lisans

MIT — `LICENSE` dosyasını inceleyin.

## Katkı / Destek

Issue ve PR'lar memnuniyetle karşılanır. Repo: `https://github.com/muslu/nettransfer`.
