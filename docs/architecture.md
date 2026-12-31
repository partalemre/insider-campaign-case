# Mimari

Kısa hali README'de. Kararlar ve nedenleri `DECISIONS.md`'de; büyüyünce ne olacağı orada, "Ölçek" bölümünde.

## Servisler

`compose.yaml`'da beş servis var. Dört program tek imajdan çalışır; yalnız sunucunun portu dışarı açıktır.

| Servis | İşi |
|---|---|
| `db` | PostgreSQL 18. Kuyruk da burada bir tablodur. |
| `server` | Sayfayı, API'yi ve canlı görünümü (SSE) sunar. Açılışta tabloları kurar ve müşterileri yükler: her kurulumda aynı kişiler gelir. Eski sürümle kurulmuş bir kopyayı günceller, kampanyaları yerinde kalır. Kampanyayı hazırlar: modelden planı ve iki metni ister. |
| `worker` | Sıradaki mesajları alır, gönderim servisine yollar, sonucu yazar. Birden çok çalışabilir (`docker compose up --scale worker=3`); hız ve molalar hepsi için ortaktır. Durdurulunca yoldaki mesajı bitirip kapanır. |
| `provider` | Mock gönderim servisi. Kabul ettiği her mesajı kendi dosyasındaki kayıt defterine yazar; uygulamanın database'ine dokunmaz. Aynı key ile yeniden gelen isteği ikinci mesaj saymaz. Ara sıra kendiliğinden hata verir; defter sayfasındaki panelle elle de bozulur. |
| `llm` | Mock LLM. Claude'un Messages API'siyle aynı adresi, aynı streaming olaylarını ve aynı hata biçimini kullanır. Uygulama ona resmî SDK ile konuşur ve mock olduğunu bilmez. |

## Bir isteğin yolu

1. Sayfa isteği `server`'a yollar; `server` kaydeder ve hemen cevap verir.
2. `server` arkada modelden planı ister. Plan, API'nin JSON şemasıyla gelir. Backend her kuralın dayandığı sözü istekte harfi harfine arar; bulamazsa planı reddeder. İki kuralın sözleri üst üste binebilir; ortak kelimeler iki kurala birden bağlanır. Sorguyu kapalı bir kural listesinden kod kurar; modelin yazdığı hiçbir şey SQL olarak çalışmaz. İzin koşulunu da kod ekler.
3. Kitle belli olunca kampanya pazarlamacıyı bekler. "Mesajlara geç" denince `server` iki metni ister; aynı istek kaç kez gelirse gelsin metinler bir kez yazılır. Metinler yazılırken database'e yazılır; ekran her şeyi oradan okur. Bitince JSON sıkıca denetlenir.
4. Onay tek bir transaction'dır: kampanya onaylandı diye işaretlenir ve her alıcı için bir mesaj kuyruğa yazılır; ya ikisi de olur ya hiçbiri. Onay, ekranda görülen sürümü ve iki sayıyı taşır; biri değiştiyse hiçbir şey yazılmaz. Mesaj alacak kimse yoksa kampanya onaylanamaz: ekran nedenini yazar, sunucu da reddeder.
   - **İleri saat:** onay ileri bir saat içinse kuyruğa hiçbir şey yazılmaz, kampanya bekler. `server` saniyede bir bakar; saati gelince mesajları aynı fonksiyon yazar, o an hâlâ izni olan ve kurallara uyanlar için (karar 60).
   - **İkinci metin (A/B):** listenin hangi yarısının hangi metni alacağı onaydan önce listeye yazılır (karar 58).
5. `worker` mesajları alır ve yollar. Her mesajın değişmeyen kimliği gönderim servisine idempotency key olarak gider. Bir mesajın yolu: al, son kez bak, kapı, istek, sonuç.
   - **Son bakış:** kişinin izni ve adresi, aynı numarayı ya da adresi taşıyan öbür kişilerinki de, onayın okuduğu gibi yeniden okunur. İstek "satın almayan" diyorsa o kural da yeniden sorulur. İzni giden, adresi değişen ya da bu arada satın alan kişiye gitmez; her biri kendi adıyla sayılır.
   - **Kapı:** her istekten hemen önce database'de tek soru: kanal açık mı, bu isteğe sıra var mı (kanal başına saniyede 70, bütün worker'lar için tek sayaç), mesaj hâlâ bu worker'da mı. Deneme yalnız burada sayılır.
   - **Sonuç:**

     | Ne oldu | Mesaj | Hakkı | Kanal |
     |---|---|---|---|
     | Servis aldı | Gönderildi | | açık |
     | Bağlantı kurulamadı | bekler | yanmaz | art arda 3 hata olursa mola |
     | 429, ya da `Retry-After`'lı 503 | bekler | yanmaz | istenen süre kadar kapalı |
     | 401, 403, 404, 405, okunamayan ya da 15 dakikadan uzun `Retry-After` | bekler | yanmaz | nedeniyle durur, her molada tek mesajla yoklanır |
     | 5xx, cevapsızlık, kopan bağlantı | aynı key ile yeniden denenir (1, 2, 4, 8 saniye, biraz rastgele; en çok 5 deneme) | yanar | art arda 3 hata olursa mola |
     | Öbür 4xx | Gönderilemedi | | açık |

   - Kapalı kanalı her moladan sonra tek mesaj yoklar; ilk iyi cevap kanalı açar. Yoklayan mesajın hakkı onaydan sonraki ilk 15 dakikada yanmaz, sonra yanar. Ölen worker'ın mesajlarını 15 saniye sonra başkası devralır. Hakkı biten ya da 24 saati dolan mesaj, gitmiş olabilecekse "Gönderilemedi" olmadan önce servise sorulur; cevap gelmezse günün sonunda "Sonucu bilinmiyor" olur.
   - **Durdurma:** kampanya işaretlenir ve hiç istek yapılmamış mesajlar aynı anda "Durduruldu, gönderilmedi" olur. Kapı işareti okur, yeni istek çıkmaz. Yoldaki mesaj servise sorulur (karar 59).
   - **Kanıt:** gönderim bitince kimin kaç mesaj aldığı servisin defterinden sayılır, uygulamanın tablosundan değil.
6. Sayfa canlı bilgiyi SSE ile alır; her olay kampanyanın tam görünümüdür. Noktaların ardındaki kişiler görünümde değildir: sayfa onları ayrı adreslerden ister (müşteriler, kampanyanın her kişi için kararı, seçilen kişinin alacağı metinler). Bu cevaplarda telefon ve e-posta adresi yoktur.

## Klasörler

- `backend/`: Go. `cmd/` altında dört program ve iki test aracı (`eval`, `load`); `internal/` altında `db` (migration'lar ve seed), `llm` (modele beş çağrı: plan, iki metin, bir metni düzeltme, A/B'nin ikinci metni), `campaign` (plan, kitle, hazırlama, onay), `web` (HTTP), `send` (worker), `provider` ve `mockllm` (iki mock).
- `frontend/`: Vue ve TypeScript ile yazılmış sayfa. Ekran beş adımdır (`src/steps/`); adımların, noktaların ve cümlelerin mantığı bileşenlerin dışında, düz dosyalardadır (`steps.ts`, `crowd.ts`, `campaign.ts`, `live.ts`, `schedule.ts`, `proof.ts` gibi) ve testleri yanlarındadır.
- `contract/api.json`: API'nin her cevabından bir örnek. Go ve TypeScript tipleri elle yazılır; iki tarafın testi de kendi tipini bu dosyayla karşılaştırır.
- `e2e/`: browser testleri (`tests` `make test`'te, `screen` ve `alone` `make screen`'de koşar).
- `compose.test.yaml`: yalnız `make test`, `make race`, `make screen`, `make eval` ve `make eval-mock` kullanır; `compose.yaml`'ın üstüne test servislerini ekler, hiçbir şeyi değiştirmez.
- `compose.load.yaml`: yalnız `make test-load` ve `make demo-ariza` kullanır; yük testinin programını ekler.
- `.github/workflows/ci.yml`: CI'ın beş işi.
- `Dockerfile`: tek dosya; uygulamanın ve test gruplarının imajlarını aşama aşama üretir.
- `.gitattributes`: metin dosyaları her bilgisayara aynı satır sonuyla (LF) iner; Windows'ta indirilen kopyada da script'ler container içinde çalışır. `ai-sessions/` altındaki dosyalara dokunulmaz.

## Sunucunun adresleri

- `http://localhost:8080/healthz`: program çalışıyor mu.
- `http://localhost:8080/readyz`: program database'e ulaşabiliyor mu ve database hazır mı (tablolar ve müşteriler yüklü). En çok 2 saniyede cevap verir; hazır değilse 503 döner.
- `http://localhost:8080/metrics`: gönderim sayılarla (Prometheus biçimi): kanal ve durum başına mesaj, kampanyalar, bir kanalın bekleyip beklemediği ve nedeni, hızı, worker'ın son izinden beri geçen saniye. İçinde kişi bilgisi yoktur.
- Bir kişinin iznini tek kanalda geri çekmek (ekrandaki "İznini geri çek" iki kanalı birden çeker): `curl -X POST -H 'Content-Type: application/json' http://localhost:8080/api/people/2/consents/email/withdraw` 204 döner. O kişiye, onaylanmış bir kampanyada sırada bekleyen e-postası da gitmez; gönderim adımında "İzni geri çekildi, gönderilmedi" diye sayılır.
