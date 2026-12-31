# Whatsar API Reference

Base URL: `http://127.0.0.1:8080` (ganti sesuai deploy kamu)

## Autentikasi

Semua endpoint `/api/v1/*` membutuhkan header API key (mendukung Multi-API-Key per project dari **Admin → Pengaturan**):

```http
X-API-Key: wsk_your_api_key
```

- Rate limit API: **60 request/menit per API key** (`WHATSAR_RATE_LIMIT`).
- Rate limit login admin (`/admin/login`): **10 percobaan/menit per IP** (`WHATSAR_LOGIN_RATE_LIMIT`).
- Proteksi SSRF: URL webhook & media memblokir IP lokal/private & metadata cloud secara default (`WHATSAR_ALLOW_PRIVATE_URLS=false`). Set `true` jika integrasi mengarah ke server lokal (mis. Laragon/LAN).
- `/health` tidak membutuhkan API key. `/` otomatis redirect ke `/admin`.

---

## Format Response

```json
{
  "success": true,
  "data": {},
  "meta": { "request_id": "uuid" }
}
```

```json
{
  "success": false,
  "error": { "code": "VALIDATION_ERROR", "message": "..." },
  "meta": { "request_id": "uuid" }
}
```

---

## Endpoints

### `GET /health`

Health check + statistik (`uptime_seconds`, `sessions_total`, `sessions_connected`, `queue_pending`).

---

### Session & Lifecycle

| Method | Path | Deskripsi |
|--------|------|-----------|
| `POST` | `/api/v1/sessions` | Buat session baru (`name`, `device_preset`, `device_version`) |
| `GET` | `/api/v1/sessions` | List semua session |
| `GET` | `/api/v1/sessions/{id}` | Detail session (termasuk `device_preset`, `device_version`) |
| `GET` | `/api/v1/sessions/{id}/status` | Cek status koneksi sebelum kirim |
| `GET` | `/api/v1/sessions/{id}/pair/qr` | Aktifkan pairing QR & ambil PNG base64 (alias: `/qr`) |
| `POST` | `/api/v1/sessions/{id}/pair/phone` | Buat pairing code 8 karakter dari nomor WA |
| `POST` | `/api/v1/sessions/{id}/reconnect` | Muat ulang & sambungkan kembali session tanpa hapus riwayat |
| `POST` | `/api/v1/sessions/{id}/disconnect` | Putuskan koneksi sementara (`status: stopped`, tetap offline saat restart) |
| `POST` | `/api/v1/sessions/{id}/logout` | Logout perangkat WA & hapus kredensial tanpa hapus log pesan |
| `DELETE` | `/api/v1/sessions/{id}` | Hapus session permanen beserta media, webhook session, dan log pesan |

---

### Utility WhatsApp

#### `POST /api/v1/sessions/{id}/check-numbers`

Cek hingga 50 nomor sekaligus apakah terdaftar di WhatsApp.

```json
{ "phones": ["6281234567890", "+6289876543210"] }
```

**Response `data`:**
```json
[
  { "query": "6281234567890", "registered": true, "jid": "6281234567890@s.whatsapp.net" },
  { "query": "6289876543210", "registered": false }
]
```

#### `GET /api/v1/sessions/{id}/groups`

Ambil daftar grup WhatsApp yang diikuti session (untuk mendapatkan JID `@g.us`).

```json
[
  {
    "jid": "120363123456789012@g.us",
    "name": "Tim Operasional",
    "topic": "Koordinasi harian",
    "participant_count": 14,
    "is_announce": false,
    "is_locked": false
  }
]
```

---

### Pesan & Media

#### `POST /api/v1/messages/send`

Mendukung tipe: `text` (default), `image` (maks 16 MB), `document` (maks 64 MB), `video` (maks 32 MB), `audio` (maks 16 MB, opsional `ptt: true`), dan `location`.

**Teks:**
```json
{ "session_id": "uuid", "to": "6281234567890", "text": "Halo dari Whatsar!", "retry": true }
```

**Gambar / Dokumen / Video / Audio:**
```json
{
  "session_id": "uuid",
  "to": "6281234567890",
  "type": "video",
  "video_url": "https://example.com/demo.mp4",
  "caption": "Video produk"
}
```
```json
{
  "session_id": "uuid",
  "to": "6281234567890",
  "type": "audio",
  "audio_url": "https://example.com/voice.ogg",
  "ptt": true
}
```

**Lokasi:**
```json
{
  "session_id": "uuid",
  "to": "6281234567890",
  "type": "location",
  "latitude": -6.200000,
  "longitude": 106.816666,
  "location_name": "Monas Jakarta",
  "location_address": "Jakarta Pusat"
}
```

Field opsional untuk semua tipe: `image_base64`, `document_base64`, `video_base64`, `audio_base64`, `filename`, `mimetype`, `caption`, `reply_to`, `quoted_text`, `retry`.

#### `GET /api/v1/messages`

Query params: `session_id` (opsional), `direction` (`in`/`out`), `type`, `status`, `q` (pencarian), `limit` (maks 200), `offset`.

#### `GET /api/v1/media/{id}`

Download file media dari pesan masuk yang tersimpan di `data/media/` (memerlukan `X-API-Key`). Tambahkan `?download=1` untuk memaksa `Content-Disposition: attachment`.

---

### Antrian Retry

| Method | Path | Deskripsi |
|--------|------|-----------|
| `GET` | `/api/v1/queue?status=pending&limit=50&offset=0` | Daftar item antrian retry |
| `POST` | `/api/v1/queue/{id}/retry` | Jadwalkan ulang item agar langsung dicoba worker |
| `DELETE` | `/api/v1/queue/{id}` | Hapus item antrian |

---

### Webhook

| Method | Path | Deskripsi |
|--------|------|-----------|
| `GET` | `/api/v1/webhooks?session_id=...` | List semua webhook + status delivery terakhir |
| `POST` | `/api/v1/webhooks` | Daftarkan webhook baru |
| `PATCH` | `/api/v1/webhooks/{id}` | Edit `url`, `session_id`, `events`, `secret`, atau toggle `active` |
| `DELETE` | `/api/v1/webhooks/{id}` | Hapus webhook |
| `POST` | `/api/v1/webhooks/{id}/test` | Kirim ping test sinkron (`webhook.test`) & kembalikan status + latency |

**Events didukung:** `message.in`, `message.status` (delivered/read), `session.connected`, `session.disconnected`, `*`.

**Payload `message.in` (contoh media):**
```json
{
  "event": "message.in",
  "session_id": "uuid",
  "timestamp": "2026-06-16T10:00:00Z",
  "data": {
    "from": "6289876543210@s.whatsapp.net",
    "chat": "6289876543210@s.whatsapp.net",
    "body": "Bukti transfer",
    "message_id": "3EB0...",
    "type": "image",
    "is_group": false,
    "media_id": "media-uuid",
    "media_url": "/api/v1/media/media-uuid",
    "mimetype": "image/jpeg",
    "size_bytes": 104210
  }
}
```

Verifikasi HMAC: header `X-Whatsar-Signature: sha256=<hmac-sha256(body, secret)>`.
