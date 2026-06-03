---
name: feedback-emr-extension
description: Part uzantısı `.part` yerine `.emr` (+ bitmap `.emr.bm`) — proje brandingi
metadata:
  type: feedback
---

Resume sırasında oluşan geçici dosyalar `<final>.emr` (data) ve `<final>.emr.bm`
(bitmap) uzantılarını kullanır.

**Why:** `.part` jenerik; başka programlar (curl, aria2, web tarayıcılar) da
aynı uzantıyı kullanır → aynı dizinde çakışma ve yanlış-pozitif "resume var" tespiti.
`.emr` ntcp'ye özel; kullanıcı tarafından açıkça istendi.

**How to apply:**
- `ntcp.go` içinde `PartExt = ".emr"` ve `BitmapExt = ".emr.bm"` sabitleri.
- Tüm `pendingFile.partPath/bmPath` set/use noktaları bu sabitlere bağlı.
- Yorum satırlarında "(.part + .part.bm)" formatı görülürse "(.emr + .emr.bm)" olarak güncelle.
- `FsPartial` semantics değişmedi; sadece dosya adlandırması farklı.
- Eski `.part` dosyaları upgrade sonrası tanınmaz; kullanıcı manuel siler veya transferi yeniden başlatır (resume baştan).

İlgili: [[project-initial-build-2026-06-03]].
