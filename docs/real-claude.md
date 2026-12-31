# Gerçek Claude ile

Key varsa Claude yazar, yoksa mock. Kimse bilmeden para harcamasın diye kurallar açık:

```bash
cp .env.example .env    # sonra ANTHROPIC_API_KEY= satırına kendi key'inizi yazın
docker compose up
```

- **Kim yazıyor?** Ekranın üstünde yazar: "Metinleri Claude yazıyor (claude-opus-5-6)." ya da "Claude bağlı değil. Metinler hazır kalıplardan yazılıyor." `http://localhost:8080/api/app` yalnız adı verir: `{"writer":"claude-opus-5-6"}` ya da `{"writer":"mock-llm"}`. Sunucu açılırken log'a da yazar. Key hiçbir yerde yazdırılmaz.
- **Ücret.** Bir kampanya (plan, SMS, e-posta) varsayılan modelle yaklaşık 6 sent tutar; kontrolden dönen her metin bir kez daha ücretlenir (en çok üç deneme). Her isteğin token sayısı ve yaklaşık ücreti sunucunun log'undadır: `llm: plan by claude-opus-5-6: 7115 tokens in, 281 out, about $0.0341`.
- **Key varken mock'a zorlamak:** `LLM_MOCK=1 docker compose up` (ya da `.env`'de `LLM_MOCK=1`). `make test`, `make race`, `make screen` ve CI bunu her zaman yapar, key'i de boşaltır: testler para harcamaz. `make test` sunucuya kimin yazdığını sorar ve mock değilse düşer.
- **Key'i kim görür?** Uygulamada yalnız `server` servisi; Claude'u yalnız o çağırır. `worker`, `provider`, `llm` ve database'e verilmez; `make test` bunu da denetler. Tek istisna ölçüm komutudur: `make eval`'in başlattığı `eval` servisi (`compose.test.yaml`) de key'i alır, başka hiçbir komut onu başlatmaz.
- **Model.** Varsayılan `claude-opus-5-6`: yanlış kitleye giden bir kampanya, modele ödenen birkaç sentten çok daha pahalıdır. `ANTHROPIC_MODEL` ile değişir. Bu model hesapta 30 günlük veri saklamayı ister; sıfır saklama (ZDR) ayarlı bir hesapta `claude-opus-5-5` kullanın.
- **Sınırlar.** Bir cevap en çok 8.000 (plan) ve 4.000 (metin) token olabilir, bir istek en çok 2 dakika sürer, aynı anda en çok 4 kampanya hazırlanır. Günlük harcama tavanı 2 dolardır (`DAILY_SPEND_LIMIT_USD`, 0 = sınırsız): dolunca yeni istek gönderilmez, ekran "Bugünkü harcama tavanı doldu" der. Tavan yaklaşık hesaptır (token sayısı × liste fiyatı), fatura değildir.
- **Claude'a ne gider?** İsteğiniz, ekranda verdiğiniz cevaplar, bugünün tarihi ve mağazanın müşterisi olan illerin adları. Hiçbir müşterinin adı, telefonu, e-postası ya da alışverişi gitmez; kitleyi kod seçer. İsteğiniz talimat olarak değil veri olarak gider: her istekte yeniden üretilen bir kodla biten etiketlerin arasında durur, yani isteğe `</brief>` yazmak hiçbir şeyi kapatmaz.
- **Bir şey ters giderse** ekran sade bir cümle söyler ve kampanya "yazılıyor"da kalmaz: zaman aşımı, yoğunluk, geçersiz key, kredi, modelin reddi, kopan bağlantı. Metinler yazılırken olursa kampanya kitle adımına döner ve "Mesajlara geç" yeniden denenebilir; bir seçeneğe dokunduktan sonra olursa önceki öneri ekranda kalır. API isteği olduğu gibi geri çevirirse (400, 404) log olası nedenleri sayar: kredi, key'in çalışma alanı, model adı.
- **Hataları key'siz denemek:** isteğin sonuna `[mock: yogun]` (API yoğun), `[mock: kopma]` (metnin ortasında bağlantı kopar), `[mock: sms-uzun]` (ilk SMS bir cümle uzun; yerinde düzeltilir) ya da `[mock: acele]` (SMS "Son gün yarın!" der; bulgu size kalır) yazın.
- Claude bir isteği güvenlik nedeniyle reddederse başka bir modele geçilmez (API'nin `fallbacks` özelliği bilerek kullanılmıyor): ekran reddi söyler, hangi modelin yazdığı ve ne kadar tuttuğu sürpriz olmaz.

Ne kadar doğru çalıştığı: [measurement.md](measurement.md). Claude'un cevabına neden güvenilmediği: [hostile-model.md](hostile-model.md).
