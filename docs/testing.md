# Testler ve CI

## `make test`

```bash
make test
```

Yalnız make ve Docker gerekir; bilgisayarda Go, Node ya da başka bir araç kurulu olması gerekmez, API key de gerekmez. `Makefile` ayrıca macOS ve Linux'ta hazır gelen `sh`, `grep`, `cut`, `cksum` ve `date` komutlarını kullanır. Testler kendi Compose projesinde ve rastgele bir portta çalışır; açık duran uygulamaya ve database'ine dokunmaz.

`make test` sırasıyla şunları yapar ve her test grubunun süresini yazar:

1. Hazır imajları indirir, kendi imajlarını derler.
2. `docker compose up` ile açılan aynı `compose.yaml`'ı açar ve beş servisin sağlıklı olmasını bekler.
3. Her serviste kontrol eder: yalnız sunucunun portu açık ve yalnız `127.0.0.1`'e bağlı, öbür servislerin hiçbir portu açık değil, dört uygulama servisinin programları root olmayan kullanıcıyla çalışıyor (database'in kullanıcısına bakılmıyor).
4. Backend testlerini gerçek database'e karşı koşar (`gofmt`, `go vet`, `go test`). Her test kendi boş database'inde çalışır.
5. Frontend'in type kontrolünü ve testlerini koşar (`vue-tsc`, `vitest`).
6. Browser testlerini gerçek bir Chromium ile, açtığı uygulamaya karşı koşar (Playwright). Test isteği yazar, beş adımı sırayla geçer, onaylar, gönderimin bitmesini bekler ve gönderim servisinin kayıt defterindeki sayıyı ekrandakiyle karşılaştırır. Yol üstünde düğmeye basılmadan metin yazılmadığına ve basınca metnin parça parça geldiğine bakar; noktaları klavyeyle, fareyle ve dokunarak seçer; elenen birinde uymadığı her kuralın, Mesajlar'da seçilen kişinin adının metinde göründüğüne, 1440 ve 390 genişlikte yana taşma olmadığına ve API'nin tarayıcıya telefon ya da e-posta adresi yollamadığına bakar. Hiçbir cevap taklit edilmez.
7. Açtığı her şeyi kapatır ve siler. Bir adım düşerse `make test` de düşer; silmeden önce her servisin durumunu ve son 20 log satırını yazar, böylece neden düştüğü kaybolmaz.

## `make race`

```bash
make race
```

`make race`, 4. adımdaki backend testlerinin aynısını Go'nun race dedektörü açıkken koşar. Dedektör, iki işin aynı veriye aynı anda dokunduğu hataları (data race) yakalar; birden çok worker aynı anda çalıştığı için bu kontrol gerekli. İki komutun farkı şu:

| | `make test` | `make race` |
|---|---|---|
| Ne koşar | Açılış, port ve kullanıcı kontrolleri; backend, frontend ve browser testleri | Yalnız backend testleri |
| Race dedektörü | Kapalı | Açık |
| Neden ayrı | Çalıştıran kişi beklemesin diye kısa tutulur | Dedektörle derleme, testlerin kendisinden birkaç kat uzun sürer |

Yalnız `make test` çalıştırırsanız race dedektörü koşmamış olur. CI her push'ta ikisini de koşar. `make race` de yalnız make ve Docker ister, kendi Compose projesinde çalışır ve açtığını siler.

## `make screen`

Ekrana gelişleri ve metin denetimini browser'da sınar:

```bash
make screen
```

`e2e/screen` altındaki testleri koşar: planın söz söz, metnin harf harf gelmesi (sayfadaki her değişiklikte ölçülür), "hareketi azalt", tek kanallı kampanya, denetçinin bulduğunun kabulü ve pazarlamacının kendi yazdığı metin; onay (eski sekme, kaydedilmemiş taslak ve önizlemesi, aynı mesajın ikinci gönderiminde seçim, seçimin ve isteğin metinlerden sonra değişmesi), ikinci metin, ileri saate gönderim, kullanılmayan söz ve sayfa politikası. Ardından, yanlarında başka test yokken, `e2e/alone` altındaki testler gönderim servisine gerçek bir arıza verir: ekranın nedenini yazdığına, gönderimin ortada durdurulmasına, seçilen kişinin izninin çekilmesine ve kanıt kartının servisin defteriyle aynı sayıları yazdığına bakarlar. Bu testler sayfayı baştan sona izlediği ya da birkaç kampanyayı sonuna kadar gönderdiği için uzun sürer; `make test` kısa kalsın diye ayrı bir komuttur ve CI onu da koşar. Yavaş bir makinede `make test` ile birlikte koşunca birbirlerini bozuyorlardı: CI'da bir karede 26 harf geldi ve bir metin 20 saniyede bitmedi.

## `make test-load`

Büyük gönderimleri ve çökmeleri sınar:

```bash
make test-load
```

Gerçek worker'larla, gönderim servisinin kendi arızaları açıkken sekiz senaryo koşar: bir worker ile ve üç worker ile binlerce mesaj; gönderim ortasında bir worker'ın öldürülmesi, bir worker'ın dondurulması, database'in, gönderim servisinin ve `server`'ın yeniden başlatılması; üç kişilik bir kampanyada 30 saniyelik servis kesintisi. Her birinin sonunda aynı şeylere bakar: kampanya bitti; sekiz durumun toplamı mesaj sayısına eşit; database'in "gönderildi" dediği sayı servisin defterindekiyle aynı; hiçbir key iki kez kabul edilmedi; hiçbir adrese ikinci mesaj gitmedi; hiçbir kanal hiçbir saniyede 100'ü aşmadı. Hiçbir şeye dokunmayan bir bozma da senaryoyu düşürür. Birkaç dakika sürer; koşarken bilgisayarda başka Docker işi çalışmasın.

## `make demo-ariza`

Tek bir arızayı izlemek için:

```bash
make demo-ariza
```

1.500 kişilik bir kampanya başlatır, gönderim yarıdayken tek worker'ı öldürür (SIGKILL) ve yeniden başlatır; sonunda kanıt kartının sayılarını gönderim servisinin defterinden yazar. Defter ile uygulamanın kaydı tutmuyorsa ya da biri ikinci mesajı aldıysa kırmızı biter.

## Denenen arızalar

Aşağıdaki koşuların hepsi gönderim servisinin kendi arızaları açıkken yapıldı; "iki kez giden", servisin defterinde aynı kampanyadan aynı adrese giden ikinci mesajdır; "kaybolan", uygulamanın "Gönderildi" deyip defterde olmayan ya da hiçbir sonuca varmayan mesajdır. En yoğun saniye SMS / e-posta olarak, servisin defterinden. İlk sekiz satır bozma denemesini yapan ajanın (D) kendi kopyasındaki koşularıdır, sonraki dokuzu bu repo'nun `make test-load` ve `make demo-ariza` komutlarınınkidir. Bozma denemesi hız saniyede 80 iken yapıldı; bulgularından sonra hız 70'e indi (karar 46).

| Denenen arıza | Mesaj | İki kez giden | Kaybolan | En yoğun saniye | Süre |
|---|---|---|---|---|---|
| `server`, onay isteğinden 0–0,25 saniye sonra öldürüldü (8 kez) | 8 × 3.215 | 0 | 0 (yedisinde kuyruk hiç yazılmadı, birinde tamamı; yarım kuyruk olmadı) | 85 / 85 | ölçülmedi |
| İki kampanya birlikte; worker sayısı 1→4→1→6→2→0→3→1 | 6.000 ve 3.000 | 0 | 0 | 85 / 85 | 82 s ve 106 s |
| Gönderim servisi 4 saniye durduruldu | 3.000 | 0 | 0 | 88 / 85 | 42 s |
| Gönderim servisi 25 saniye durduruldu | 3.000 | 0 | 0 | 85 / 84 | 68 s |
| Gönderim servisi 90 saniye durduruldu | 3.000 | 0 | 0 | 84 / 84 | 126 s |
| Üç worker 25 saniye donduruldu (iki kez) | 2 × 3.000 | 0 | 0 | 85 / 85 | 67 s ve 59 s |
| Database 2,5 dakika kapalı; "mesajı al ama cevap verme" az önce basılmış | 3.000 ve 2.000 | 0 | 0 | 85 / 85 | 185 s ve 203 s |
| Database 45 saniye öldürüldü; aynı düğme | 2.000 | 0 | 0 | 85 / 85 | 64 s |
| `make test-load` (CI, `7176e9d`, hız 80 iken): bir worker | 6.000 | 0 | 0 | 85 / 85 | 66 s |
| aynı koşu: üç worker | 6.000 | 0 | 0 | 85 / 85 | 44 s |
| aynı koşu: bir worker öldürüldü | 3.000 | 0 | 0 | 84 / 84 | 50 s |
| aynı koşu: bir worker donduruldu | 3.000 | 0 | 0 | 85 / 85 | 56 s |
| aynı koşu: database yeniden başlatıldı | 3.000 | 0 | 0 | 85 / 84 | 40 s |
| aynı koşu: gönderim servisi yeniden başlatıldı | 3.000 | 0 | 0 | 85 / 85 | 31 s |
| aynı koşu: `server` yeniden başlatıldı | 3.000 | 0 | 0 | 85 / 84 | 39 s |
| aynı koşu: 30 saniye gönderim servisi yok | 6 | 0 | 0 | 3 / 3 | 32 s |
| `make demo-ariza` (bu bilgisayarda, hız 70): tek worker öldürüldü ve yeniden başlatıldı | 3.000 | 0 | 0 | 75 / 75 | 83 s |

Ajanın bütün koşularında servis 57.818 mesajı 57.818 ayrı key ile aldı.

## CI

Her branch'e yapılan her push'ta GitHub Actions beş ayrı iş koşar (`.github/workflows/ci.yml`), her seferinde temiz bir makinede:

- **`make test`**: yukarıdaki yedi adımın tamamı.
- **`make race`**: backend testleri, race dedektörü açıkken.
- **`make screen`**: ekrana gelişlerin, metin denetiminin, onayın (iki sekme, taslak, aynı mesajın ikinci gönderimi, isteğin değişmesi), kullanılmayan sözün ve sayfa politikasının browser testleri. Baştan sona birkaç kampanya gönderirler; `make test` kısa kalsın diye ayrı koşarlar.
- **`make test-load`**: büyük gönderimler ve çökmeler, yukarıdaki sekiz senaryo. `make demo-ariza` CI'da koşmaz; worker öldürme buradaki senaryolardan biridir.
- **`.env` olmadan `docker compose up`**: `.env` dosyası ve API key yokken uygulamayı açar, servisler sağlıklı olana kadar bekler, sonra 8080 portundan `/healthz`, `/readyz` ve sayfayı ister.

İşler birbirine bağlı değildir; biri düşse de öbürleri koşar. Hiçbir secret kullanılmaz ve işlerin repo'ya yalnız okuma izni vardır. Bilerek cache kullanılmaz: her koşu imajları baştan indirir ve derler, yani temiz bir makinedeki ilk koşudur. `make test`'in süresi orada ölçülür: imajların indirilmesi ve derlenmesi ayrı yazılır, kalan süre (servislerin açılması ve bütün testler) 300 saniyeyi geçerse `make test` işi düşer. (31 Aralık'a kadar sınır 180 saniyeydi; CI makineleri birbirinden farklı hızda ve aynı testler 130 ile 212 saniye arasında sürdü, iki kez hepsi geçtiği halde iş kırmızı oldu.) İndirme ve derleme ağa ve makineye bağlı olduğu için sınırın dışındadır; toplam süre yine yazılır.
