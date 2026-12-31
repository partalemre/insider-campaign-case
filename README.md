# Smart Campaign Composer

Insider One'ın AI Software Engineer case'i. Pazarlamacı ne istediğini kendi cümlesiyle yazar. Claude bundan bir kitle kuralı ile SMS ve e-posta metni önerir, kod her öneriyi denetler, son kararı pazarlamacı verir. Onaydan sonra mesajlar kuyruktan mock bir gönderim servisine gider ve durum canlı izlenir.

- **Kitle:** isteğin hangi sözünün hangi kurala döndüğü ve kuraldan sonra kaç kişi kaldığı görünür. Sorguyu kod kurar; modelin yazdığı hiçbir şey SQL olarak çalışmaz. İzni olmayana mesaj gitmez.
- **Mesajlar:** metinler ekrana akarak gelir. Kod sınırı, sözü ve yasakları denetler; geçmeyen metin onaylanamaz. İstenirse listenin yarısına ikinci bir metin gider (A/B).
- **Gönderim:** hemen ya da ileri bir saatte başlar, sürerken durdurulabilir. Hız sınırı bütün worker'lar için ortaktır. Hata alan mesaj aynı kimlikle yeniden denenir; bitince kimin kaç mesaj aldığı gönderim servisinin kendi defterinden gösterilir.

Case metni ve mail `case/` klasöründe; gereksinimler, kaynak satırları ve kanıtlarıyla [docs/requirements.md](docs/requirements.md)'de.

## Kurulum

Yalnız Docker gerekir; `.env` dosyası ve API key gerekmez.

```bash
docker compose up
```

Sayfa http://localhost:8080 adresinde açılır, yalnız bu bilgisayardan. İlk açılışta bir giyim mağazasının 5.000 uydurma müşterisi, iki yıllık alışveriş geçmişiyle yüklenir. Port doluysa:

```bash
APP_PORT=8090 docker compose up
```

Key yokken metinleri ayrı çalışan bir mock LLM yazar; ekranın üstünde kimin yazdığı hep görünür.

### Gerçek Claude ile

```bash
cp .env.example .env
```

`ANTHROPIC_API_KEY=` satırına kendi key'inizi yazıp yeniden `docker compose up` deyin. Bir kampanya varsayılan modelle (`claude-opus-5-6`) yaklaşık 6 sent tutar; günlük tavan 2 dolardır (`DAILY_SPEND_LIMIT_USD`). Key varken mock'a dönmek için `LLM_MOCK=1`. Claude'a hiçbir müşterinin bilgisi gitmez. Ayrıntısı, sınırları ve hataları key'siz deneme yolu: [docs/real-claude.md](docs/real-claude.md).

## Beş dakikada deneyin

1. **İstek.** "Bir örnekle başla" altındaki ilk cümleye, sonra "Hazırla"ya basın.
2. **Bir noktaya bakın.** Sağdaki her nokta bir müşteri. Birine tıklayın: altta kim olduğu ve her kurala uyup uymadığı yazar. "Elenenleri göster" deyip soluk bir noktaya tıklayınca neden elendiği görünür. "Harita" aynı kişileri kendi ilinde gösterir; baktıktan sonra "Kişiler"e dönün.
3. **Sözün kaynağına bakın.** "Mesajlara geç" deyin. Metinler gelince altı çizili bir sözün, örneğin indirimin, üstüne gelin: yukarıda, isteğinizde dayandığı yer yanar.
4. **Servisi bekletin.** "Son kontrole geç" deyin ama henüz göndermeyin. Yeni sekmede uygulamanın adresinin sonuna `/ledger` yazıp o sayfayı açın ve "429 ver"e basın: gönderim servisi 30 saniye boyunca hiçbir mesajı almaz. Bu sayfa servisin kendi kayıt defteridir.
5. **Onaylayın.** Öbür sekmeye dönüp "... mesajı gönder"e basın. Ekran "Gönderim bekliyor" der ve nedenini yazar. (Örnek kampanya birkaç saniyede gider; servisi bu yüzden önce bekletiyoruz.) "Gönderimi durdur" da bu adımdadır: önce ne olacağını söyler, onaylarsanız henüz çıkmamış mesajlar gitmez ve kampanya yeniden başlamaz.
6. **Birinin iznini çekin.** 30 saniye dolmadan ilk noktalardan birine tıklayın ve altta çıkan "İznini geri çek"e basın. Ekran, o kişinin mesajının gönderilmeyeceğini yazar. (Örnek müşterinin izni kalıcı çekilir.)
7. **Sonucu okuyun.** Arıza bitince kampanya kendiliğinden tamamlanır ve o kişi "İzni geri çekildi, gönderilmedi" diye sayılır. En altta "Kaç kişi kaç mesaj aldı?" kartı çıkar. Sayıları uygulama değil, gönderim servisinin defteri verir: izni çekilen kişi "0 mesaj"da, geri kalanlar "1 mesaj"da, "2 ve üstü" 0 olmalı.

Mock servis arada kendiliğinden de hata verir (yaklaşık iki yüz mesajda bir). Arızasız servis: `PROVIDER_FAULTS=off docker compose up`. Her adımda başka neler olduğu ve mock'un hangi istekleri anladığı: [docs/screens.md](docs/screens.md).

## Mimari

```
tarayıcı ──HTTP, SSE──> server ──> llm (mock) ya da Claude
                          │
                      PostgreSQL  (kampanyalar, alıcı listesi, kuyruk, hız sayacı)
                          │
                        worker ──HTTP──> provider (mock SMS/e-posta, kendi defteri)
```

| Servis | İşi |
|---|---|
| `server` | Sayfa, API, canlı görünüm. Modelden planı ve metinleri ister, denetler. Dışarı açık tek port. |
| `worker` | Kuyruktan mesaj alır, gönderim servisine verir, sonucu yazar. Birden çok çalışabilir: `docker compose up --scale worker=3`. |
| `db` | PostgreSQL 18. Kuyruk da burada bir tablodur; onay ile kuyruğa yazma bu sayede tek transaction'dır. |
| `provider` | Mock gönderim servisi. Kabul ettiği her mesajı uygulamanın database'ine değil kendi dosyasına yazar. |
| `llm` | Mock LLM. Claude'un Messages API'sini konuşur; uygulama farkı bilmez. |

Güvenilirliği taşıyan beş kural:

1. **Model önerir, kod karar verir.** Plan bir JSON şemasıyla gelir, her kural isteğin ya da bir cevabın sözüne dayanmak zorundadır, kural türleri kapalı bir listedir. İsteğin kendisi de güvenilmeyen girdidir: [docs/hostile-model.md](docs/hostile-model.md).
2. **Kime gidebileceği tek yerde sorulur** (`from`, `backend/internal/campaign/audience.go`): izin, adres, aynı adresi paylaşan birinin reddi. Sayım, onay ve gönderimden hemen önceki son bakış aynı yere sorar.
3. **Onaylanan şey donmuş bir listedir.** Aynı onay iki kez gelirse bir gönderim başlar; listeye sonradan kimse eklenmez.
4. **Her mesajın değişmeyen bir kimliği vardır** ve servise idempotency key olarak gider. Cevapsız kalan mesaj aynı kimlikle denenir; "gitmedi" demeden önce servise sorulur.
5. **Hız ve molalar database'de tek satırdır.** Servis 429 verince ya da bozulunca mesaj değil kanal bekler; `Retry-After`'a uyulur.

Bir isteğin yolu adım adım, hata tablosu, klasörler ve sunucunun adresleri (`/healthz`, `/readyz`, `/metrics`): [docs/architecture.md](docs/architecture.md). Kararlar, elenen yollar, bedelleri ve ölçek: [DECISIONS.md](DECISIONS.md).

## Testler

Yalnız make ve Docker gerekir. Testler kendi Compose projesinde koşar, açık duran uygulamaya dokunmaz ve para harcamaz.

| Komut | Ne koşar |
|---|---|
| `make test` | Açılış, port ve kullanıcı kontrolleri; backend, frontend ve browser testleri |
| `make race` | Backend testleri, Go'nun race dedektörüyle; kayıtlı Claude cevaplarının key'siz yeniden oynatılması |
| `make screen` | Uzun browser testleri: metnin akışı, denetim, onay, A/B, ileri saat, durdurma, erişilebilirlik, gerçek bir 429 |
| `make test-load` | Binlerce mesaj, bir ve üç worker; worker öldürme ve dondurma, servisleri yeniden başlatma |
| `make demo-ariza` | Tek bir arıza, izlemek için: 1.500 kişilik gönderimin ortasında tek worker öldürülür ve yeniden başlatılır; sonunda kimin kaç mesaj aldığı yazılır |

CI her push'ta ilk dördünü, bir de `.env` olmadan `docker compose up`'ı temiz bir makinede koşar. Aynı klasörde iki `make test`'i birlikte başlatmayın. Ayrıntısı: [docs/testing.md](docs/testing.md).

## Doğruluk ölçümü

20 örnek istek, beklenenleri hiçbir sonuç görülmeden yazılmış olarak, uygulamanın gerçek akışından geçirildi. Kuralın yazılışı değil, seçilen **kişiler** karşılaştırılır.

| 31 Aralık 2026 | Gerçek Claude (Opus 5.6) | Mock |
|---|---|---|
| Koşu | 24 (Case'in örneği 5 kez) | 20 |
| Beklendiği gibi | **24** | 14 |
| Yanlış, ekranda görünür | 0 | 6 |
| **Yanlış ama ekranda uyarı yok** | **0** | **0** |
| Ücret | 1,33 dolar | 0 |

Gerçek API ile denendi; modelin ham cevapları `backend/internal/eval/results/claude` altında. Küçük bir kümedir: örnek dışındaki istekler birer kez koştu. 80 isteklik ikinci küme yalnız mock'tan geçti (25'i beklendiği gibi, 50'sinin yanlışı ekranda görünür, 5'inde uyarı yok: metin konuyu anmıyor; uyarısız fazla kişi 0). `make eval-mock` ücretsizdir; `make eval` para harcar. Efor denemeleri ve düşen her örneğin nedeni: [docs/measurement.md](docs/measurement.md).

## Sınırlar

En çok bilinmesi gerekenler burada; hepsi, örnekleriyle: [docs/limits.md](docs/limits.md).

### Yetişmeyenler

- Alıcının diline göre içerik.
- Büyük ölçümün gerçek Claude ile koşulması.

### Bilinen sınırlar

- **Metin denetçisi kelime ve kalıp listesidir.** Listede olmayan bir vaat ("sürpriz"), sayıyla yazılmamış bir süre ya da kaba bir ton geçebilir; masum bir cümleyi de durdurabilir. Son söz metni okuyan pazarlamacıdadır.
- **Plan sözle karşılaştırılır, her şeyi değil.** Modelin "bunu ben varsaydım" diye gösterdiği fazlalık ekranda yazar ama bekletmez. "Geçen ay" gibi sayısız dönemler ve listede olmayan fiiller denetlenmez.
- **Kullanılmayan sözü bulan liste Türkçedir ve elle yazılmıştır.** Sıradan bir sözde gereksiz durabilir.
- **Mock bir model değildir**, kalıp okur; tanımadığı isteği sorar.
- **İptal ve iade bilgisi veride yok;** kurallar olayların sırasına bakmaz ("o eklemeden sonra almayan" kurala dönmez, "kullanmadım" diye gösterilir).
- **Son bakış en çok bir saniye eskidir.** O bir saniyede ya da istek yoldayken (en çok 5 saniye) çekilen izin o mesajı durdurmaz. Durdurulan gönderimde de yoldaki mesaj geri çağrılamaz.
- **Bir adrese tek mesaj gider.** Aynı telefonu paylaşanlardan hangisinin alacağı seçilemez; biri reddettiyse hiçbirine gitmez.
- **"Aynı mesaj" harfi harfine karşılaştırılır.** Bir harfi değişen metin için uyarı çıkmaz.
- **Alıcı listesi en çok bir gün eskidir;** o arada kitleye giren kişi mesaj almaz.
- **Hız saniyede 100 değil 70'tir;** aradaki pay sınırı korur. Kesintiden sonra kanalın açılması 30 saniyeyi bulabilir; büyük bir kampanyanın ardından onaylanan küçük kampanya onu bekler.
- **A/B kazananı söylemez:** mesajın açılıp açılmadığı ölçülmez. Oran hep yarı yarıyadır, ikiden çok metin olmaz.
- **İleri saate gönderim tek bir andır,** yinelenmez. O saatte liste izin ve kurallarla yeniden süzülür, kimse eklenmez. Uygulama kapalıyken saat bir saatten çok geçerse gönderilmez, kampanya onaya döner.
- **İptal sorusu, ret numarası ve ret bağlantısı uydurmadır.** Gerçek serviste karşılıkları yazılmalı; gelen "RET" cevabı işlenmez.
- **Türkiye'de gerçek gönderim için iki şey eksik:** SMS'te MERSİS numarası ve İleti Yönetim Sistemi (İYS) bağlantısı.
- **Kimlik doğrulama yok ve database şifresizdir.** Uygulama bu yüzden yalnız `localhost`'a açıktır.
- **Büyük hacimde denenmedi.** 5.000 müşteriyle ölçüldü; ilk nerede tıkanacağı `DECISIONS.md`'nin "Ölçek" bölümünde.
- **Ekran 1440 ve 390 genişlikte taslakla karşılaştırıldı;** canlı ekranın bazı hata cümleleri browser'da değil yalnız birim testinde görüldü.

### Bilerek basit bırakılanlar

Hız sınırının altında bırakılan pay, geri alınamayan istek değişikliği, adsız kişiye tek kalıp, adresi değişene hiç göndermemek gibi seçimler, nedenleriyle: [docs/limits.md](docs/limits.md#bilerek-basit-bırakılanlar).

## Sırada ne var

1. **80 isteklik ölçümü gerçek Claude ile koşmak,** saklı 20 isteği en son açmak.
2. **Modelin gösterdiği varsayımı da bekletmek:** bugün ekranda yazar, kabul istenmez (karar 57).
3. **Kitle sayımını saklamak.** Bugün açık her ekran için saniyede dört kez baştan sayılır; büyüyünce ilk tıkanacak yer burasıdır.
4. **Alıcının diline göre içerik.** Metin denetçisi ve kullanılmayan söz listesi her dil için ayrıca yazılmalı.

## Belgeler

- [DECISIONS.md](DECISIONS.md): kararlar, elenenler, bedelleri, ölçek
- [docs/requirements.md](docs/requirements.md): her gereksinim, kaynak satırı ve kanıtı
- [docs/review-findings.md](docs/review-findings.md): dış denetçilerin bulguları ve ne yapıldığı
- [CLAUDE.md](CLAUDE.md): komutlar, mimari ve projeye özgü kurallar, AI ajanları için
- [ai-sessions/README.md](ai-sessions/README.md): AI oturumlarının ham kayıtları, hangi araç ne için kullanıldı
