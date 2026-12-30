# Kararlar

## Kararlar çelişince bakılan üç ilke

1. Emin değilsek göndermeyelim, soralım.
2. Ekran bilmediğini biliyormuş gibi göstermesin.
3. İki yol aynı işi görüyorsa basit olanı seçelim.

Her kararda dört şey yazar: seçilen, elenen, bedeli ve ne olursa değiştireceğimiz.

Bir kuralı type ya da test ile koruyabiliyorsak yalnız buraya yazıp bırakmıyoruz. Kuralı koruyan test ya da type, kararın altında adıyla anılır.

## 1. Backend dili: Go

- **Seçilen:** Go.
- **Elenen:** PHP.
- **Neden:** Gönderici sürekli açık duracak ve metin canlı akacak. Go bunları ek parça istemeden yapıyor.
- **Bedeli:** PHP framework'lerinin hazır getirdiği parçalar (istek doğrulama, database katmanı) yok; gerekeni küçük tutup kendimiz yazıyoruz.
- **Ne olursa değiştiririz:** Case yalnız Go ya da PHP'ye izin veriyor. Gönderici ayrı bir servise taşınır ve geri kalan yalnız istek-cevap işine dönerse PHP yeniden düşünülür.

## 2. Kuyruk: PostgreSQL'de bir tablo

- **Seçilen:** Kuyruk, uygulamanın kendi PostgreSQL database'inde bir tablo.
- **Elenen:** Redis ya da RabbitMQ gibi ayrı bir kuyruk programı.
- **Neden:** Onay ile sıraya yazma birlikte olsun. Program arada çökerse biri yazılıp öbürü eksik kalmasın.
- **Bedeli:** Worker'lar tabloyu yoklayarak iş alır. Çok yüksek hacimde ayrı bir kuyruk programı kadar hızlı olmaz.
- **Ne olursa değiştiririz:** Ölçtüğümüzde kanal başına saniyede 100 mesajı taşıyamazsa.

## 3. Frontend: Vue ve TypeScript

- **Seçilen:** Vue ve TypeScript.
- **Elenen:** Başka bir framework (mail seçimi serbest bırakıyor, `case/MAIL.md:22-23`) ve düz JavaScript.
- **Neden:** Case Vue istiyor (`case/CASE.md:48`). TypeScript de yanlış türde veriyi çalıştırmadan yakalıyor.
- **Bedeli:** Bir derleme adımı ve type kontrolü için ek araç.
- **Ne olursa değiştiririz:** Değiştirmeyi öngörmüyoruz; Vue iki metni de karşılayan tek seçenek.

## 4. 160 karakter sınırı müşterinin aldığı son metni sayar, ada sabit 18 karakter ayrılır

- **Seçilen:** Sınır, adı yerine konmuş son metne uygulanır. Ad için sabit 18 karakter ayrılır. Ayrıntısı `docs/requirements.md`'de `CON-3` altında.
- **Elenen:**
  - Şablonu saymak. Uzun adlı alıcıda sınır gerçekte aşılır.
  - Kitledeki en uzun adı saymak (Claude'un önerisiydi). Tek bir bozuk kayıt, örneğin ad alanına yapışmış uzun bir metin, herkesin mesajını kısaltır ya da kampanyanın onayını kilitler.
- **Bedeli:** Kısa adlarda birkaç karakter boşa gider.
- **Ne olursa değiştiririz:** Gerçek veride adların çoğu 18 karakteri aşıyorsa sayıyı büyütürüz.

## 5. PostgreSQL 18, 19 değil

- **Seçilen:** PostgreSQL 18.7.
- **Elenen:** 19.0. 19 Kasım 2026'da çıktı ve serinin ilk sürümü.
- **Neden:** 19'a özgü hiçbir şeye ihtiyacımız yok. İlk sürüm yerine düzeltmeleri birikmiş olanı aldık.
- **Bedeli:** 19'un yeniliklerini kullanmıyoruz.
- **Ne olursa değiştiririz:** 19'a özgü bir özellik gerekirse.

## 6. Database şifresiz çalışır

- **Seçilen:** `POSTGRES_HOST_AUTH_METHOD: trust`. Hiçbir dosyada şifre yok.
- **Elenen:**
  - `compose.yaml`'a sabit bir şifre yazmak. "Dosyalarda şifre olmaz" kuralını bozar ve public history'de kalır.
  - Şifreyi `.env`'den almak. Uygulama `.env` olmadan açılmalı (`case/MAIL.md:27-29`).
- **Neden:** Dosyada duran bir şifre public repo'da sır olmaz. Database dışarı kapalıyken sahte bir güvenlik eklemek yerine açık olduğunu yazmayı seçtim.
- **Bedeli:** Port yayımlanmadığı için database'e bu bilgisayarın dışından ulaşılamaz, ama Docker'ın iç ağına ulaşabilen her şey şifresiz girer: aynı Compose projesinin container'ları ve Docker'ın çalıştığı Linux makinenin kendisi. Denendi: `--network host` ile çalışan bir container, port yayımlanmadığı halde database container'ının IP adresine şifresiz bağlandı. Gerçek bir ortamda kabul edilmez.
- **Ne olursa değiştiririz:** Database portu dışarı açılırsa ya da uygulama bu bilgisayarın dışında çalışacaksa.
- **Koruyan:** `Makefile`'daki `db-port-closed` kontrolü: `compose.yaml`'da database'e port açılırsa `make test` düşer.

## 7. Testler container içinde ve kendi Compose projesinde koşar

- **Seçilen:** `make test` imajları `Dockerfile`'dan derler, `compose.yaml`'ı ayrı bir Compose projesinde ve rastgele bir portta açar, her test grubunu ayrı bir `docker compose run` ile koşar. Projenin adı klasörün tam yolundan türetilir.
- **Elenen:**
  - Testleri bilgisayardaki Go ile koşmak. Mail yalnız Docker'a izin veriyor (`case/MAIL.md:30-32`).
  - Kaynak klasörünü hazır bir imaja bağlamak. Repo klasörüne dosya yazar ve iki koşu aynı klasörü paylaşır.
  - Bütün grupları tek `docker compose up --exit-code-from` ile koşmak. Küçük bir denemede düşen testi başarılı gösterdi.
  - `compose.yaml`'ın yerine geçen, servisleri baştan tanımlayan ayrı bir test dosyası. Değerlendirenin açtığı `compose.yaml` bozukken testler geçerdi. `compose.test.yaml` bunun tersidir: `compose.yaml`'ın üstüne yalnız test servislerini ekler, ondaki hiçbir şeyi değiştirmez.
- **Bedeli:** İlk koşu imajları indirir ve derler; sonraki her koşu da derleme adımından geçer.
- **Ne olursa değiştiririz:** Koşu süresi geliştirmeyi yavaşlatırsa imajları koşular arasında saklarız.
- **Koruyan:** `Makefile`'daki `start`, `local-only-port`, `db-port-closed` ve `non-root-user` kontrolleri; proje adı boş kalırsa `make test` başlamaz.

## 8. `/readyz` database'i en çok 2 saniye bekler

- **Seçilen:** Database ping'i 2 saniyede cevap vermezse `/readyz` 503 döner.
- **Neden:** Donmuş bir database'i beklemektense iki saniyede "ulaşamıyorum" demek daha dürüst.
- **Elenen:** Süre sınırı koymamak. Database donduğunda (`docker pause`) istek 45 saniyede bile cevap almadı; database'i yalnız durdurmak bu hatayı göstermiyor.
- **Bedeli:** Ping'e 2 saniyeden geç cevap veren ama çalışan bir database "hazır değil" görünür.
- **Ne olursa değiştiririz:** Database başka bir makineye taşınır ve ağ gecikmesi bu sınıra yaklaşırsa.
- **Koruyan:** `TestReadyzAnswersInTimeWhenTheDatabaseFreezesAndRecovers` ve `TestReadyzSaysNotReadyWhenTheDatabaseIsStopped`.

## 9. HTTP için Go'nun kendi kütüphanesi

- **Seçilen:** `net/http`; ek bir web framework yok.
- **Elenen:** chi, gin gibi router ve framework'ler.
- **Neden:** Go'nun kendi router'ı metot ve yol eşleştiriyor; şu an bundan fazlasına ihtiyaç yok.
- **Bedeli:** Ortak işleri (istek gövdesi okuma, hata cevabı) kendimiz yazacağız.
- **Ne olursa değiştiririz:** Bu ortak işler birkaç adreste tekrar etmeye başlarsa.

## 10. Sayfayı da Go programı sunar

- **Seçilen:** Tek program hem API'ye cevap verir hem derlenmiş Vue dosyalarını sunar. Tek imaj, tek port.
- **Elenen:**
  - Frontend için ayrı bir web sunucusu container'ı. Üçüncü bir parça, ikinci bir port ve iki adres arasında izin ayarı (CORS) getirir.
  - Vue dosyalarını Go programının içine gömmek. `go test`, frontend derlenmeden çalışmaz olurdu.
- **Bedeli:** Sayfadaki her değişiklik sunucu imajını yeniden derletir.
- **Ne olursa değiştiririz:** Sayfa ile API ayrı ayrı yayına alınmak istenirse.
- **Koruyan:** `TestServesTheBuiltPage`.

## 11. TypeScript 6.0, 7 değil; bileşen testi kütüphanesi yok

- **Seçilen:** TypeScript 6.0.3. Sayfanın mantığı düz bir fonksiyonda (`frontend/src/readiness.ts`) durur ve Vitest ile test edilir; ekranın kendisini browser testleri ölçer.
- **Elenen:**
  - TypeScript 7.1.2 (npm'de "latest"). Vue'nun resmî şablonu `~6.0.0` sabitliyor; type kontrolünü yapan `vue-tsc`'nin 7 ile çalıştığını gösteren bir kaynak bulamadık.
  - `@vue/test-utils` ve `jsdom` ile bileşen testleri. Aynı ekranı gerçek browser'da ölçeceğiz; iki dependency ve ikinci bir test türü eklerdi.
- **Bedeli:** Bir bileşenin içindeki mantık yalnız browser testiyle ölçülür; o yüzden mantığı bileşenin dışında, düz fonksiyonlarda tutmak zorundayız.
- **Ne olursa değiştiririz:** Vue şablonu TypeScript 7'ye geçerse sürümü yükseltiriz. Bileşen içinde kalmak zorunda olan mantık çoğalırsa bileşen testi ekleriz.
- **Koruyan:** `Record<Readiness, string>` türü: metni olmayan bir durum derlenmez.

## 12. Browser testleri gerçek sunucuya karşı koşar, cevap taklit edilmez

- **Seçilen:** Playwright, `compose.yaml`'ın açtığı sunucuya gerçek bir Chromium ile bağlanır. "Database'e ulaşılamıyor" durumu için aynı imajdan, database adresi boş bir yeri gösteren ikinci bir sunucu (`server-db-down`) açılır.
- **Neden:** Testin kendi uydurduğu cevabı doğrulamasını istemiyorum.
- **Elenen:** Browser testinde `/readyz` cevabını 503 olarak taklit etmek. Test, sunucu gerçekte 503 dönmese de geçerdi.
- **Bedeli:** Test projesinde bir container daha; Playwright imajı büyük bir indirme.
- **Ne olursa değiştiririz:** İkinci sunucu sayısı artmaya başlarsa (her hata durumu için bir tane) durumu sunucunun içinden tetiklemenin bir yolunu ararız.
- **Koruyan:** `e2e/tests/readiness.spec.ts`. Gerçek bir cevabı geciktirmek ya da isteği kesmek serbest, cevap uydurmak değil.

## 13. Ekran düzeni: istek solda hep durur, o an gereken şey tek koyu kutuda, kime ile ne yan yana

Bu ve sonraki dört karar ekranın çizimi üzerinde verildi. Çizim repo'da değil; ekran henüz yazılmadı. Kararlar ekran yazılırken uygulanacak. Buradaki sayılar çizimde, Chromium'da ölçüldü.

- **Seçilen:**
  - Solda pazarlamacının isteği hep görünür. Altında tek bir koyu kutu, o an yapılacak ya da bilinecek şeyi söyler: soru varsa soru, onay beklerken kaç kişiye ne gideceği ve onay düğmesi, gönderirken durum. En altta dört adımın durumu.
  - Sağda bölümler hep aynı sırada durur: önce kime, sonra ne. 1240 piksel ve daha geniş ekranda bu ikisi yan yana iki sütundur. Boş ekranda aynı iki sütunda örnek ile önceki kampanyalar durur. Gönderim başlayınca durum tablosu birinci sütunda kuralların üstüne gelir, mesajlar ikinci sütunda kalır.
  - Bir sütun en çok 520 piksel genişler, satırlar okunur uzunlukta kalır. Sol bölme ekranla birlikte 400 pikselden 600 piksele büyür. 1920 pikselden geniş ekranda sayfa büyümez, ortalanır.
  - 1240 pikselden dar ekranda sağ taraf tek sütuna döner; sıra yine önce kime, sonra ne. 860 pikselden dar ekranda bütün sayfa tek sütundur.
- **Elenen:**
  - Her şeyin tek sütunda aktığı düzen. Onaylarken istek ekranın çok yukarısında kalıyordu.
  - Bölümlerin duruma göre yer değiştirmesi. Bir ara denendi; ekran her adımda başka göründü.
  - Geniş ekranda sağ tarafın tek sütun kalması. İçerik 1248. pikselde bitiyordu: 1512 genişlikte 264, 1920'de 672 piksel boş kalıyor, sayfa yarım görünüyordu. Onay beklerken e-posta da ilk ekranın altındaydı.
  - Boşluğu yazıyı uzatarak ya da süsle doldurmak.
- **Neden:** Pazarlamacı onaylamadan önce sistemin onu doğru anladığını tek bakışta görmeli. Kime ile ne yan yana durunca kuralı ve ondan çıkan mesajı birlikte görür; okumadan onaylama sorunu da küçülür.
- **Bedeli:**
  - Onay beklerken SMS'in tamamı ile e-postanın konusu ve ilk satırı, bakılan dört pencerede (1280×690, 1440×790, 1512×870, 1920×970) kaydırmadan görünür. E-postanın ilk paragrafı 1280×690'da ilk ekranın altında kalır. 1240 pikselden dar ekranda e-postanın tamamı ilk ekranın altındadır.
  - Kısa pencerede sol bölme kendi içinde kayar. Dört adımın listesi yalnız 1920×970'te her ekranda sığar; öbür üç pencerede en az bir ekranda ilk ekranın altında kalır. Gönderim kutusunun son satırı 1280×690'da sığmaz. Onay düğmesi dört pencerede de görünür.
  - 860 pikselden dar ekranda istek sabit durmaz.
- **Ne olursa değiştiririz:** Mesajlar okunmadan onaylanıyorsa onay kutusunu geniş ekranda da mesajların altına alırız. Telefonda zaten öyle: onay kutusu mesajlardan sonra gelir. Uygulamada bu yalnız görünüşte değil sayfanın sırasında da böyle olmalı; yoksa klavyeyle gezen biri düğmeye mesajlardan önce ulaşır.
- **Koruyan:** Henüz yok. Ölçülebilen iki şey ekranla birlikte browser testi olur: hiçbir genişlikte yana taşma olmaması ve onay beklerken 1280×690 pencerede SMS ile e-posta konusunun ilk ekranda durması.

## 14. Söz ile kural arasındaki bağ ekranda görünür

- **Seçilen:**
  - İstekte anlaşılan her sözün altı çizili ve numarası var. Sağda aynı numara ve aynı çizgiyle o sözden çıkan satır durur.
  - Üç çizgi var: düz yeşil kitleyi belirleyen söz, noktalı gri mesajı biçimlendiren söz, dalgalı turuncu sorulan söz.
  - Fareyle ya da Tab ile bir söze gelince söz ve satırı birlikte dolar. Kitle sözü de mesaj sözü de aynı yeşille dolar; ikisinin farkı dolguda değil, alttaki çizgide kalır. Sorulan söz turuncuyla dolar, çünkü henüz bir kurala bağlı değil. Dolan sözün numarası metin rengine döner.
- **Elenen:**
  - Kuralı yalnız sağda bir liste olarak göstermek. Hangi sözün nasıl okunduğu görünmez; biçimi doğru ama anlamı yanlış bir kural gözden kaçar.
  - İki tarafta aynı dolgu rengi. Sol zemin renkli olduğu için ilk çizimde dolgunun zemine oranı solda 1,10, sağda 1,21 ölçüldü ve soldaki söz neredeyse hiç değişmedi.
  - Mesaj sözlerine gri dolgu. Zemine oranı yeşilinkiyle aynıydı (1,25), ama göze vurgulanmış değil, pasif ya da kapalı gibi geldi.
- **Neden:** Pazarlamacı onaylamadan önce sistemin onu doğru anladığını tek bakışta görmeli. Dolgu iki bölümde de aynı şeyi söylüyor: bu söz bu satıra bağlı.
- **Bedeli:** Sistem her kural için hangi sözden çıktığını da söylemek zorunda. Bu, Claude'un çıktısına bir alan ve backend'e bir doğrulama daha ekler. Dolgu sözün türünü söylemez; türü çizgi ve bölümün başlığı söyler.
- **Ne olursa değiştiririz:** Bir kural birden çok sözden çıkıyorsa ya da hiçbir söze bağlanamıyorsa gösterimi yeniden düşünürüz.
- **Koruyan:** Henüz yok. Çizimde tarayıcıda ölçüldü: dolgunun zemine oranı fareyle ve Tab ile, kitle sözünde de mesaj sözünde de solda 1,25, sağda 1,24. Dolgunun üstünde numaranın kontrastı en az 11,4, çizginin en az 3,8. Ekranla birlikte browser testi olacak kısmı: bir söze gelince sözün ve satırının birlikte dolması, kitle sözü ile mesaj sözünde dolgunun aynı olması.

## 15. Renkler

- **Seçilen:** Sağ taraf beyaz (`#FFFFFF`), sol zemin açık gri-yeşil (`#E7EEEA`), metin koyu çam (`#10201C`), ikincil metin `#44534C`. Bağ rengi yeşil (`#08705F`, düz çizgi), mesaj sözlerinin çizgisi gri (`#5C6B64`, noktalı), soru turuncu (`#A5410B`, dalgalı). Üzerine gelinen sözün dolgusu açık yeşil: solda `#9CE2D4`, sağda `#C6EFE6`. Yeşil yalnız söz ile kural arasındaki bağda, turuncu yalnız sorulan sözde kullanılır. Düğmeler, linkler, klavye odağı ve gönderilemeyen mesaj uyarısı renk taşımaz: açık zeminde metin rengindedir, koyu kutuda beyazdır.
- **Elenen:**
  - Mavi alt çizgi. Altı çizili mavi yazı link sanılır; ilk çizimde öyleydi.
  - Hazır bir paletin grisi (`#F3F4F6`). Ürüne ait bir seçim değildi.
  - Krem zemin ile kiremit vurgu, koyu zemin ile neon vurgu gibi çok görülen kalıplar.
  - Gradient, gölge, süs ikonları.
- **Neden:** Yeşil "eşleşti" diye okunur; kırmızı gibi hata ya da mavi gibi link anlamı taşımaz. Turuncu yeşilin karşıtıdır, "henüz eşleşmedi"yi hata demeden ayırır. Zemin yeşille aynı renk ailesinden; böylece ekranda yalnız iki canlı renk kalır ve ikisinin de tek anlamı vardır: yeşil bağ, turuncu soru.
- **Bedeli:** Yeşil ile griyi ayıramayan biri için renk yetmez. Bu yüzden anlam yalnız renkte durmaz: üç çizginin biçimi de ayrıdır (düz, noktalı, dalgalı) ve sorulan sözde numara yerine soru işareti vardır.
- **Ne olursa değiştiririz:** Ürüne ait marka renkleri verilirse.
- **Koruyan:** Henüz yok. Hesaplanan kontrastlar: metin beyazda 16,9, ikincil metin sol zeminde 6,9, bağ rengi sol zeminde 5,1.

## 16. Yazı tipleri: Source Serif 4 ve Public Sans

- **Seçilen:** Pazarlamacının sözleri ve müşteriye gidecek metinler Source Serif 4 ile, sistemin söylediği her şey Public Sans ile yazılır. Dosyalar uygulamayla birlikte gelir, internetten inmez.
- **Elenen:**
  - Newsreader ve Figtree (ilk taslağın çifti). Küçük yazısı daha ince.
  - Literata ve Instrument Sans. Önce bu seçildi; küçük yazı iki kat büyütülüp yan yana konunca kelime aralarının dar olduğu görüldü.
  - İşletim sisteminin kendi yazı tipleri. Her bilgisayarda başka görünür.
  - Yazı tiplerini Google'dan yüklemek. İnternetsiz açan başka bir ekran görür.
- **Neden:** İsteğin sözleri ile sistemin ondan anladığı, yazı tipinden de ayrılsın. Üç çift aynı Türkçe metinle karşılaştırıldı: ğ, ş, ı, İ üçünde de düzgün, rakamlar tabloda üçünde de hizalı; küçük yazıda en rahat okunan bu çift oldu.
- **Bedeli:** İki dependency ve yalnız Latin ile Latin-ext dosyaları alınırsa 138.508 bayt. İtalik yok.
- **Ne olursa değiştiririz:** Paketlerin hazır ayarı bütün alfabeleri yüklüyorsa yalnız bu dört dosyayı elle bağlarız; toplam 150 KB'ı geçmeyecek.

## 17. Ekranın uyduğu kurallar

- **Seçilen, ölçülebilenler:**
  - Soruda cevap baştan seçili gelmez; cevap verilmeden düğme çalışmaz (ilke 1).
  - Durum adları sabit bir listedir: "Gönderildi", "Sırada", "Yeniden denenecek", "Sonucu bilinmiyor", "Gönderilemedi", "İzni geri çekildi, gönderilmedi". "Ulaştı" diye bir durum yoktur; ekran "Gönderildi"nin ne demek olduğunu yazar: gönderim servisi mesajı kabul etti (ilke 2).
  - Gönderim tablosunda durumlar satır, SMS ve e-posta sütundur. Her kişi tek bir satırdadır; her sütunun satırları toplamına eşittir.
  - Metinleri kimin yazdığı her ekranda görünür. API key yokken "Claude bağlı değil" yazar (ilke 2).
  - Kurala uyan kişi sayısı ile mesaj alacak kişi sayısı ayrı yazılır.
  - Karakter sayacı, ada ayrılan 18 karakteri söyler.
  - "provider", "email" ve "şablon" sözleri ekranda geçmez.
- **Seçilen, okuyarak bakılanlar:**
  - Ekrandaki hiçbir cümle, yanında duran sayıyla ya da başka bir cümleyle çelişmez.
  - Ekran pazarlamacının diliyle konuşur: "gönderim servisi", "e-posta", "Ad yerini göster", "Kitleyi ve mesajları hazırla".
- **Elenen:** Önceden seçili cevap; "ulaştı"; sistemin kendi sözleri; toplamı ancak dipnotla tutan tablo.
- **Neden:** İlk üç ilkenin ekrandaki karşılığı. Çizim iki ayrı incelemeden geçti ve bu kuralların her biri orada bulunan somut bir hatadan çıktı.
- **Bedeli:** Ölçülebilen yedi kuralın her biri bir browser testi ister. Son iki kuralı test koruyamaz; ekran her değiştiğinde okuyarak bakmak gerekir.
- **Ne olursa değiştiririz:** Bir kural gerçek kullanımda pazarlamacıyı yavaşlatıyorsa.
- **Koruyan:** Henüz yok. Ölçülebilen yedi kuralın testi ekranla birlikte yazılır ve burada adıyla anılır. Okuyarak bakılan iki kural testsiz kalır.

## 18. CI: her push'ta ayrı işler, cache yok

- **Seçilen:** GitHub Actions. Her branch'e yapılan her push'ta ayrı işler temiz bir makinede koşar: `make test` ve `.env` olmadan `docker compose up`. Üçüncü iş, `make race`, karar 29 ile eklendi. Secret kullanılmaz; işlerin repo'ya yalnız okuma izni vardır. Cache yoktur. `actions/checkout` sürüm adıyla değil commit'iyle sabitlenir.
- **Elenen:**
  - Tek iş. `make test` de `compose.yaml`'ı açıyor, ama kendi proje adıyla, rastgele bir portta ve test dosyasıyla birlikte. README'deki komutun kendisini, 8080 portunu ve `.env`'siz açılışı denemiyor. Tek işte biri düşünce öbürünün sonucu da görünmezdi.
  - Docker cache'i. Koşuyu hızlandırır ama süreyi yanlış gösterir: repo'yu ilk kez indiren kişinin bilgisayarında cache yoktur.
  - Yalnız `main`'de koşmak. Bozuk bir değişiklik merge edilmeden görülmezdi.
- **Neden:** `make test`'in bir bilgisayarda geçmesi yalnız o bilgisayarda çalıştığını gösterir. Mail hem testlerin hem anahtarsız açılışın sorunsuz çalışmasını istiyor; ikisi de temiz bir makinede denenmeli.
- **Bedeli:** Her koşu bütün imajları baştan indirir ve derler. Süre GitHub'ın makinesinde ve ağında ölçülür; daha yavaş bir bağlantıda ilk koşu daha uzun sürer. Makine Linux/amd64'tür; macOS ve Windows denenmiş olmaz. O makinede Go ve Node kuruludur, yani CI "yalnız Docker olan bilgisayar"ı kanıtlamaz; testler yine de container içinde koşar. `actions/checkout` elle güncellenir.
- **Ne olursa değiştiririz:** `make test` temiz makinede 5 dakikayı geçerse önce nedenine bakarız. Ağır yük denemeleri gelirse ayrı bir komuta alınır, CI ikisini de koşar.
- **Koruyan:** `.github/workflows/ci.yml`. `make test` adımı süresini yazar ve 300 saniyeyi geçerse düşer. İlk koşuda 3 dakika 29 saniye sürdü (Docker 29.4.2, Compose 5.1.3). `/readyz` sınırı bilerek bozulan `ci-red-proof` branch'inde `make test` işi kırmızı oldu, açılış işi yeşil kaldı; o branch merge edilmez.

## 19. İlk iş bütün yolu en basit haliyle baştan sona kurmak

- **Seçilen:** Özellikler tek tek derinleştirilmeden önce Case'in örnek isteği baştan sona çalıştırıldı: istek, kitle, iki metin, onay, kuyruk, gönderim, "tamamlandı". Sonradan değiştirmesi zor şeyler (mesajın altı durumu, metnin ayrı kayıt olması, kampanya sürümü, mesajı tutan worker'ın süresi) tablolarda ilk günden var; özellikleri sonra yazılacak. Basit bırakılanlar README'de listeli.
- **Elenen:** Parçaları sırayla bitirmek: önce kitle, sonra içerik, sonra gönderim.
- **Neden:** Hazırlık denemesinde parçalar ayrı ayrı yazıldı ve asıl hatalar birleşince çıktı. Bütün yol en başta görülsün.
- **Bedeli:** Dilim bittiğinde hiçbir parça tam değil: karakter sınırı, retry, hız sınırı, soru cevaplama yok.
- **Ne olursa değiştiririz:** Değişmez; bu bir sıra kararı.
- **Koruyan:** `e2e/tests/campaign.spec.ts`: isteği yazıp "tamamlandı"yı görüyor ve gönderim servisinin kayıt defterindeki sayıyı ekrandakiyle karşılaştırıyor.

## 20. Dört program, tek imaj

- **Seçilen:** `server` (API, sayfa, canlı görünüm, hazırlama), `worker` (gönderim), `provider` (mock gönderim servisi) ve `llm` (mock LLM) ayrı process. Dördü aynı imajdan çalışır; servis hangi programı çalıştıracağını `entrypoint` ile seçer. Yalnız `server`'ın portu dışarı açık; kayıt defteri sayfasını `server` kendi portundan gösterir.
- **Elenen:**
  - Tek program içinde goroutine'ler. Worker'ın ve gönderim servisinin çökmesi, ağın kopması denenemezdi.
  - Her servise ayrı imaj. `make test` süresi artardı.
  - Hazırlamayı da `worker`'a vermek. Worker kapalıyken browser testi daha kitle görünmeden düşerdi; gönderimi sınadığı belli olmazdı.
- **Neden:** Mesajı gönderen ile mesajı kabul eden ayrı olmalı ki arada olanlar (cevapsız kalan istek, yarıda duran worker) gerçek olsun.
- **Bedeli:** Beş servis, dört healthcheck. `server` iki iş yapıyor: istek cevaplıyor ve arkada kampanya hazırlıyor.
- **Ne olursa değiştiririz:** Hazırlama `server`'ı yavaşlatırsa ayrı bir programa alınır; kod zaten database'deki bir bekletme süresiyle iş alıyor.
- **Koruyan:** `Makefile`: her servis için port ve kullanıcı kontrolü. Worker kapalıyken browser testinin düştüğü bir kez elle görüldü.

## 21. Plan tek sütun, istek ekrana parçalara bölünmüş gider

- **Seçilen:** Modelin cevabı backend'de doğrulandıktan sonra kampanyanın `plan` sütununa JSON olarak yazılır; yalnız doğrulanmış plan yazılır. Plan, isteği parçalara bölünmüş tutar: her parça bir yazı ve bağlı olduğu kuralların numaraları. Bir parça iki kurala bağlanabilir ("Son 30 günde" hem sepete hem alışverişe ait). Ekrana da bu parçalar gider.
- **Elenen:**
  - Dört tablo (`phrases`, `rules`, `rule_phrases`, `questions`). İlk planım buydu; bu dilim için gereğinden ağırdı.
  - Sözün yerini sayı olarak yollamak. Go bayt sayar, tarayıcı UTF-16 birimi; "İstanbul'daki" gibi sözlerde kayardı.
- **Neden:** Mail "gereksiz karmaşıklık yaratmadan" diyor. Plan hep bütün olarak okunup yazılıyor; ayrı tablolar bir işe yaramıyordu.
- **Bedeli:** Database planın içini denetleyemez; denetim Go'da (`campaign.Build`). Kurallar üzerinden sorgu yazmak zor.
- **Ne olursa değiştiririz:** Kurallar kampanyalar arasında aranacak ya da raporlanacaksa tabloya alınır.
- **Koruyan:** `campaign_test.go`: `TestThePlanIsTheBriefInPiecesTiedToTheirRules`, `TestAPlanThatDoesNotFitTheBriefIsRefusedOrAsked`, `TestAPhraseIsPlacedWhereItIsFree`.

## 22. Kuralı model önerir, sorguyu kod kurar; izni kod ekler

- **Seçilen:** Model yalnız kapalı bir listeden kural türü seçer (olay, şehir, konu, ton) ve her kural için istekten aynen alınmış sözleri verir. Backend sözü istekte harfi harfine arar; bulamazsa planı reddeder. Kayıtlarda olmayan şehir tahmin edilmez, sorulur. Kime gideceğini söyleyen kural yoksa yine sorulur. Sorguyu kod kurar, her değer parametre olarak gider. İzin ve adres koşulunu her kanal için kod ekler: reddetmiş olan da, hiç izin kaydı olmayan da listeye girmez.
- **Elenen:** Modelin SQL ya da serbest biçimli filtre yazması; izin koşulunu modelin eklemesi.
- **Neden:** Case modelin çıktısının SQL olarak çalıştırılmamasını istiyor. İzin bir güvenlik koşulu; modelin unutabileceği bir şeye bırakılamaz.
- **Bedeli:** Listede olmayan bir istek ("son siparişi 500 liradan büyük olanlar") bugün anlaşılmaz; yeni kural türü kod ister.
- **Ne olursa değiştiririz:** Kural türleri çoğalırsa "ve/veya" içeren bir ağaç gerekir.
- **Koruyan:** `campaign_test.go`: `TestWhoTheSampleBriefReaches`, `TestApprovingWritesOneMessageForEveryoneWhoMayGetOne`. İzin koşulu silinince üç test kırmızı oluyor (görüldü).

## 23. Plan API'nin şemasıyla, iki metin talimatla istenen JSON ile gelir

- **Seçilen:** Üç ayrı çağrı. Plan, API'nin JSON şemasıyla (`output_config.format`) gelir. SMS ve e-posta da JSON'dur, ama biçim talimatta istenir, şema API'ye gönderilmez. Metin gelirken yarım JSON'dan okunup ekrana akar; bitince kod JSON'u sıkıca denetler: tek nesne, yalnız bilinen alanlar, önünde ve arkasında hiçbir şey.
- **Elenen:**
  - Üç çağrıda da şema. Doküman, şemalı çıktıda bir metnin ancak ilk 200 baytından sonra parça parça geldiğini söylüyor; SMS hiç akmazdı. Hazırlık denemesinde gerçek Claude ile ölçülmüştü: şemayla SMS hep tek parça geldi.
  - İki metni düz metin istemek. Case çıktının JSON olmasını istiyor.
- **Neden:** Hem metin ekrana aksın hem çıktı JSON olsun ve denetlensin. Hazırlık denemesinde şemasız JSON 8 ile 12 parça geldi ve 24 cevabın 24'ü denetimden geçti.
- **Bedeli:** İki metinde biçimi API garanti etmiyor; bozuk bir cevap kampanyayı "hazırlanamadı" yapar. 12 SMS'in 5'inde parçalar neredeyse aynı anda ulaşmıştı; gerçek Claude ile yeniden ölçülecek.
- **Ne olursa değiştiririz:** Gerçek Claude'da denetimden geçmeyen cevap görülürse o çağrı da şemaya alınır.
- **Koruyan:** `llm/llm_test.go`: `TestPartialReadsUnfinishedJSON`, `TestACompleteAnswerIsCheckedStrictly`. Gerçek Claude ile henüz denenmedi.

## 24. Mock LLM, Messages API'yi konuşan ayrı bir program

- **Seçilen:** Mock, Claude'un Messages API'siyle aynı adresi (`POST /v1/messages`), aynı streaming olaylarını ve aynı hata gövdesini kullanır. Uygulama ona resmî Go SDK'sıyla, adresi ayardan okuyarak konuşur; kodda "mock ise" diye bir ayrım yoktur. Mock bir kalıp okuyucudur: örnek isteği ve onun şehir, gün ve indirim değişikliklerini anlar; anlamadığı sözü kurala çevirmez, soruya çevirir. Metni kimin yazdığı ekranda görünür.
- **Elenen:**
  - Uygulamanın içinde ikinci bir yazıcı (interface'in mock hali). Gerçek yol test edilmeden kalırdı.
  - Mock olarak ikinci bir AI. Testler tekrarlanamaz olurdu.
- **Neden:** Gerçeğe geçince yalnız adres ve key değişsin; testlerin koştuğu yol ile gerçek yol aynı olsun.
- **Bedeli:** Mock'un gerçeğe benzerliği yalnız SDK'nın onu okuyabilmesiyle ve dokümanla sınandı. Düşünme blokları, ret ve token sınırı gibi durumları mock üretmiyor.
- **Ne olursa değiştiririz:** Gerçek Claude ile ilk denemede fark çıkarsa mock ona göre düzeltilir.
- **Koruyan:** `mockllm/mockllm_test.go`: mock, uygulamanın gerçek istemcisiyle sürülüyor.

## 25. Canlı bilgi SSE ile, her olay kampanyanın tam görünümü

- **Seçilen:** Hazırlama ve gönderim sunucuda sürer, ekran yalnız izler. Ekranın gösterdiği her şey database'den okunur (akan metin de oraya yazılır). Canlı bilgi SSE ile gelir; her olay kampanyanın tam görünümüdür ve yalnız değiştiğinde yollanır.
- **Elenen:**
  - WebSocket. Bilgi yalnız sunucudan ekrana akıyor; iki yönlü kanal gerekmiyor.
  - Yalnız değişen parçayı yollamak. Kopan bağlantıda kaçan parçaları yeniden oynatmak gerekirdi.
  - Akan metni sunucunun belleğinde tutmak. Sayfa yenilenince ya da sunucu yeniden başlayınca kaybolurdu.
- **Neden:** Bilgi tek yönlü akıyor ve bağlantı kopunca tarayıcı kendisi yeniden bağlanıyor. Sayfayı yenileyen ya da kapatıp açan, kampanyayı kaldığı yerde görmeli.
- **Bedeli:** Açık her ekran için sunucu database'e saniyede dört kez bakar. Metin yazılırken database'e sık yazılır.
- **Ne olursa değiştiririz:** Aynı anda çok ekran açık olursa bakma yerine database bildirimi (LISTEN/NOTIFY) kullanılır.
- **Koruyan:** `web/api_test.go`: `TestTheLiveStreamSendsTheViewAndThenEveryChange`; browser testi sayfayı onaydan önce yeniliyor.

## 26. Onay tek transaction; mesajın sonucunu yalnız onu tutan yazar

- **Seçilen:**
  - Onay ile kuyruğa yazma tek transaction'dır. Onay, ekranda görülen sürümü ve SMS ile e-posta sayısını taşır; biri değiştiyse hiçbir şey yazılmaz. Aynı onay ikinci kez gelirse yeni mesaj yazılmaz.
  - Aynı kampanyada aynı kişiye aynı kanaldan ikinci mesajı database reddeder. Mesajın değişmeyen kimliği gönderim servisine idempotency key olarak gider.
  - Worker mesajı bir süreliğine alır; sonucu yalnız o süre dolmadan, alan worker yazabilir.
  - Cevabı gelmeyen (zaman aşımı, kopan bağlantı) ya da worker'ı duran mesaj "Sonucu bilinmiyor" olur ve yeniden gönderilmez.
  - Gönderim servisi aynı key'i ikinci kez de kabul eder ve kayıt defterine ayrı satır yazar.
- **Elenen:**
  - Süresi dolan mesajı yeniden göndermek. Servis ilkini kabul ettiyse aynı kişiye iki mesaj giderdi.
  - Gönderim servisinin tekrar eden key'i sessizce yutması. Bizim tekrar hatamız gizlenirdi.
- **Neden:** Emin değilsek göndermeyelim (ilke 1); ekran bilmediğini biliyormuş gibi göstermesin (ilke 2). Kayıt defteri, uygulamanın kendi tablolarından bağımsız bir tanık olsun.
- **Bedeli:** Sonucu bilinmeyen mesaj bu dilimde öylece kalır; gerçekte gitmiş ya da gitmemiş olabilir. Retry adımında gönderim servisine sorulacak.
- **Ne olursa değiştiririz:** Retry adımında: servis aynı key'i tanıyıp ilk cevabı verecekse yeniden gönderme güvenli olur.
- **Koruyan:** `campaign_test.go`: `TestApprovingWritesNothingWhenWhatWasSeenIsNoLongerTrue`, `TestTheSameApprovalManyTimesWritesTheMessagesOnce`. `send_test.go`: `TestTwoWorkersAtOnceSendEachMessageOnceAndFinishTheCampaign`, `TestWhatTheProviderSaysDecidesTheState`, `TestAMessageWhoseWorkerStoppedBecomesUnknownAndOnlyItsHolderMayWrite`.

## 27. Seed herkese aynı kişileri verir, günler İstanbul takvimiyle sayılır

- **Seçilen:** 5.000 uydurma müşteri. Her alan kişinin numarasından ve alanın kendi numarasından türetilir. Olaylar ilk kurulum gününe göre yazılır ve o gün database'de saklanır; kurulum gününe ve sonrasına olay düşmez. "Son N gün" İstanbul'da gece yarısından sayılır. İlk on kişi elle yazılmış tanıklardır: izni olmayan, izin kaydı hiç olmayan, adsız, aynı telefonu paylaşan iki kişi, tam 30 ve 31 gün önce sepete ekleyenler.
- **Elenen:**
  - Rastgele üretim. Her kurulumda başka sayılar çıkar, testler sabit sayıya bakamazdı.
  - Sabit tarihli olaylar. Bir hafta sonra kuran "son 30 gün"de başka sayı görürdü.
  - Alanları sırayla tek bir rastgele akıştan çekmek. Sonradan bir alan (dil) eklenince herkes değişirdi.
- **Neden:** Sabah erken, gece geç ya da bir hafta sonra kuran da aynı sayıları görsün.
- **Bedeli:** Kurulumdan günler sonra bakan kişi, olaylar eskidiği için başka sayı görür; bu gerçek bir sistemde de böyledir.
- **Ne olursa değiştiririz:** Değerlendirme kurulumdan günler sonra yapılacaksa olayları "bugüne" göre yeniden tarihleyen bir komut eklenir.
- **Koruyan:** `db/seed_test.go`: parmak izi testi ve `TestTheNumbersDoNotDependOnTheHourOrTheDayOfInstallation`, `TestASecondStartChangesNothing`.

## 28. Tablolar numaralı migration dosyalarıyla, açılışta sunucu tarafından kurulur

- **Seçilen:** Şema `backend/internal/db/migrations/` altında numaralı SQL dosyalarıdır. `server` açılışta eksik olanları sırayla, tek transaction'da ve bir database kilidi altında uygular. Sunucu önce dinlemeye başlar, database'i arkada hazırlar; hazır olana kadar `/readyz` ve API 503 döner, container'ın healthcheck'i `/readyz`'e bakar. `worker` şemanın hazır olmasını bekler.
- **Elenen:**
  - Bir migration kütüphanesi. İhtiyaç birkaç satırlık kodla karşılanıyor.
  - Önce migration, sonra dinleme. Database yokken sunucu hiç açılmaz, "database'e ulaşılamıyor" ekranı gösterilemezdi.
- **Neden:** Tablo değişiklikleri tek bir process tarafından ve sırayla uygulansın.
- **Bedeli:** Geri alma (down) dosyası yok. İçinde veri olan eski bir kopyanın yeni sürümle açılması henüz denenmedi; ikinci migration gelince denenecek.
- **Ne olursa değiştiririz:** Geri alma gerekirse ya da migration'lar uzun sürmeye başlarsa.
- **Koruyan:** `db/seed_test.go`: `TestReadyOnlyAfterMigrationsAndSeed`; `web/api_test.go`: `TestTheAPIAnswers503UntilTheDatabaseIsPrepared`.

## 29. Race dedektörü ayrı bir komutta: `make race`

- **Seçilen:** `make test` backend testlerini race dedektörü olmadan koşar. Aynı testler `make race` ile dedektör açıkken koşar; CI bunu her push'ta ayrı bir iş olarak çalıştırır. Test imajı programların derlendiği aşamadan başlar; böylece büyük SDK `make test`'te bir kez derlenir, her kontrol için yeniden derlenmez.
- **Elenen:**
  - Race'i `make test`'te tutup derlemeleri sıraya koymak. CI'daki süre için tahmin 250 saniye civarıydı (ölçülmedi); sınırın dibinde kalırdı ve her yeni test riski büyütürdü.
  - Derlemeyi imajların derlendiği aşamaya almak (`d83a930`). Yerelde `make test` 134 saniyeden 120'ye indi, ama CI'ın makinesinde üç derleme aynı anda koşunca 444 saniye sürdü. O commit'in iddiası CI'da tutmadı.
  - Race dedektörünü bırakmak. Birden çok worker aynı anda çalışıyor; data race görünmez kalırdı.
  - Docker cache'i açmak ya da 300 saniye sınırını gevşetmek (karar 18).
- **Neden:** `make test`'i çalıştıran kişi beklemesin, ama race kontrolünü de kaybetmeyelim.
- **Bedeli:** Yalnız `make test` çalıştıran kişi race dedektörünü koşmamış olur; README iki komutun farkını yazar. CI'da bir iş daha var. `go vet` artık programlarla aynı ayarla, cgo kapalıyken koşar.
- **Ne olursa değiştiririz:** Race'li derleme `make test`'in süresine rahat sığacak kadar kısalırsa iki komut yeniden birleşir.
- **Koruyan:** `.github/workflows/ci.yml`: `race` işi. `make test` işi süresini yazar ve 300 saniyeyi geçerse düşer; bu karardan önceki iki koşu 248 ve 444 saniyeydi.
