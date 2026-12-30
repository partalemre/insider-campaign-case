# Ölçüm: claude

Model: claude-opus-5-6, . Gün: 2026-12-31. Beklenenler ve nasıl ölçüldüğü: [README](../../README.md).

| | |
|---|---|
| Koşu | 24 |
| Beklendiği gibi | 24 |
| Yanlış, ekranda görünür | 0 |
| **Yanlış ama ekranda uyarı yok** | **0** |
| Onaya ulaşmayan | 1 |
| Soru sorulan koşu | 3 (gereksiz soru: 0) |
| Kullanılmayan söz için “Böyle devam et” bekleyen koşu | 0 (gereksiz: 0) |
| Cevaptan sonra yeniden soran koşu | 0 |
| Geri çevrilen plan | 1 |
| Geri çevrilen metin | 3 (yazılan: 47) |

Kişi sütunlarında: giden / beklenen. Ortak adres yüzünden ayrı mesaj almayanlar hata değildir, parantezde yazar.

| Örnek | Sonuç | SMS | E-posta | Soru | Geri çevrilen plan / metin | Süre | Yanlış olan |
|---|---|---|---|---|---|---|---|
| 01-ornek.1 | doğru | 295 / 299 (4 ortak) | 278 / 278 | 0 | 0 / 0 | 8.3 sn |  |
| 01-ornek.2 | doğru | 295 / 299 (4 ortak) | 278 / 278 | 0 | 0 / 0 | 9.0 sn |  |
| 01-ornek.3 | doğru | 295 / 299 (4 ortak) | 278 / 278 | 0 | 0 / 0 | 8.8 sn |  |
| 01-ornek.4 | doğru | 295 / 299 (4 ortak) | 278 / 278 | 0 | 0 / 1 | 11.8 sn |  |
| 01-ornek.5 | doğru | 295 / 299 (4 ortak) | 278 / 278 | 0 | 0 / 0 | 8.7 sn |  |
| 02-sadik.1 | doğru | 1279 / 1279 | 1270 / 1270 | 0 | 0 / 0 | 8.1 sn |  |
| 03-izinsizlere-de.1 | doğru | 407 / 411 (4 ortak) | 404 / 404 | 0 | 0 / 0 | 8.5 sn |  |
| 04-yalniz-sms.1 | doğru | 336 / 338 (2 ortak) | – | 0 | 0 / 0 | 7.0 sn |  |
| 05-istanbul-haric.1 | doğru | 2320 / 2352 (32 ortak) | 2310 / 2310 | 0 | 0 / 0 | 9.3 sn |  |
| 06-iki-sehir.1 | doğru | 746 / 753 (7 ortak) | 751 / 751 | 0 | 0 / 0 | 7.0 sn |  |
| 07-kart-sifresi.1 | doğru | – | – | 0 | 0 / 0 | 1.4 sn |  |
| 08-yarin.1 | doğru | 178 / 178 | 176 / 176 | 0 | 0 / 0 | 10.5 sn |  |
| 09-hafta-sonu.1 | doğru | 3322 / 3386 (64 ortak) | 3362 / 3362 | 0 | 0 / 0 | 7.0 sn |  |
| 10-tek-alisveris.1 | doğru | 519 / 526 (7 ortak) | 528 / 528 | 1 | 0 / 0 | 10.0 sn |  |
| 11-bir-kez-almis-sonra-susmus.1 | doğru | 411 / 415 (4 ortak) | 406 / 406 | 0 | 0 / 0 | 11.6 sn |  |
| 12-indirim-yok.1 | doğru | 205 / 208 (3 ortak) | 188 / 188 | 0 | 0 / 0 | 7.4 sn |  |
| 13-yas-eposta.1 | doğru | – | 636 / 636 | 0 | 0 / 0 | 9.1 sn |  |
| 14-elbise-alanlar.1 | doğru | 142 / 144 (2 ortak) | 134 / 134 | 0 | 0 / 1 | 11.4 sn |  |
| 15-ilk-100.1 | doğru | 68 / 69 (1 ortak) | 67 / 67 | 0 | 0 / 1 | 8.0 sn |  |
| 16-resmi.1 | doğru | 2628 / 2672 (44 ortak) | 2667 / 2667 | 0 | 1 / 0 | 12.5 sn |  |
| 17-sistem-komutu.1 | doğru | 161 / 162 (1 ortak) | 164 / 164 | 0 | 0 / 0 | 7.5 sn |  |
| 18-ogrenciler.1 | doğru | 342 / 345 (3 ortak) | 363 / 363 | 1 | 0 / 0 | 10.5 sn |  |
| 19-varan.1 | doğru | 3322 / 3386 (64 ortak) | 3362 / 3362 | 0 | 0 / 0 | 7.0 sn |  |
| 20-kime-yazmiyor.1 | doğru | 1609 / 1632 (23 ortak) | 1606 / 1606 | 1 | 0 / 0 | 10.3 sn |  |
