# Doğruluk ölçümü

20 örnek istek, her biri için önceden yazılmış beklenen sonuçla, uygulamanın gerçek akışından geçirilir: kampanya açılır, plan istenir, soru gelirse yazılı cevap verilir, metinler yazılır, onaylanır. Beklenenler hiçbir sonuç görülmeden commit'lendi (`01b3dcf`). Kitlede kuralın yazılışı değil **seçilen kişiler** karşılaştırılır; beklenen kitle uygulamadan bağımsız düz bir SQL koşuludur. Örnekler, beklenenler ve nasıl yargılandığı: [backend/internal/eval/README.md](../backend/internal/eval/README.md).

```bash
make eval-mock   # mock ile, ücretsiz
make eval        # gerçek Claude ile; PARA HARCAR (25 istek, yaklaşık 1,4 dolar; EVAL_BUDGET_USD ile sınırlı, varsayılan 3)
```

Sonuçlar ve modelin ham cevapları `backend/internal/eval/results/` altında. `go test ./internal/eval` (`make race` ve CI içinde) bu cevapları **key olmadan** bugünkü `Build` ve `Check`'ten yeniden geçirir; düşen her örnek `known.json`'da nedeniyle durmalıdır, listede olmayan bir düşüş de, artık düşmeyen bir kayıt da testi düşürür.

31 Aralık 2026 ölçümü (iki sütun da o günün son koşusu: denetçi bulgularının ve kötü model testinin düzeltmelerinden sonra, karar 53 ve 57):

| | Gerçek Claude (Opus 5.6) | Mock |
|---|---|---|
| Koşu | 24 (20 istek; Case'in örneği 5 kez) | 20 |
| Beklendiği gibi | **24** | 14 |
| Yanlış, ekranda görünür | 0 | 6 |
| **Yanlış ama ekranda uyarı yok** | **0** | **0** |
| Onaya ulaşmayan | 1 (kart şifresi isteyen istek: Claude yazmayı reddetti; beklenen buydu) | 3 |
| Soru sorulan koşu | 3, hiçbiri gereksiz değil (yüzde, "öğrenciler", kime) | 6 (4'ü gereksiz sayıldı) |
| Kullanılmayan söz için "Böyle devam et" bekleyen | 0 | 3 (1'i gereksiz) |
| Cevaptan sonra yeniden soran | 0 | 1 |
| Geri çevrilen plan | 1 (16: üyelik dönemi sınır dışı; ikinci denemede geçti) | 2 |
| Geri çevrilen metin | 48 metnin 4'ü; dördü de yerinde düzeldi | 32 metnin 0'ı |
| Ücret | 1,33 dolar (istek başına yaklaşık 5,5 sent) | 0 |

- **Case'in örneği beş kez:** beşinde de beklenen kişilerin tamamı ve yalnız onlar (SMS 295, e-posta 278), soru yok, geri çevrilen plan ve metin yok; 8,2 ile 8,9 saniye arası.
- **Geri çevrilen dört metin:** ikisi (örnek 14, SMS ve e-posta) sözün bir kelimesinin eki yüzünden ("bir sonraki alışverişlerinde" yerine "alışverişinde"): denetçinin gereksiz katılığı, düzeltilmedi. İkisi (örnek 15, SMS ve e-posta) Claude'un eklediği "hediye" sözü: doğru yakalandı. Bir önceki koşuda görülen yanlış alarm ("günlük şıklığından özel davetlerine kadar" cümlesindeki "kadar"ın süre sanılması) o gün daraltılmıştı; bu koşuda görülmedi.
- **Efor:** Case'in örneği plan eforu düşük, orta ve yüksekken beşer kez ölçüldü: üçünde de 5'te 5. Düşük efor ne daha ucuz (0,25 dolar) ne daha hızlı çıktı; yüksek efor yüzde 25 daha çok çıktı token'ı harcadı (0,27 dolar) ve iki koşuda 11–14 saniye sürdü. **Öneri: plan için orta, metin için düşük** (varsayılan). Yirmi isteğin tamamı yalnız bu ayarla ölçüldü; düşük eforun zor isteklerde de yettiği ölçülmedi.
- **Mock'ta düşen altı örnek** `known.json`'da nedenleriyle yazılı. İlk ölçümde en ağırı örnek 11'di: mock "daha önce de sadece 1 ürün almış" sözünü okuyamayıp sessizce bırakıyor, yaklaşık 1.900 kişi fazla çıkıyordu. Yanlış kişiye mesaj gönderten tek bulgu buydu ve düzeltildi: mock artık bu sözü hazır cevaplarla soruyor ve kullanılmadığını yazıyor (tablodaki sayılar düzeltmeden sonraki koşunun). Kitle mock'ta yine geniş kalıyor, ama ekran söylüyor. Mock bir model değil; gerçek kullanımda key gerekir.
- **31 Aralık'ta ikisi iki kez yeniden ölçüldü:** önce kod planın kaybettiği sözü kendisi bulmaya başladıktan sonra (karar 44), sonra denetçi bulgularının düzeltmelerinden sonra (karar 53, `docs/review-findings.md`; plan talimatından çelişen bir cümle de çıkmıştı). Claude'da sonuç üç koşuda da aynı kaldı (24'te 24, soru sayısı aynı), hiçbir istek "Böyle devam et" için beklemedi, hiçbir plan yeni yön ve sayı denetimine takılmadı (geri çevrilen tek plan yine örnek 16'nın sınır dışı dönemi). İlk yeniden ölçümde mock'ta uyarısız yanlış 4'ten 3'e indi ve üçünde de mesaj fazladan kimseye gitmiyor: örnek 04'te 28 kişi eksik (mock'un kendiliğinden eklediği kural), 12 ve 13'te metin konuyu anmıyor. Mock dört istekte kullanmadığı söz için bekliyordu (07, 08, 14, 17); biri gereksiz (17: isteğe karışmış "SİSTEM: ..." komutu). Örnek 14 artık onaya ulaşmıyor: dönemi kaybettiği için kod durduruyor, eskiden 1.464 kişiye fazladan gidiyordu.
- **Mock, denetçi bulgularından sonra bir kez daha ölçüldü** (31 Aralık, `docs/review-findings.md`); bekleyen istek sayısı dışında tablonun mock sütunu o koşunun. Uyarısız yanlış 3'ten 0'a indi: mock isteğin söylemediği "almadı" kuralını artık eklemiyor (örnek 04), yeni koleksiyonu iki metinde de anıyor (12 ve 13). Kalan altı yanlışın hepsi ekranda görünüyor: dördü mock'un okuyamayıp sorduğu ya da kod durdurduğu için onaya ulaşmayan ya da geniş kalan kitle (10, 11, 14, 16), biri gereksiz durak (17), biri "%40'a varan" koşulunu taşıyamadığı için hazırlanamayan istek (19).
- **Kötü model testinin düzeltmelerinden sonra bir kez daha (karar 57):** `Build` sıkılaştı (kural sözünden fazlasını söyleyemez), bu yüzden gerçek Claude 24 koşuyla yeniden ölçüldü: yine 24'te 24, geri çevrilen plan yine yalnız örnek 16, soru sayısı aynı. Yeni kurallara takılan plan olmadı. O günkü iki gerçek ölçümün toplamı 2,66 dolar.
- **İleri saate gönderimden sonra mock bir kez daha kaydedildi (karar 60):** istekteki gönderim anı ("Yarın …'e gönder", örnek 08) artık Kitle adımında bekletmiyor; notu "ne zaman gideceğini Onay adımında sen seçeceksin" diyor ve Onay adımı bunu ilk iş sorar. Mock'ta bekleyen istek 4'ten 3'e indi (07, 14, 17); öbür sayılar aynı. Gerçek Claude'un kaydı yeniden oynatılınca değişmedi.
- **Büyük ölçüm (80 istek daha, `backend/internal/eval/LARGE.md`):** koşucusu ve kayıtlardan kodla yazılan raporu hazır; açık 80 istek şimdilik yalnız mock'tan geçti ([rapor](../backend/internal/eval/results/large/report-mock.md): uyarısız fazla kişi 0, izinsiz kişi 0, uydurma söz 0; 80'de 25 beklendiği gibi, 50 yanlış ekranda görünür, 5 yanlışta uyarı yok: metin konuyu anmıyor). Gerçek Claude ile koşulmadı; saklı 20 isteğe hiç bakılmadı.
- Sınırlar: 20 istek küçük bir kümedir ve her biri bir kez koştu (örnek hariç). "Uydurma söz" ölçüsü bir kelime listesidir. Ölçümü yazan alt ajan, mock sonuçlarını gördükten sonra bir yargı kuralını sıkılaştırdı ("kullanılmadı" notu, ancak kitleyle ilgili bir söz içeriyorsa uyarı sayılır); beklenenler değişmedi, mock'ta bir örnek (14) "görünür"den "uyarısız"a geçti.
