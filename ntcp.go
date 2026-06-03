// ntcp - secure, resumable, parallel file/dir transfer between two servers.
//
// Cross-platform: Linux, macOS, Windows. Single binary, single Go file, stdlib only.
//
// Build:
//   go build -o ntcp ntcp.go
//   # cross-compile
//   GOOS=linux   GOARCH=amd64 go build -o ntcp-linux-amd64    ntcp.go
//   GOOS=darwin  GOARCH=arm64 go build -o ntcp-darwin-arm64   ntcp.go
//   GOOS=windows GOARCH=amd64 go build -o ntcp-windows-amd64.exe ntcp.go
//
// Usage (sender side, the minimum):
//   ntcp <file_or_dir> <host[:port]> <token>
//
// Usage (receiver side, one-time setup):
//   ntcp install      # installs as service (systemd/launchd/Windows Service)
//                     # generates and prints the first token
//   ntcp token        # generate an additional token
//   ntcp uninstall    # remove service
//   ntcp daemon       # foreground (called by the service manager)
//
// Optional env on the sender (none required):
//   NTCP_INSECURE=1                skip TOFU pinning (testing only)
//   NTCP_FINGERPRINT=<hex_sha256>  pin server cert fingerprint explicitly
//
// Security:
//   * TLS 1.3 between client and server (auto-generated self-signed cert on the
//     server, persisted; client TOFU-pins fingerprints in ~/.ntcp/known_hosts).
//   * Server stores SHA-256 of each token; raw token never touches disk.
//   * Constant-time token verification, with per-IP rate limit and a concurrent-
//     connection cap to keep the daemon safe under flood.
//
// Reliability:
//   * Chunk-level resume via per-file bitmap (.part + .part.bm). On reconnect
//     only the missing blocks are sent.
//   * Atomic finalize: data sync + rename + parent dir sync (POSIX).
//   * Client auto-retries the whole transfer with exponential backoff.

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math/big"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// ---------------------------------------------------------------------------
// Tunables
const (
	DefaultPort         = 2396
	BlockSize           = 4 << 20 // 4 MiB
	QueueCap            = 128
	IOTimeout           = 30 * time.Second
	KeepAlivePeriod     = 30 * time.Second
	MaxConcurrentConns  = 100
	MaxAttemptsPerIPMin = 20
	MaxFiles            = 1_000_000
	EndMarker           = uint32(0xFFFFFFFF)
	WireMagic           = uint32(0x4E544635) // "NTF5" — v0.2.0: manifest carries mtime_ns; server checks size+mtime
	ClientRetries       = 5
	TokenBytes          = 32 // raw token length in bytes (44 chars base64url)
	PartExt             = ".emr"
	BitmapExt           = ".emr.bm"
	GCInterval          = 10 * time.Minute
)

// Per-file resume status reported by the server to the client.
const (
	FsComplete uint8 = 0 // already present with matching size -> skip
	FsFresh    uint8 = 1 // not present -> send everything
	FsPartial  uint8 = 2 // .part + .part.bm exist -> bitmap follows
)

// ---------------------------------------------------------------------------
// Logging
var (
	logMu sync.Mutex
)

func logf(format string, args ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	ts := time.Now().Format("2006-01-02 15:04:05.000")
	fmt.Fprintf(os.Stderr, "%s %s\n", ts, fmt.Sprintf(format, args...))
}
func die(format string, args ...any) {
	logf("error "+format, args...)
	os.Exit(1)
}

// ---------------------------------------------------------------------------
// Terminal styling. Colors and cursor tricks are only emitted when stderr is
// a TTY — when output is piped to a file or to journald they are suppressed
// so the logs stay grep-able. Each helper returns the input unchanged in
// non-TTY mode so callers don't need to branch.
var isTTY bool

func init() {
	if fi, err := os.Stderr.Stat(); err == nil {
		isTTY = (fi.Mode() & os.ModeCharDevice) != 0
	}
}

const (
	ansiReset    = "\x1b[0m"
	ansiBold     = "\x1b[1m"
	ansiDim      = "\x1b[2m"
	ansiRed      = "\x1b[31m"
	ansiGreen    = "\x1b[32m"
	ansiYellow   = "\x1b[33m"
	ansiBlue     = "\x1b[34m"
	ansiMagenta  = "\x1b[35m"
	ansiCyan     = "\x1b[36m"
	ansiBrightCy = "\x1b[96m"
	ansiClearLn  = "\x1b[2K"
	ansiHideCur  = "\x1b[?25l"
	ansiShowCur  = "\x1b[?25h"
)

func paint(code, s string) string {
	if !isTTY {
		return s
	}
	return code + s + ansiReset
}

// Convenience wrappers — the readable names make banner code less noisy.
func cBold(s string) string   { return paint(ansiBold, s) }
func cDim(s string) string    { return paint(ansiDim, s) }
func cRed(s string) string    { return paint(ansiRed, s) }
func cGreen(s string) string  { return paint(ansiGreen, s) }
func cYellow(s string) string { return paint(ansiYellow, s) }
func cBlue(s string) string   { return paint(ansiBlue, s) }
func cCyan(s string) string    { return paint(ansiCyan, s) }
func cBCyan(s string) string   { return paint(ansiBrightCy, s) }
func cMagenta(s string) string { return paint(ansiMagenta, s) }

// banner prints the ntcp logo + tagline. Tagline is appended only when there
// is room (TTY); piped output gets a single plain line for grep-ability.
func banner(tagline string) {
	if !isTTY {
		fmt.Fprintln(os.Stderr, "ntcp — "+tagline)
		return
	}
	logo := `
   ███╗   ██╗████████╗ ██████╗██████╗
   ████╗  ██║╚══██╔══╝██╔════╝██╔══██╗
   ██╔██╗ ██║   ██║   ██║     ██████╔╝
   ██║╚██╗██║   ██║   ██║     ██╔═══╝
   ██║ ╚████║   ██║   ╚██████╗██║
   ╚═╝  ╚═══╝   ╚═╝    ╚═════╝╚═╝     `
	fmt.Fprintln(os.Stderr, cBCyan(logo))
	if tagline != "" {
		fmt.Fprintln(os.Stderr, "   "+cDim(tagline))
	}
	fmt.Fprintln(os.Stderr)
}

// step prints a numbered/colored progress note (used by install / init flows).
func step(icon, msg string) {
	fmt.Fprintf(os.Stderr, "  %s %s\n", cCyan(icon), msg)
}
func okMsg(msg string)   { fmt.Fprintf(os.Stderr, "  %s %s\n", cGreen("✓"), msg) }
func warnMsg(msg string) { fmt.Fprintf(os.Stderr, "  %s %s\n", cYellow("!"), msg) }
func errMsg(msg string)  { fmt.Fprintf(os.Stderr, "  %s %s\n", cRed("✗"), msg) }

// humanBytes formats a byte count with a binary-unit suffix (MiB / GiB).
func humanBytes(n uint64) string {
	const k = 1024
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GiB", float64(n)/float64(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/float64(1<<20))
	case n >= k:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(k))
	}
	return fmt.Sprintf("%d B", n)
}

// humanDuration renders a Duration as mm:ss for short waits and h:mm:ss for
// anything past an hour. Used by the progress bar's ETA field.
func humanDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Seconds() + 0.5)
	h := s / 3600
	m := (s % 3600) / 60
	sec := s % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%02d:%02d", m, sec)
}

// ---------------------------------------------------------------------------
// One BASE_DIR holds everything: cert.pem, key.pem, tokens.txt, data/. The
// default works for the service install (root-writable); the override env or
// the optional positional arg lets you run as a regular user during testing.
func defaultBaseDir() string {
	if e := os.Getenv("NTCP_BASE"); e != "" {
		return e
	}
	switch runtime.GOOS {
	case "windows":
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "ntcp")
	case "darwin":
		return "/Library/Application Support/ntcp"
	default:
		return "/etc/ntcp"
	}
}
func dataDirFor(base string) string { return filepath.Join(base, "data") }

// ---------------------------------------------------------------------------
// Token store. Tokens are random 32-byte values, presented as base64url to the
// user, and persisted as `sha256:<hex>` lines (mode 0600). Comments allowed.
type TokenStore struct {
	path     string
	mu       sync.Mutex
	hashes   map[[sha256.Size]byte]struct{}
	expires  map[[sha256.Size]byte]time.Time // zero / absent = no expiry (persistent)
	lastMod  time.Time                       // mtime observed on last load — drives hot-reload
}

func openTokenStore(path string) (*TokenStore, error) {
	ts := &TokenStore{
		path:    path,
		hashes:  map[[sha256.Size]byte]struct{}{},
		expires: map[[sha256.Size]byte]time.Time{},
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if e := os.MkdirAll(filepath.Dir(path), 0o700); e != nil {
				return nil, e
			}
			// create empty file with strict perms
			if f, e := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o600); e == nil {
				f.Close()
			} else {
				return nil, e
			}
			return ts, nil
		}
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, 0, 4096)
	chunk := make([]byte, 4096)
	for {
		n, err := f.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
		}
		if err != nil {
			break
		}
	}
	for _, line := range strings.Split(string(buf), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Line format (back-compat): "sha256:<hex>" optionally followed by
		// " expires=<RFC3339>". Anything else after the hash is ignored.
		const pfx = "sha256:"
		if !strings.HasPrefix(line, pfx) {
			continue
		}
		rest := strings.TrimPrefix(line, pfx)
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		h, err := hex.DecodeString(fields[0])
		if err != nil || len(h) != sha256.Size {
			continue
		}
		var k [sha256.Size]byte
		copy(k[:], h)
		ts.hashes[k] = struct{}{}
		for _, kv := range fields[1:] {
			if strings.HasPrefix(kv, "expires=") {
				exp, err := time.Parse(time.RFC3339, strings.TrimPrefix(kv, "expires="))
				if err == nil {
					ts.expires[k] = exp
				}
			}
		}
	}
	if fi, err := os.Stat(path); err == nil {
		ts.lastMod = fi.ModTime()
	}
	return ts, nil
}

func (ts *TokenStore) Verify(token string) bool {
	if token == "" {
		return false
	}
	h := sha256.Sum256([]byte(token))
	ts.mu.Lock()
	defer ts.mu.Unlock()
	// Hot-reload: if tokens.txt was touched (e.g. `ntcp token` added a line)
	// re-parse it into the maps so the daemon does not need a restart.
	if fi, err := os.Stat(ts.path); err == nil && fi.ModTime().After(ts.lastMod) {
		ts.reloadLocked()
	}
	now := time.Now()
	// 256-bit token => exhaustive search is fine. Walk all hashes and OR the
	// constant-time match (AND not-expired) into a single byte.
	var match byte
	for k := range ts.hashes {
		cmp := byte(subtle.ConstantTimeCompare(h[:], k[:]))
		notExpired := byte(1)
		if exp, ok := ts.expires[k]; ok && now.After(exp) {
			notExpired = 0
		}
		match |= cmp & notExpired
	}
	return match == 1
}

// reloadLocked must be called with ts.mu held. It re-parses tokens.txt into
// fresh maps so that out-of-band additions (ntcp token / init) are picked
// up without restarting the daemon.
func (ts *TokenStore) reloadLocked() {
	data, err := os.ReadFile(ts.path)
	if err != nil {
		return
	}
	hashes := map[[sha256.Size]byte]struct{}{}
	expires := map[[sha256.Size]byte]time.Time{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		const pfx = "sha256:"
		if !strings.HasPrefix(line, pfx) {
			continue
		}
		rest := strings.TrimPrefix(line, pfx)
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		raw, err := hex.DecodeString(fields[0])
		if err != nil || len(raw) != sha256.Size {
			continue
		}
		var k [sha256.Size]byte
		copy(k[:], raw)
		hashes[k] = struct{}{}
		for _, kv := range fields[1:] {
			if strings.HasPrefix(kv, "expires=") {
				if exp, err := time.Parse(time.RFC3339, strings.TrimPrefix(kv, "expires=")); err == nil {
					expires[k] = exp
				}
			}
		}
	}
	ts.hashes = hashes
	ts.expires = expires
	if fi, err := os.Stat(ts.path); err == nil {
		ts.lastMod = fi.ModTime()
	}
}

// AppendNew generates a new token, persists its hash (and optional expiry),
// returns the raw token. ttl <= 0 means persistent (no expiry).
func (ts *TokenStore) AppendNew(comment string, ttl time.Duration) (string, error) {
	raw := make([]byte, TokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	h := sha256.Sum256([]byte(token))
	now := time.Now()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.hashes[h] = struct{}{}
	var expLine string
	if ttl > 0 {
		exp := now.Add(ttl)
		ts.expires[h] = exp
		expLine = " expires=" + exp.UTC().Format(time.RFC3339)
	}
	f, err := os.OpenFile(ts.path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hdr := fmt.Sprintf("# %s added=%s", comment, now.UTC().Format(time.RFC3339))
	if ttl > 0 {
		hdr += fmt.Sprintf(" ttl=%s", ttl)
	}
	line := fmt.Sprintf("%s\nsha256:%s%s\n", hdr, hex.EncodeToString(h[:]), expLine)
	if _, err := f.WriteString(line); err != nil {
		return "", err
	}
	return token, nil
}

// gcExpired removes expired tokens from memory and atomically rewrites
// tokens.txt with only the remaining ones. Safe to call from a goroutine.
func (ts *TokenStore) gcExpired() {
	ts.mu.Lock()
	now := time.Now()
	expired := 0
	for k, exp := range ts.expires {
		if now.After(exp) {
			delete(ts.hashes, k)
			delete(ts.expires, k)
			expired++
		}
	}
	if expired == 0 {
		ts.mu.Unlock()
		return
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# ntcp tokens - regenerated after GC at %s\n",
		now.UTC().Format(time.RFC3339))
	for k := range ts.hashes {
		fmt.Fprintf(&sb, "sha256:%s", hex.EncodeToString(k[:]))
		if exp, ok := ts.expires[k]; ok {
			fmt.Fprintf(&sb, " expires=%s", exp.UTC().Format(time.RFC3339))
		}
		sb.WriteByte('\n')
	}
	ts.mu.Unlock()

	tmp := ts.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(sb.String()), 0o600); err != nil {
		logf("gc rewrite: %v", err)
		return
	}
	if err := os.Rename(tmp, ts.path); err != nil {
		logf("gc rename: %v", err)
		return
	}
	logf("gc removed %d expired tokens", expired)
}

// ---------------------------------------------------------------------------
// TLS: self-signed cert generation + TOFU pinning.

func generateSelfSigned() (certPEM, keyPEM []byte, err error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	tmpl := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "ntcp-server"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, nil, err
	}
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return
}

func ensureServerCert(baseDir string) (tls.Certificate, error) {
	certPath := filepath.Join(baseDir, "cert.pem")
	keyPath := filepath.Join(baseDir, "key.pem")
	if _, err := os.Stat(certPath); errors.Is(err, os.ErrNotExist) {
		_ = os.MkdirAll(baseDir, 0o700)
		c, k, e := generateSelfSigned()
		if e != nil {
			return tls.Certificate{}, e
		}
		if err := os.WriteFile(certPath, c, 0o644); err != nil {
			return tls.Certificate{}, err
		}
		if err := os.WriteFile(keyPath, k, 0o600); err != nil {
			return tls.Certificate{}, err
		}
		logf("generated self-signed cert %s", certPath)
	}
	return tls.LoadX509KeyPair(certPath, keyPath)
}

func userHome() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "."
}
func knownHostsPath() string { return filepath.Join(userHome(), ".ntcp", "known_hosts") }

// verifyTOFU checks the cert fingerprint against pinning rules.
func verifyTOFU(host string, port int, leaf *x509.Certificate) error {
	if os.Getenv("NTCP_INSECURE") == "1" {
		return nil
	}
	sum := sha256.Sum256(leaf.Raw)
	fp := hex.EncodeToString(sum[:])
	if pin := os.Getenv("NTCP_FINGERPRINT"); pin != "" {
		if strings.EqualFold(pin, fp) {
			return nil
		}
		return fmt.Errorf("fingerprint mismatch: expected %s got %s", pin, fp)
	}
	khPath := knownHostsPath()
	_ = os.MkdirAll(filepath.Dir(khPath), 0o700)
	key := fmt.Sprintf("%s:%d", host, port)
	if data, err := os.ReadFile(khPath); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			sp := strings.IndexByte(line, ' ')
			if sp < 0 {
				continue
			}
			if line[:sp] == key {
				have := strings.TrimSpace(line[sp+1:])
				if strings.EqualFold(have, fp) {
					return nil
				}
				return fmt.Errorf("known_hosts mismatch for %s: stored=%s got=%s "+
					"(remove the line from %s to re-trust)", key, have, fp, khPath)
			}
		}
	}
	f, err := os.OpenFile(khPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "%s %s\n", key, fp); err != nil {
		return err
	}
	logf("TOFU pinned %s -> %s", key, fp)
	return nil
}

// ---------------------------------------------------------------------------
// Wire helpers (over net.Conn / *tls.Conn).
func writeAll(c net.Conn, buf []byte) error {
	for len(buf) > 0 {
		n, err := c.Write(buf)
		if err != nil {
			return err
		}
		buf = buf[n:]
	}
	return nil
}
func readAll(c net.Conn, buf []byte) error {
	for len(buf) > 0 {
		n, err := c.Read(buf)
		if n > 0 {
			buf = buf[n:]
			continue
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
	}
	return nil
}
func writeU32(c net.Conn, v uint32) error {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return writeAll(c, b[:])
}
func readU32(c net.Conn) (uint32, error) {
	var b [4]byte
	if err := readAll(c, b[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(b[:]), nil
}
func writeU64(c net.Conn, v uint64) error {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	return writeAll(c, b[:])
}
func readU64(c net.Conn) (uint64, error) {
	var b [8]byte
	if err := readAll(c, b[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(b[:]), nil
}
func writeStr(c net.Conn, s string) error {
	if len(s) > 0xFFFF {
		return errors.New("string too long")
	}
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], uint16(len(s)))
	if err := writeAll(c, b[:]); err != nil {
		return err
	}
	return writeAll(c, []byte(s))
}
func readStr(c net.Conn, max int) (string, error) {
	var b [2]byte
	if err := readAll(c, b[:]); err != nil {
		return "", err
	}
	n := int(binary.BigEndian.Uint16(b[:]))
	if n > max {
		return "", fmt.Errorf("string too long: %d", n)
	}
	if n == 0 {
		return "", nil
	}
	buf := make([]byte, n)
	if err := readAll(c, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

// ChunkHeader on the wire (20 bytes, big-endian):
//
//	u32 file_index    (EndMarker terminates the stream)
//	u64 offset        (byte offset within the file)
//	u32 length        (byte length of this block; 0 for EndMarker)
//	u32 crc32c        (Castagnoli CRC-32C of the plaintext block; 0 for EndMarker)
const chunkHeaderSize = 20

var crcTable = crc32.MakeTable(crc32.Castagnoli)

func crc32c(b []byte) uint32 { return crc32.Checksum(b, crcTable) }

type ChunkHeader struct {
	FileIndex uint32
	Offset    uint64
	Length    uint32
	CRC       uint32
}

func (h ChunkHeader) marshal(b []byte) {
	binary.BigEndian.PutUint32(b[0:], h.FileIndex)
	binary.BigEndian.PutUint64(b[4:], h.Offset)
	binary.BigEndian.PutUint32(b[12:], h.Length)
	binary.BigEndian.PutUint32(b[16:], h.CRC)
}
func unmarshalHeader(b []byte) ChunkHeader {
	return ChunkHeader{
		FileIndex: binary.BigEndian.Uint32(b[0:]),
		Offset:    binary.BigEndian.Uint64(b[4:]),
		Length:    binary.BigEndian.Uint32(b[12:]),
		CRC:       binary.BigEndian.Uint32(b[16:]),
	}
}

// ---------------------------------------------------------------------------
// Bitmap (one bit per BlockSize block).
type Bitmap struct {
	bits []byte
	n    uint64
}

func newBitmap(blocks uint64) *Bitmap {
	return &Bitmap{bits: make([]byte, (blocks+7)/8), n: blocks}
}
func (bm *Bitmap) Set(i uint64)      { bm.bits[i>>3] |= 1 << (i & 7) }
func (bm *Bitmap) Get(i uint64) bool { return bm.bits[i>>3]>>(i&7)&1 == 1 }
func (bm *Bitmap) All() bool {
	if bm.n == 0 {
		return true
	}
	full := bm.n / 8
	for i := uint64(0); i < full; i++ {
		if bm.bits[i] != 0xFF {
			return false
		}
	}
	tail := uint8(bm.n & 7)
	if tail != 0 {
		mask := uint8((1 << tail) - 1)
		if bm.bits[full]&mask != mask {
			return false
		}
	}
	return true
}
func (bm *Bitmap) Save(path string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, bm.bits, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func loadBitmap(path string, blocks uint64) (*Bitmap, error) {
	bits, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	want := (blocks + 7) / 8
	if uint64(len(bits)) != want {
		return nil, fmt.Errorf("bitmap size %d, want %d", len(bits), want)
	}
	return &Bitmap{bits: bits, n: blocks}, nil
}
func numBlocks(size uint64) uint64 {
	if size == 0 {
		return 0
	}
	return (size + BlockSize - 1) / BlockSize
}

// ---------------------------------------------------------------------------
// Path resolution. Relative manifest paths are joined under dataDir (sandbox);
// absolute paths are accepted as-is so a sender can write to any location the
// daemon's UID can reach. ".." segments are always rejected — even on
// absolute paths — to keep canonicalisation simple.
func resolveTarget(dataDir, rel string) (string, error) {
	if strings.Contains(rel, "..") {
		return "", errors.New("unsafe path: contains '..'")
	}
	if filepath.IsAbs(rel) {
		return filepath.Clean(rel), nil
	}
	target := filepath.Join(dataDir, rel)
	nbase := filepath.Clean(dataDir) + string(filepath.Separator)
	if !strings.HasPrefix(target+string(filepath.Separator), nbase) {
		return "", errors.New("escapes base")
	}
	return target, nil
}

// fsyncDir is a best-effort POSIX dir sync; no-op on Windows.
func fsyncDir(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// ---------------------------------------------------------------------------
// Server connection state limits.
type rateLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newRateLimiter() *rateLimiter { return &rateLimiter{hits: map[string][]time.Time{}} }
func (rl *rateLimiter) allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	dq := rl.hits[ip]
	cut := 0
	for cut < len(dq) && now.Sub(dq[cut]) > time.Minute {
		cut++
	}
	dq = dq[cut:]
	if len(dq) >= MaxAttemptsPerIPMin {
		rl.hits[ip] = dq
		return false
	}
	rl.hits[ip] = append(dq, now)
	return true
}

var activeConns int64

// ===========================================================================
// SERVER
// ===========================================================================

type pendingFile struct {
	partPath  string
	finalPath string
	bmPath    string
	f         *os.File
	expSize   uint64
	mtimeNs   uint64 // restored on finalize so subsequent transfers can skip
	bm        *Bitmap
	bmMu      sync.Mutex
	opsCount  int32
	finalized bool
}

func (p *pendingFile) Close() {
	if p.f != nil {
		p.f.Close()
		p.f = nil
	}
}

// finalize: fdatasync, rename, fsync parent dir, drop the bitmap.
func (p *pendingFile) finalize() error {
	if !p.bm.All() {
		return errors.New("not all blocks present")
	}
	if p.f != nil {
		if err := p.f.Sync(); err != nil {
			return err
		}
		p.f.Close()
		p.f = nil
	}
	parent := filepath.Dir(p.finalPath)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	if err := os.Rename(p.partPath, p.finalPath); err != nil {
		return err
	}
	_ = os.Remove(p.bmPath)
	if p.mtimeNs != 0 {
		t := time.Unix(0, int64(p.mtimeNs))
		_ = os.Chtimes(p.finalPath, t, t)
	}
	_ = fsyncDir(parent)
	p.finalized = true
	return nil
}

func runServer(baseDir string) {
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		die("mkdir %s: %v", baseDir, err)
	}
	dataDir := dataDirFor(baseDir)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		die("mkdir %s: %v", dataDir, err)
	}
	ts, err := openTokenStore(filepath.Join(baseDir, "tokens.txt"))
	if err != nil {
		die("tokens: %v", err)
	}
	// Periodic GC of expired tokens (no-op if no TTL tokens present).
	ts.gcExpired()
	go func() {
		t := time.NewTicker(GCInterval)
		defer t.Stop()
		for range t.C {
			ts.gcExpired()
		}
	}()
	cert, err := ensureServerCert(baseDir)
	if err != nil {
		die("cert: %v", err)
	}
	port := DefaultPort
	if p := os.Getenv("NTCP_PORT"); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS13,
	}
	addr := fmt.Sprintf(":%d", port)
	ln, err := tls.Listen("tcp", addr, cfg)
	if err != nil {
		die("listen %s: %v", addr, err)
	}
	logf("ntcp daemon port=%d base=%s data=%s", port, baseDir, dataDir)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() { <-stop; ln.Close() }()

	rl := newRateLimiter()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				logf("daemon stopped")
				return
			}
			logf("accept: %v", err)
			continue
		}
		ip, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
		if !rl.allow(ip) {
			logf("rate_limited ip=%s", ip)
			conn.Close()
			continue
		}
		if atomic.LoadInt64(&activeConns) >= MaxConcurrentConns {
			logf("conn_limited ip=%s", ip)
			conn.Close()
			continue
		}
		atomic.AddInt64(&activeConns, 1)
		// tune underlying TCP if possible (TLS Conn wraps *net.TCPConn).
		if tlsConn, ok := conn.(*tls.Conn); ok {
			if tcp, ok := tlsConn.NetConn().(*net.TCPConn); ok {
				tcp.SetNoDelay(true)
				tcp.SetKeepAlive(true)
				tcp.SetKeepAlivePeriod(KeepAlivePeriod)
				tcp.SetReadBuffer(2 << 20)
				tcp.SetWriteBuffer(2 << 20)
			}
		}
		go func(c net.Conn) {
			defer atomic.AddInt64(&activeConns, -1)
			defer c.Close()
			handleConn(c, ts, dataDir, ip)
		}(conn)
	}
}

func handleConn(c net.Conn, ts *TokenStore, dataDir, peer string) {
	c.SetDeadline(time.Now().Add(IOTimeout))

	// TLS handshake (already done by tls.Listen's Accept; force it now to surface errors).
	if tc, ok := c.(*tls.Conn); ok {
		if err := tc.HandshakeContext(context.Background()); err != nil {
			logf("tls_handshake ip=%s: %v", peer, err)
			return
		}
	}

	magic, err := readU32(c)
	if err != nil || magic != WireMagic {
		logf("bad_magic ip=%s", peer)
		return
	}
	token, err := readStr(c, 4096)
	if err != nil {
		return
	}
	if !ts.Verify(token) {
		logf("auth_failed ip=%s", peer)
		writeAll(c, []byte{1})
		return
	}
	if err := writeAll(c, []byte{0}); err != nil {
		return
	}
	logf("auth_ok ip=%s", peer)

	// Manifest
	nfiles, err := readU32(c)
	if err != nil || nfiles > MaxFiles {
		return
	}
	type entry struct {
		rel     string
		size    uint64
		mtimeNs uint64
		target  string
	}
	entries := make([]entry, nfiles)
	for i := uint32(0); i < nfiles; i++ {
		rel, err := readStr(c, 4096)
		if err != nil {
			return
		}
		size, err := readU64(c)
		if err != nil {
			return
		}
		mtimeNs, err := readU64(c)
		if err != nil {
			return
		}
		target, err := resolveTarget(dataDir, rel)
		if err != nil {
			logf("rejected_path rel=%s ip=%s", rel, peer)
			return
		}
		entries[i] = entry{rel, size, mtimeNs, target}
	}

	// Per-file resume reply + open .part for the ones we still need.
	dsts := make([]*pendingFile, nfiles)
	for i, e := range entries {
		// Skip only if size AND mtime match. Same size with different mtime
		// (e.g. CSS file edited in place) re-transfers the file.
		if st, err := os.Stat(e.target); err == nil {
			sameSize := st.Size() == int64(e.size)
			sameMtime := uint64(st.ModTime().UnixNano()) == e.mtimeNs
			if sameSize && sameMtime {
				if err := writeAll(c, []byte{FsComplete}); err != nil {
					return
				}
				continue
			}
			// Drop stale full copy and any leftover resume artifacts so a
			// fresh transfer starts cleanly.
			_ = os.Remove(e.target)
			_ = os.Remove(e.target + PartExt)
			_ = os.Remove(e.target + BitmapExt)
		}
		_ = os.MkdirAll(filepath.Dir(e.target), 0o755)
		pf := &pendingFile{
			partPath:  e.target + PartExt,
			finalPath: e.target,
			bmPath:    e.target + BitmapExt,
			expSize:   e.size,
			mtimeNs:   e.mtimeNs,
		}
		nb := numBlocks(e.size)
		havePartial := false
		if _, err := os.Stat(pf.partPath); err == nil {
			if bm, err := loadBitmap(pf.bmPath, nb); err == nil {
				pf.bm = bm
				havePartial = true
			}
		}
		if !havePartial {
			_ = os.Remove(pf.partPath)
			_ = os.Remove(pf.bmPath)
			pf.bm = newBitmap(nb)
		}
		f, err := os.OpenFile(pf.partPath, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			logf("open_part %s: %v", pf.partPath, err)
			return
		}
		// Reserve full size so concurrent writes don't fragment the file.
		if !havePartial && e.size > 0 {
			_ = f.Truncate(int64(e.size))
		}
		pf.f = f
		dsts[i] = pf
		status := byte(FsFresh)
		if havePartial {
			status = FsPartial
		}
		if err := writeAll(c, []byte{status}); err != nil {
			return
		}
		if status == FsPartial && len(pf.bm.bits) > 0 {
			if err := writeAll(c, pf.bm.bits); err != nil {
				return
			}
		}
	}

	// Receive: 1 reader thread + N decoder workers (pwrite parallel-safe).
	type encChunk struct {
		hdr  ChunkHeader
		data []byte
	}
	q := make(chan encChunk, QueueCap)
	var failed atomic.Bool
	var doneBytes atomic.Uint64

	// Reader pulls framed blocks from the TLS stream.
	go func() {
		defer close(q)
		hb := make([]byte, chunkHeaderSize)
		for {
			c.SetReadDeadline(time.Now().Add(IOTimeout))
			if err := readAll(c, hb); err != nil {
				failed.Store(true)
				return
			}
			h := unmarshalHeader(hb)
			if h.FileIndex == EndMarker {
				return
			}
			if h.Length == 0 || h.Length > BlockSize ||
				h.FileIndex >= nfiles || dsts[h.FileIndex] == nil {
				logf("bad_header ip=%s", peer)
				failed.Store(true)
				return
			}
			data := make([]byte, h.Length)
			if err := readAll(c, data); err != nil {
				failed.Store(true)
				return
			}
			q <- encChunk{hdr: h, data: data}
		}
	}()

	// Decoder pool.
	nwork := runtime.NumCPU()
	if nwork > 16 {
		nwork = 16
	}
	var wg sync.WaitGroup
	for w := 0; w < nwork; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ec := range q {
				if failed.Load() {
					continue // drain
				}
				if crc32c(ec.data) != ec.hdr.CRC {
					logf("crc_mismatch ip=%s file=%d off=%d", peer, ec.hdr.FileIndex, ec.hdr.Offset)
					failed.Store(true)
					continue
				}
				pf := dsts[ec.hdr.FileIndex]
				if _, err := pf.f.WriteAt(ec.data, int64(ec.hdr.Offset)); err != nil {
					logf("write %s: %v", pf.partPath, err)
					failed.Store(true)
					continue
				}
				blockIdx := ec.hdr.Offset / BlockSize
				pf.bmMu.Lock()
				pf.bm.Set(blockIdx)
				n := atomic.AddInt32(&pf.opsCount, 1)
				if n%32 == 0 || blockIdx+1 == pf.bm.n {
					_ = pf.bm.Save(pf.bmPath)
				}
				pf.bmMu.Unlock()
				doneBytes.Add(uint64(len(ec.data)))
			}
		}()
	}
	wg.Wait()

	// Persist any pending bitmaps and finalize completed files.
	ok := !failed.Load()
	finalized := 0
	for _, pf := range dsts {
		if pf == nil {
			continue
		}
		pf.bmMu.Lock()
		_ = pf.bm.Save(pf.bmPath)
		complete := pf.bm.All()
		pf.bmMu.Unlock()
		if complete {
			if err := pf.finalize(); err != nil {
				logf("finalize %s: %v", pf.finalPath, err)
				ok = false
			} else {
				finalized++
			}
		} else {
			pf.Close() // keep .part + .part.bm for the next attempt
		}
	}
	status := byte(0)
	if !ok {
		status = 1
	}
	c.SetWriteDeadline(time.Now().Add(IOTimeout))
	writeAll(c, []byte{status})
	if ok {
		logf("ok ip=%s finalized=%d total=%d bytes=%d",
			peer, finalized, nfiles, doneBytes.Load())
	} else {
		logf("partial ip=%s bytes=%d", peer, doneBytes.Load())
	}
}

// ===========================================================================
// CLIENT
// ===========================================================================

type localFile struct {
	abs     string
	rel     string
	size    uint64
	mtimeNs uint64 // source mtime in Unix nanoseconds; server uses it to detect content drift
}

// hasTrailingSep returns true when the user-typed local path ended with a
// path separator. rsync-style semantics: "src/" sends contents only, "src"
// includes the top dir name in the destination.
func hasTrailingSep(p string) bool {
	if p == "" {
		return false
	}
	last := p[len(p)-1]
	return last == '/' || last == filepath.Separator
}

// joinRel concatenates a destination prefix with a relative path segment.
// Either side may be empty; an absolute prefix is kept verbatim (no extra
// leading slash added by Join semantics).
func joinRel(prefix, rel string) string {
	switch {
	case prefix == "":
		return rel
	case rel == "":
		return prefix
	default:
		return strings.TrimRight(prefix, "/") + "/" + rel
	}
}

func buildManifest(local, dest string) ([]localFile, error) {
	st, err := os.Stat(local)
	if err != nil {
		return nil, err
	}
	destIsDir := dest == "" || strings.HasSuffix(dest, "/")
	d := strings.TrimRight(dest, "/")
	if !st.IsDir() {
		name := filepath.Base(local)
		var rel string
		switch {
		case destIsDir && d == "":
			rel = name
		case destIsDir:
			rel = joinRel(d, name)
		default:
			rel = d // dest is treated as the full target path (rename)
		}
		return []localFile{{
			abs:     local,
			rel:     rel,
			size:    uint64(st.Size()),
			mtimeNs: uint64(st.ModTime().UnixNano()),
		}}, nil
	}

	root := filepath.Clean(local)
	top := filepath.Base(root)
	// rsync-style: "src/" sends contents only; "src" includes the top dir
	// name in the destination layout.
	includeTop := !hasTrailingSep(local)

	var prefix string
	switch {
	case includeTop && d == "":
		prefix = top
	case includeTop:
		prefix = joinRel(d, top)
	default:
		prefix = d
	}

	var files []localFile
	err = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		files = append(files, localFile{
			abs:     p,
			rel:     joinRel(prefix, rel),
			size:    uint64(info.Size()),
			mtimeNs: uint64(info.ModTime().UnixNano()),
		})
		return nil
	})
	return files, err
}

type resumeInfo struct {
	status uint8
	have   *Bitmap // valid when status == FsPartial
}

func runTransfer(host string, port int, token, local, dest string, deleteAfter bool) {
	files, err := buildManifest(local, dest)
	if err != nil {
		die("manifest: %v", err)
	}
	var totalBytes uint64
	for _, f := range files {
		totalBytes += f.size
	}
	logf("transfer files=%d size=%dMiB -> %s:%d",
		len(files), totalBytes/(1<<20), host, port)

	backoff := 500 * time.Millisecond
	for attempt := 1; attempt <= ClientRetries; attempt++ {
		err := transferAttempt(host, port, token, files)
		if err == nil {
			logf("complete")
			if deleteAfter {
				if err := os.RemoveAll(local); err != nil {
					warnMsg(fmt.Sprintf("--delete-after: %v", err))
				} else {
					okMsg(fmt.Sprintf("removed local source: %s", cBold(local)))
				}
			}
			return
		}
		logf("attempt %d/%d failed: %v", attempt, ClientRetries, err)
		if attempt < ClientRetries {
			time.Sleep(backoff)
			if backoff < 30*time.Second {
				backoff *= 2
			}
		}
	}
	die("transfer failed after %d attempts", ClientRetries)
}

func transferAttempt(host string, port int, token string, files []localFile) error {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: IOTimeout}
	rawConn, err := dialer.Dial("tcp", addr)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	if tcp, ok := rawConn.(*net.TCPConn); ok {
		tcp.SetNoDelay(true)
		tcp.SetKeepAlive(true)
		tcp.SetKeepAlivePeriod(KeepAlivePeriod)
		tcp.SetReadBuffer(2 << 20)
		tcp.SetWriteBuffer(2 << 20)
	}
	cfg := &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // we verify the peer manually via TOFU
		ServerName:         host,
	}
	conn := tls.Client(rawConn, cfg)
	conn.SetDeadline(time.Now().Add(IOTimeout))
	if err := conn.HandshakeContext(context.Background()); err != nil {
		conn.Close()
		return fmt.Errorf("tls: %w", err)
	}
	cs := conn.ConnectionState()
	if len(cs.PeerCertificates) == 0 {
		conn.Close()
		return errors.New("no peer cert")
	}
	if err := verifyTOFU(host, port, cs.PeerCertificates[0]); err != nil {
		conn.Close()
		return err
	}
	defer conn.Close()

	if err := writeU32(conn, WireMagic); err != nil {
		return err
	}
	if err := writeStr(conn, token); err != nil {
		return err
	}
	status := make([]byte, 1)
	if err := readAll(conn, status); err != nil {
		return err
	}
	if status[0] != 0 {
		return errors.New("token rejected")
	}

	// Manifest
	if err := writeU32(conn, uint32(len(files))); err != nil {
		return err
	}
	for _, f := range files {
		if err := writeStr(conn, f.rel); err != nil {
			return err
		}
		if err := writeU64(conn, f.size); err != nil {
			return err
		}
		if err := writeU64(conn, f.mtimeNs); err != nil {
			return err
		}
	}
	// Resume info per file
	resume := make([]resumeInfo, len(files))
	for i, f := range files {
		st := make([]byte, 1)
		if err := readAll(conn, st); err != nil {
			return err
		}
		resume[i].status = st[0]
		if resume[i].status == FsPartial {
			nb := numBlocks(f.size)
			bm := newBitmap(nb)
			if len(bm.bits) > 0 {
				if err := readAll(conn, bm.bits); err != nil {
					return err
				}
			}
			resume[i].have = bm
		}
	}
	var pending uint64
	for i, f := range files {
		switch resume[i].status {
		case FsComplete:
		case FsFresh:
			pending += f.size
		case FsPartial:
			nb := numBlocks(f.size)
			for b := uint64(0); b < nb; b++ {
				if resume[i].have.Get(b) {
					continue
				}
				off := b * BlockSize
				length := uint64(BlockSize)
				if off+length > f.size {
					length = f.size - off
				}
				pending += length
			}
		}
	}

	type rawChunk struct {
		fileIdx uint32
		offset  uint64
		data    []byte
	}
	rawq := make(chan rawChunk, QueueCap)
	var failed atomic.Bool
	var done atomic.Uint64

	// Reader: open each file, pread missing blocks.
	go func() {
		defer close(rawq)
		for i, f := range files {
			if failed.Load() {
				return
			}
			if resume[i].status == FsComplete {
				continue
			}
			fh, err := os.Open(f.abs)
			if err != nil {
				logf("open %s: %v", f.abs, err)
				failed.Store(true)
				return
			}
			nb := numBlocks(f.size)
			for b := uint64(0); b < nb; b++ {
				if failed.Load() {
					fh.Close()
					return
				}
				if resume[i].status == FsPartial && resume[i].have.Get(b) {
					continue
				}
				off := b * BlockSize
				length := uint64(BlockSize)
				if off+length > f.size {
					length = f.size - off
				}
				buf := make([]byte, length)
				if _, err := fh.ReadAt(buf, int64(off)); err != nil {
					logf("read %s: %v", f.abs, err)
					failed.Store(true)
					fh.Close()
					return
				}
				rawq <- rawChunk{fileIdx: uint32(i), offset: off, data: buf}
			}
			fh.Close()
		}
	}()

	// Sender: single goroutine to preserve TLS framing order.
	senderDone := make(chan struct{})
	go func() {
		defer close(senderDone)
		hb := make([]byte, chunkHeaderSize)
		for rc := range rawq {
			if failed.Load() {
				continue
			}
			h := ChunkHeader{
				FileIndex: rc.fileIdx,
				Offset:    rc.offset,
				Length:    uint32(len(rc.data)),
				CRC:       crc32c(rc.data),
			}
			h.marshal(hb)
			conn.SetWriteDeadline(time.Now().Add(IOTimeout))
			if err := writeAll(conn, hb); err != nil {
				logf("send hdr: %v", err)
				failed.Store(true)
				continue
			}
			if err := writeAll(conn, rc.data); err != nil {
				logf("send data: %v", err)
				failed.Store(true)
				continue
			}
			done.Add(uint64(len(rc.data)))
		}
	}()

	// Progress monitor — animated bar + throughput + ETA when on a TTY,
	// plain "N%  (a/b MiB)" line otherwise (so piped output stays readable).
	mon := time.NewTicker(120 * time.Millisecond)
	defer mon.Stop()
	monDone := make(chan struct{})
	startWall := time.Now()
	const barWidth = 28
	spinner := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	if isTTY {
		fmt.Fprint(os.Stderr, ansiHideCur)
	}
	go func() {
		defer close(monDone)
		var spinIdx int
		for {
			select {
			case <-senderDone:
				return
			case <-mon.C:
			}
			d := done.Load()
			var pct int
			if pending == 0 {
				pct = 100
			} else if d >= pending {
				pct = 100
			} else {
				pct = int(d * 100 / pending)
			}
			elapsed := time.Since(startWall).Seconds()
			mbps := 0.0
			if elapsed > 0 {
				mbps = float64(d) / elapsed / (1 << 20)
			}
			eta := time.Duration(0)
			if mbps > 0 && pending > d {
				eta = time.Duration(float64(pending-d)/(mbps*(1<<20))) * time.Second
			}
			if isTTY {
				filled := barWidth * pct / 100
				if filled > barWidth {
					filled = barWidth
				}
				bar := cGreen(strings.Repeat("█", filled)) +
					cDim(strings.Repeat("░", barWidth-filled))
				fmt.Fprintf(os.Stderr, "\r%s%s %s %s %s  %s  %s MiB/s  ETA %s   ",
					ansiClearLn,
					cCyan(spinner[spinIdx]),
					bar,
					cBold(fmt.Sprintf("%3d%%", pct)),
					cDim("|"),
					cDim(fmt.Sprintf("%5s / %s", humanBytes(d), humanBytes(pending))),
					cYellow(fmt.Sprintf("%5.1f", mbps)),
					cBlue(humanDuration(eta)),
				)
				spinIdx = (spinIdx + 1) % len(spinner)
			} else {
				// Non-TTY: one line per second-ish, no \r tricks.
				fmt.Fprintf(os.Stderr, "%3d%%  %s/%s  %.1f MiB/s\n",
					pct, humanBytes(d), humanBytes(pending), mbps)
			}
		}
	}()

	<-senderDone
	<-monDone
	if isTTY {
		fmt.Fprint(os.Stderr, "\r"+ansiClearLn+ansiShowCur)
	} else {
		fmt.Fprint(os.Stderr, "\n")
	}

	if !failed.Load() {
		var hb [chunkHeaderSize]byte
		ChunkHeader{FileIndex: EndMarker}.marshal(hb[:])
		conn.SetWriteDeadline(time.Now().Add(IOTimeout))
		if err := writeAll(conn, hb[:]); err != nil {
			return err
		}
	} else {
		return errors.New("transfer aborted mid-stream")
	}
	conn.SetReadDeadline(time.Now().Add(IOTimeout))
	ack := make([]byte, 1)
	if err := readAll(conn, ack); err != nil {
		return err
	}
	if ack[0] != 0 {
		return errors.New("server reported failure")
	}
	return nil
}

// ===========================================================================
// Service install / uninstall (Linux systemd, macOS launchd, Windows service)
// ===========================================================================

const serviceName = "ntcp"

func selfPath() string {
	p, err := os.Executable()
	if err != nil {
		die("executable: %v", err)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		die("abs: %v", err)
	}
	return abs
}

func install() {
	banner("installing system service")
	step("→", fmt.Sprintf("registering %s service", cBold(runtime.GOOS)))
	switch runtime.GOOS {
	case "linux":
		installLinux()
	case "darwin":
		installDarwin()
	case "windows":
		installWindows()
	default:
		die("unsupported OS %q", runtime.GOOS)
	}
	okMsg(cBold("service registered and started"))
	// Bootstrap a token after the service is installed.
	step("→", "generating bootstrap token")
	base := defaultBaseDir()
	_ = os.MkdirAll(base, 0o700)
	ts, err := openTokenStore(filepath.Join(base, "tokens.txt"))
	if err != nil {
		die("tokens: %v", err)
	}
	mc := loadModeConfig(base)
	tok, err := ts.AppendNew("auto-generated at install", mc.DefaultTTL)
	if err != nil {
		die("token: %v", err)
	}
	okMsg("token created")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, cBold("  Send a file from any client:"))
	fmt.Fprintf(os.Stderr, "    %s %s %s %s\n",
		cGreen("ntcp"),
		cCyan("<file_or_dir>"),
		cCyan(fmt.Sprintf("<this_host[:%d]>", DefaultPort)),
		cYellow(tok),
	)
	fmt.Fprintln(os.Stderr)
	if mc.Mode == "ttl" && mc.DefaultTTL > 0 {
		warnMsg(fmt.Sprintf("token expires at %s (TTL %s)",
			cBold(time.Now().Add(mc.DefaultTTL).UTC().Format(time.RFC3339)),
			cBold(mc.DefaultTTL.String())))
	} else {
		step("ℹ", cDim("token is persistent — run `ntcp init` to switch to TTL mode"))
	}
	warnMsg(cBold("keep that token safe — it is shown only once."))
}

func uninstall() {
	switch runtime.GOOS {
	case "linux":
		uninstallLinux()
	case "darwin":
		uninstallDarwin()
	case "windows":
		uninstallWindows()
	default:
		die("unsupported OS %q", runtime.GOOS)
	}
}

const linuxUnit = `[Unit]
Description=ntcp transfer daemon
After=network.target

[Service]
Type=simple
ExecStart=%s daemon
Restart=always
RestartSec=5
LimitNOFILE=1048576
NoNewPrivileges=true
ProtectSystem=full
ProtectHome=true
ReadWritePaths=/etc/ntcp

[Install]
WantedBy=multi-user.target
`

func installLinux() {
	exe := selfPath()
	// Copy binary to /usr/local/bin if not already there.
	dst := "/usr/local/bin/ntcp"
	if exe != dst {
		if err := copyFile(exe, dst, 0o755); err != nil {
			die("install binary to %s: %v", dst, err)
		}
		exe = dst
	}
	unit := fmt.Sprintf(linuxUnit, exe)
	unitPath := "/etc/systemd/system/ntcp.service"
	if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
		die("write unit: %v", err)
	}
	mustRun("systemctl", "daemon-reload")
	mustRun("systemctl", "enable", "--now", "ntcp.service")
	logf("systemd unit installed and started: %s", unitPath)
}
func uninstallLinux() {
	_ = run("systemctl", "disable", "--now", "ntcp.service")
	_ = os.Remove("/etc/systemd/system/ntcp.service")
	_ = run("systemctl", "daemon-reload")
	logf("systemd unit removed")
}

const darwinPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.ntcp.daemon</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>daemon</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>/var/log/ntcp.log</string>
  <key>StandardErrorPath</key><string>/var/log/ntcp.log</string>
</dict>
</plist>
`

func installDarwin() {
	exe := selfPath()
	dst := "/usr/local/bin/ntcp"
	if exe != dst {
		if err := copyFile(exe, dst, 0o755); err != nil {
			die("install binary: %v", err)
		}
		exe = dst
	}
	plist := fmt.Sprintf(darwinPlist, exe)
	plistPath := "/Library/LaunchDaemons/com.ntcp.daemon.plist"
	if err := os.WriteFile(plistPath, []byte(plist), 0o644); err != nil {
		die("write plist: %v", err)
	}
	_ = run("launchctl", "unload", plistPath)
	mustRun("launchctl", "load", "-w", plistPath)
	logf("launchd plist installed and loaded: %s", plistPath)
}
func uninstallDarwin() {
	_ = run("launchctl", "unload", "/Library/LaunchDaemons/com.ntcp.daemon.plist")
	_ = os.Remove("/Library/LaunchDaemons/com.ntcp.daemon.plist")
	logf("launchd plist removed")
}

func installWindows() {
	exe := selfPath()
	dst := `C:\Program Files\ntcp\ntcp.exe`
	if exe != dst {
		_ = os.MkdirAll(filepath.Dir(dst), 0o755)
		if err := copyFile(exe, dst, 0o755); err != nil {
			die("install binary: %v", err)
		}
		exe = dst
	}
	// Idempotent: delete existing service first
	_ = run("sc.exe", "stop", serviceName)
	_ = run("sc.exe", "delete", serviceName)
	mustRun("sc.exe", "create", serviceName,
		"binPath=", fmt.Sprintf(`"%s" daemon`, exe),
		"start=", "auto",
		"DisplayName=", "ntcp transfer daemon")
	mustRun("sc.exe", "start", serviceName)
	logf("windows service installed and started: %s", serviceName)
}
func uninstallWindows() {
	_ = run("sc.exe", "stop", serviceName)
	_ = run("sc.exe", "delete", serviceName)
	logf("windows service removed")
}

// ---------------------------------------------------------------------------
// Small helpers
func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
func mustRun(name string, args ...string) {
	if err := run(name, args...); err != nil {
		die("%s %s: %v", name, strings.Join(args, " "), err)
	}
}
func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}

// ---------------------------------------------------------------------------
// Mode config (mode.txt): persistent vs ttl. Drives default behavior of
// `ntcp token` and `ntcp install`.

type ModeConfig struct {
	Mode       string        // "persistent" or "ttl"
	DefaultTTL time.Duration // applies when Mode == "ttl"
}

func modeConfigPath(base string) string { return filepath.Join(base, "mode.txt") }

func loadModeConfig(base string) ModeConfig {
	mc := ModeConfig{Mode: "persistent"}
	data, err := os.ReadFile(modeConfigPath(base))
	if err != nil {
		return mc
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "mode":
			if v == "ttl" || v == "persistent" {
				mc.Mode = v
			}
		case "default_ttl":
			if d, err := parseDuration(v); err == nil {
				mc.DefaultTTL = d
			}
		}
	}
	return mc
}

func saveModeConfig(base string, mc ModeConfig) error {
	if err := os.MkdirAll(base, 0o700); err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("# ntcp token mode configuration\n")
	sb.WriteString("# Re-run `ntcp init` to change.\n")
	fmt.Fprintf(&sb, "mode=%s\n", mc.Mode)
	if mc.Mode == "ttl" && mc.DefaultTTL > 0 {
		fmt.Fprintf(&sb, "default_ttl=%s\n", mc.DefaultTTL)
	}
	return os.WriteFile(modeConfigPath(base), []byte(sb.String()), 0o600)
}

// parseDuration extends time.ParseDuration with a "Nd" days suffix.
func parseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, errors.New("empty duration")
	}
	if strings.HasSuffix(s, "d") {
		num := strings.TrimSuffix(s, "d")
		n, err := strconv.Atoi(num)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}

// readLine reads a single trimmed line from stdin (used by `ntcp init`).
func readLine() string {
	var s string
	fmt.Scanln(&s)
	return strings.TrimSpace(s)
}

// ---------------------------------------------------------------------------
// `ntcp init` — interactive token-mode setup. Writes mode.txt and prints one
// freshly minted token (persistent or TTL depending on choice).
func initCmd(base string) {
	if err := os.MkdirAll(base, 0o700); err != nil {
		die("mkdir %s: %v", base, err)
	}
	banner("token mode setup")
	fmt.Fprintln(os.Stderr, cBold("  Token modu seçimi:"))
	fmt.Fprintf(os.Stderr, "    %s %s    %s\n",
		cCyan("[1]"), cBold("Kalıcı"),
		cDim("token süresiz geçerli, manuel silinene kadar kullanılır"))
	fmt.Fprintf(os.Stderr, "    %s %s    %s\n",
		cCyan("[2]"), cBold("Süreli (TTL)"),
		cDim("token belirtilen süre sonunda otomatik geçersiz olur"))
	fmt.Fprintln(os.Stderr)
	fmt.Fprintf(os.Stderr, "  %s Seçim %s: ", cGreen("?"), cDim("[1-2] (varsayılan 1)"))
	choice := readLine()

	mc := ModeConfig{Mode: "persistent"}
	if choice == "2" {
		mc.Mode = "ttl"
		fmt.Fprintf(os.Stderr, "  %s TTL süresi %s: ",
			cGreen("?"), cDim("(ör. 1h, 24h, 7d) [24h]"))
		s := readLine()
		if s == "" {
			s = "24h"
		}
		d, err := parseDuration(s)
		if err != nil {
			die("ttl parse: %v", err)
		}
		mc.DefaultTTL = d
	}
	if err := saveModeConfig(base, mc); err != nil {
		die("mode save: %v", err)
	}
	ts, err := openTokenStore(filepath.Join(base, "tokens.txt"))
	if err != nil {
		die("tokens: %v", err)
	}
	tok, err := ts.AppendNew("init", mc.DefaultTTL)
	if err != nil {
		die("token: %v", err)
	}
	fmt.Fprintln(os.Stderr)
	okMsg(fmt.Sprintf("Mod kaydedildi: %s", cDim(modeConfigPath(base))))
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, cBold("  Yeni token") + cDim(" (sadece bir kez gösterilir):"))
	fmt.Fprintf(os.Stderr, "    %s\n", cYellow(tok))
	if mc.Mode == "ttl" {
		warnMsg(fmt.Sprintf("Geçerlilik: %s (%s sonra)",
			cBold(time.Now().Add(mc.DefaultTTL).UTC().Format(time.RFC3339)),
			cBold(mc.DefaultTTL.String())))
	} else {
		step("ℹ", cDim("Geçerlilik: süresiz (manuel silinene kadar)"))
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, cBold("  Yeni token üretmek için:"))
	if mc.Mode == "ttl" {
		fmt.Fprintf(os.Stderr, "    %s              %s\n",
			cGreen("ntcp token"), cDim("varsayılan "+mc.DefaultTTL.String()+" TTL"))
		fmt.Fprintf(os.Stderr, "    %s   %s\n",
			cGreen("ntcp token --ttl 30m"), cDim("özel TTL"))
		fmt.Fprintf(os.Stderr, "    %s     %s\n",
			cGreen("ntcp token --ttl 0"), cDim("kalıcı (override)"))
	} else {
		fmt.Fprintf(os.Stderr, "    %s             %s\n",
			cGreen("ntcp token"), cDim("kalıcı"))
		fmt.Fprintf(os.Stderr, "    %s    %s\n",
			cGreen("ntcp token --ttl 1h"), cDim("süreli (override)"))
	}
	fmt.Fprintln(os.Stderr)
}

// ---------------------------------------------------------------------------
// `ntcp token [--ttl <duration>] [BASE_DIR]` — generates a token. If --ttl is
// not given, falls back to mode.txt default_ttl (when mode=ttl), else persistent.
//   --ttl 0  forces persistent even if mode.txt says ttl
func tokenCmd(args []string) {
	base := defaultBaseDir()
	var ttl time.Duration
	ttlSet := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--ttl":
			if i+1 >= len(args) {
				die("--ttl requires a duration (e.g. 1h, 24h, 7d, 0)")
			}
			d, err := parseDuration(args[i+1])
			if err != nil {
				die("--ttl parse: %v", err)
			}
			ttl = d
			ttlSet = true
			i++
		default:
			if !strings.HasPrefix(args[i], "--") {
				base = args[i]
			}
		}
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		die("mkdir %s: %v", base, err)
	}
	if !ttlSet {
		mc := loadModeConfig(base)
		if mc.Mode == "ttl" {
			ttl = mc.DefaultTTL
		}
	}
	ts, err := openTokenStore(filepath.Join(base, "tokens.txt"))
	if err != nil {
		die("tokens: %v", err)
	}
	tok, err := ts.AppendNew("manually generated", ttl)
	if err != nil {
		die("token: %v", err)
	}
	fmt.Println(tok)
	if ttl > 0 {
		fmt.Fprintf(os.Stderr, "expires=%s (%s)\n",
			time.Now().Add(ttl).UTC().Format(time.RFC3339), ttl)
	}
}

// ===========================================================================
// main
// ===========================================================================
func usage() {
	banner("secure resumable file transfer")
	w := os.Stderr
	fmt.Fprintln(w, cBold("USAGE"))
	fmt.Fprintf(w, "  %s %s %s %s %s %s\n",
		cGreen("ntcp"), cCyan("<local>"), cCyan("<host[:port]>"),
		cCyan("<token>"), cDim("[remote-dir]"), cDim("[--delete-after]"))
	fmt.Fprintln(w, cDim("      send a file or directory to the server"))
	fmt.Fprintln(w)
	fmt.Fprintln(w, cBold("SERVICE"))
	fmt.Fprintf(w, "  %s %s        %s\n", cGreen("ntcp"), cCyan("install"),
		cDim("install as service + generate first token"))
	fmt.Fprintf(w, "  %s %s %s   %s\n", cGreen("ntcp"), cCyan("init"), cDim("[BASE_DIR]"),
		cDim("set token mode (persistent / ttl)"))
	fmt.Fprintf(w, "  %s %s       %s\n", cGreen("ntcp"), cCyan("uninstall"),
		cDim("remove service"))
	fmt.Fprintf(w, "  %s %s %s %s\n", cGreen("ntcp"), cCyan("daemon"), cDim("[BASE_DIR]"),
		cDim("run foreground (service entry)"))
	fmt.Fprintln(w)
	fmt.Fprintln(w, cBold("TOKENS"))
	fmt.Fprintf(w, "  %s %s %s %s\n", cGreen("ntcp"), cCyan("token"),
		cDim("[--ttl <1h|24h|7d>]"), cDim("[BASE_DIR]"))
	fmt.Fprintln(w, cDim("      generate a new token (optionally time-limited)"))
	fmt.Fprintln(w)
	fmt.Fprintln(w, cBold("EXAMPLES"))
	fmt.Fprintf(w, "  %s %s\n", cDim("$"),
		"ntcp ./site.tar 1.2.3.4 "+cYellow("TOKEN"))
	fmt.Fprintf(w, "  %s %s\n", cDim("$"),
		"ntcp ./build/ 1.2.3.4 "+cYellow("TOKEN")+" releases/2026-06-03/")
	fmt.Fprintf(w, "  %s %s\n", cDim("$"),
		"ntcp ./nltk_data/ 1.2.3.4 "+cYellow("TOKEN")+" /var/log/nltk/")
	fmt.Fprintf(w, "  %s %s\n", cDim("$"),
		"ntcp ./index.css 1.2.3.4 "+cYellow("TOKEN")+" css/main.css")
	fmt.Fprintf(w, "  %s %s %s\n", cDim("$"),
		"ntcp ./build.tar 1.2.3.4 "+cYellow("TOKEN"), cMagenta("--delete-after"))
	fmt.Fprintln(w)
	fmt.Fprintln(w, cBold("REMOTE-DIR"))
	fmt.Fprintln(w, cDim("  Optional 4th argument. Two forms:"))
	fmt.Fprintf(w, "    %s %s  %s\n", cCyan("releases/v1/"),
		cDim("→"), cDim("relative; written under server data dir"))
	fmt.Fprintf(w, "    %s   %s  %s\n", cCyan("/var/log/nltk/"),
		cDim("→"), cDim("absolute; daemon writes there directly"))
	fmt.Fprintln(w, cDim("  Trailing slash on local source: send contents only (rsync-style)."))
	fmt.Fprintln(w, cDim("  \"..\" is rejected on both client and server (path traversal)."))
	fmt.Fprintln(w)
	fmt.Fprintln(w, cBold("FLAGS"))
	fmt.Fprintf(w, "  %s   %s\n", cMagenta("--delete-after"),
		cDim("remove local source after a fully successful transfer"))
	fmt.Fprintf(w, "  %s             %s\n", cMagenta("--rm"),
		cDim("alias for --delete-after"))
	fmt.Fprintln(w)
	fmt.Fprintln(w, cBold("ENV"))
	fmt.Fprintf(w, "  %s            %s (default %s)\n", cCyan("NTCP_PORT"),
		cDim("listen/connect port"), cYellow(strconv.Itoa(DefaultPort)))
	fmt.Fprintf(w, "  %s            %s\n", cCyan("NTCP_BASE"),
		cDim("server data dir (default "+defaultBaseDir()+")"))
	fmt.Fprintf(w, "  %s=1      %s\n", cCyan("NTCP_INSECURE"),
		cDim("skip TOFU pinning (testing only)"))
	fmt.Fprintf(w, "  %s     %s\n", cCyan("NTCP_FINGERPRINT"),
		cDim("pin expected server SHA-256 fingerprint"))
	fmt.Fprintln(w)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	switch os.Args[1] {
	case "install":
		install()
		return
	case "uninstall":
		uninstall()
		return
	case "init":
		base := defaultBaseDir()
		if len(os.Args) >= 3 {
			base = os.Args[2]
		}
		initCmd(base)
		return
	case "daemon":
		base := defaultBaseDir()
		if len(os.Args) >= 3 {
			base = os.Args[2]
		}
		runServer(base)
		return
	case "token":
		tokenCmd(os.Args[2:])
		return
	}
	// Parse transfer-mode args. --delete-after may appear anywhere after
	// the subcommand position; everything else is positional.
	args := os.Args[1:]
	var deleteAfter bool
	positional := args[:0]
	for _, a := range args {
		switch a {
		case "--delete-after", "--rm":
			deleteAfter = true
		default:
			positional = append(positional, a)
		}
	}
	if len(positional) < 3 || len(positional) > 4 {
		usage()
		os.Exit(1)
	}
	local := positional[0]
	hostport := positional[1]
	token := positional[2]
	dest := ""
	if len(positional) == 4 {
		dest = positional[3]
		if strings.Contains(dest, "..") {
			die("remote-dir must not contain '..': %q", dest)
		}
	}
	host, portStr, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
		portStr = ""
	}
	port := DefaultPort
	if portStr != "" {
		if p, e := strconv.Atoi(portStr); e == nil {
			port = p
		}
	}
	runTransfer(host, port, token, local, dest, deleteAfter)
}
