# Kararlar

## Kararlar çelişince bakılan üç ilke

1. Emin değilsek göndermeyelim: önerelim ve neyi varsaydığımızı gösterelim; yalnız yanlış tahminin yanlış kişiye ya da kimsenin karar vermediği bir söze yol açacağı yerde soralım. (İlk hali "soralım" idi; karar 32.)
2. Ekran bilmediğini biliyormuş gibi göstermesin.
3. İki yol aynı işi görüyorsa basit olanı seçelim.

Her kararda dört şey yazar: seçilen, elenen, bedeli ve ne olursa değiştireceğimiz.

Bir kuralı type ya da test ile koruyabiliyorsak yalnız buraya yazıp bırakmıyoruz. Kuralı koruyan test ya da type, kararın altında adıyla anılır.

## Dizin

Kararlar yazıldıkları sırayla durur. Bir kararı sonradan değiştiren karar, ikisinde de numarasıyla anılır.

| Konu | Kararlar |
|---|---|
| Teknoloji ve kurulum | 1 Go · 2 kuyruk PostgreSQL'de · 3 Vue ve TypeScript · 5 PostgreSQL 18 · 6 şifresiz database · 8 `/readyz` · 9 `net/http` · 10 sayfayı Go sunar · 11 TypeScript 6.0 · 20 dört program, tek imaj · 28 migration'lar |
| Claude ve denetim | 21 plan tek sütun · 22 kuralı model önerir, sorguyu kod kurar · 23 JSON şeması · 24 mock LLM · 32 önerir, üç durumda sorar · 35 yanlış metin gidemez · 37 düzeltme yerinde · 38 Claude ya da mock, harcama · 44 kullanılmayan söz · 53 yön ve sayılar · 54 sözün kaynağı · 55 "Ne değişsin?" · 57 sözden fazlası yok |
| Kitle ve veri | 27 seed · 33 seed'in ikinci sürümü · 36 bir adrese tek mesaj · 51 "alışveriş yapmayan"ın okunuşu |
| Onay ve gönderim | 26 tek transaction · 40 "aynı mesaj" · 41 donmuş liste · 45 aynı key ile yeniden deneme · 46 hız sınırı · 47 kanal bekler · 48 ölen worker · 49 son bakış · 50 arızalar, canlı ekran, `/metrics` · 52 hazırlık kilidi · 58 A/B · 59 durdurma ve kanıt kartı · 60 ileri saat |
| Ekran | 4 ad payı · 13 beş adım · 14 söz ile kural bağı · 15 renkler · 16 yazı tipleri · 17 ekran kuralları · 25 SSE · 30 noktalar ve harita · 31 metin ne zaman yazılır · 34 akış · 42 görünüm sırası · 56 SMS parçası |
| Güvenlik | 6 · 22 · 30 · 35 · 38 · 43 yalnız `localhost`, güvenlik başlıkları · 57 |
| Test ve CI | 7 container'da · 12 gerçek sunucu · 18 CI · 19 önce bütün yol · 29 `make race` · 39 ölçüm |

## Ölçek: bugün ne yapıyor, 1 milyon kişide ilk ne tıkanır

Ölçülenler 5.000 müşteri ve 19.343 siparişle: kampanya görünümü 21–25 ms, bir kampanyanın kişileri 31–35 ms (karar 36). `make test-load` bir ve üç worker'la binlerce mesaj gönderir. **1 milyon kişi denenmedi;** aşağıdaki sıra kodun yaptığı işten çıkarıldı.

| Sıra | Ne tıkanır | Bugün ne yapıyor | Ne değişir |
|---|---|---|---|
| 1 | **Kitle sayımı** | Görünüm her okunduğunda (açık her ekran için saniyede dört kez) kitle bütün müşteriler üzerinden yeniden sayılır (`Count`). Süre müşteri sayısıyla büyür. | Sayılar plan değişince bir kez hesaplanıp saklanır; ekran saklananı okur. Yoklamanın yerine LISTEN/NOTIFY gelir (karar 25). |
| 2 | **Listeyi dondurma ve onay** | Alıcıların tamamı tek transaction'da yazılır; onay kuyruğu da öyle doldurur (`freeze`, `enqueue`). Bir SQL en çok 15 saniye sürebilir (`compose.yaml`, `statement_timeout`): sığmazsa liste ya da onay yazılamaz, yarım da kalmaz. Onaylar sırayla işlenir, uzun süren onay öbürlerini bekletir. | Liste donmuş kalır, kuyruk ondan parça parça doldurulur ve kampanyanın yeni bir ara durumu olur. Database aynı kişiye ikinci satırı zaten reddettiği için yarıda kalan parça güvenle yinelenir. |
| 3 | **Son bakış** | Her 8 mesajlık parti için izinler ve "bu arada satın aldı" yeniden sorulur. Sorgu, reddedenlerin adreslerini ve dönemin siparişlerini bütün müşteriler için toplar, sonra partiyle eşler. | Yalnız partideki kişiler ve adresleri sorulur; bunun için kişiye göre index gerekir. Kural yine `from`'da kalmalı (karar 49). |
| 4 | **Hız sayacı** | Kanal başına tek satır; her istek onu günceller. Servisin sınırı saniyede 100 olduğu sürece yeter. Sınır binlere çıkarsa bütün worker'lar o satırda sıraya girer. | Worker'lar sırayı tek tek değil küçük demetlerle alır, ya da her gönderici hesabın kendi satırı olur. Bedeli karar 46'da yazılı: demet, saat atlarsa birlikte çıkar. |
| 5 | **Kuyruk tablosu** | Mesajlar tek tabloda birikir, silinmez. Worker'lar `SKIP LOCKED` ile birbirini beklemeden, onay sırasıyla alır: büyük bir kampanya arkasındaki küçüğü bekletir. | Tablo kampanyaya ya da aya göre bölünür, bitenler arşivlenir; kanal kampanyalar arasında sırayla döner. Ayrı bir kuyruk programı ancak ölçüm isterse (karar 2). |

**Sınırın kendisi:** kanal başına saniyede 100 mesajla 1 milyon SMS en iyi durumda 2 saat 47 dakika, bugünkü 70 hızıyla yaklaşık 4 saat sürer. Worker eklemek bunu kısaltmaz; servisten daha yüksek bir sınır ya da ikinci bir hesap gerekir.

**Büyümeyenler:** Claude'a giden iş kampanya başınadır, kişi sayısıyla artmaz. Ekran en çok 5.000 nokta çizer (karar 30). Mock servisin defteri belleğe okunan tek dosyadır ve büyük hacim için değildir; gerçek serviste yeri yok.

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

## 13. Ekran düzeni: beş adım, ekranda hep tek adım ve tek ana düğme; yanında müşteriler nokta olarak

Bu karar 30 Aralık'ta yeniden yazıldı. İlk hali başka bir çizime dayanıyordu; o çizimden neden vazgeçildiği "Elenen" altında.

- **Seçilen:**
  - Beş adım: İstek, Kitle, Mesajlar, Onay, Gönderim. Ekranda hep tek adım ve o adımın tek ana düğmesi durur. Üstte adımların sırası var; biten adıma oradan dönülür.
  - Hangi adıma bakıldığı adreste yazar (`#/kampanya/12/kitle`). Sayfa yenilenince aynı adım açılır. Adresinde adım olmayan kampanya (listeden açılan) kendi bulunduğu adımda açılır.
  - Kampanyanın henüz varmadığı adım açılmaz: kitle belli değilken ya da kitlede kimse kalmadıysa Mesajlar, onaydan önce Gönderim. Kitle boşsa ekran hangi sözden sonra kimse kalmadığını yazar ve tek ana düğme isteğe götürür.
  - Gönderim başlayınca istek ve mesajlar yalnız okunur.
  - "İsteği düzelt" isteği açar; değişen istek aynı kampanyada baştan okunur: cevaplar, plan, yazılmış metinler ve alıcı listesi eski sözle birlikte gider, kampanyanın numarası ve adresi aynı kalır. Onaydan sonra istek değişmez. (İlk hali "değişen istek yeni bir kampanya olur" idi; sahibi 31 Aralık'ta değiştirdi. Başka bir kampanya için üstteki "Yeni kampanya" var.)
  - Adımın yanında koyu bir bölmede müşteriler durur: her nokta bir müşteri (karar 30).
  - 861 piksel ve üstünde iki sütun: adım solda, noktalar sağda. Sayfa pencere kadar uzundur; adım kendi bölmesinde kayar, düğmesi ve noktalar yerinde kalır. 860 pikselin altında tek sütun: önce noktalar, altında adım; adımın düğmesi pencerenin altına yapışık durur.
- **Elenen:**
  - **İlk çizim: istek solda hep durur, o an gereken şey tek koyu kutuda, kime ile ne sağda yan yana iki sütunda.** Uygulama yazılıp kullanılınca görülen: adım adım bir şey olmuyordu. Her durumda aynı iki sütun duruyordu, sağ taraf çoğu zaman boştu ve ilerlendiği belli değildi. O kararın gerekçesi ("kime ile ne yan yana durunca kural ve mesaj birlikte görünür") çizimde doğru görünmüş, kullanımda tutmamıştı.
  - Adımı kampanyanın durumundan çıkarmak. Mesajlar ve Onay sunucuda tek durumdur ("onayını bekliyor"); Mesajlar'a bakarken sayfayı yenileyen Onay'a düşerdi. (Bu karar yazıldığında Kitle de aynı durumdaydı; karar 31 onu ayırdı.)
  - Adımı database'e yazmak. Hangi adıma bakıldığı kampanyanın değil, bakanın bilgisidir; iki sekme birbirini sürüklerdi.
  - Değişen isteği yeni bir kampanya yapmak. İlk hali buydu, çünkü yerinde düzenleme planın ve iki metnin yeniden yazılmasını ve sürüm artışını istiyordu; bunlar artık var (`campaign.ChangeBrief`). Her düzeltme listede yarım bir kampanya bırakıyordu.
  - Onaylanan taslaktaki parçaları, arkaları yazılmadan koymak. Cevap düğmeleri, metin düzenleme, saniyelik hız çizimi ve "yaklaşık N saniye kaldı" arkalarıyla birlikte sonradan geldi (karar 32, 35 ve 50). "/160" sayacı yok.
- **Neden:** Pazarlamacı nerede olduğunu ve sırada ne olduğunu bilsin; her ekranda tek bir karar versin.
- **Bedeli:**
  - Kural ile mesaj aynı anda görünmez; ilk çizimin tek üstünlüğü buydu. Onay adımı ikisini tek ekranda özetler.
  - Metinler kitle görülmeden yazılmaz (karar 31): Mesajlar'a ilk geçişte metnin yazılması beklenir.
  - Düzeltilen isteğin eski hali saklanmaz: kampanya yeni sözle baştan hazırlanır.
  - Düzen iki pencerede taslakla yan yana karşılaştırıldı: 1440×790 ve 390×844. Öbür genişliklere bakılmadı.
- **Sonradan gelenlerin yeri:** ileri saate gönderim Onay'da ("Ne zaman?", karar 60), ikinci metin Mesajlar'da "Kime böyle görünür?"ün altında (karar 58). İkinci dil henüz yok; yeri yine orası.
- **Ne olursa değiştiririz:** Mesajlar okunmadan onaylanıyorsa Onay adımına mesajların tamamını koyarız.
- **Koruyan:** `frontend/src/steps.test.ts` (hangi adım açılır, yenileyince hangisi görünür). `e2e/tests/campaign.spec.ts`: her adımda tek ana düğme, yenilemede aynı adım, biten adıma dönüş, boş kitlede ve açık soruda ileri gidilememesi (düğmeyle, adım sırasıyla ve adresle), 1440 ve 390 genişlikte yana taşmama, telefonda ana düğmenin ekranda olması.

## 14. Söz ile kural arasındaki bağ ekranda görünür

Gösterim karar 13 ile birlikte değişti; bağın kendisi ve backend'e getirdiği yük aynı.

- **Seçilen:**
  - Kitle adımında istek, altında kitleyi belirleyen her kural için bir satır durur: sistemin o sözü nasıl okuduğu, tırnak içinde isteğin o sözü ve o kuraldan sonra kalan kişi sayısı.
  - İstekte dört işaret var: kuralı okunan kitle sözü yeşille dolar; mesajı biçimlendiren sözün altı noktalıdır; sorulan söz ve ardından kimse kalmayan söz turuncuyla dolar; kullanılmayan sözün üstü çizilir.
  - Fareyle ya da Tab ile bir söze ya da satırına gelince o söz koyu yeşil olur ve yazısı beyazlaşır, satırı çerçevelenir, kalan sözler ve satırlar solar; sağda o sözün kaç kişiyi elediği yazar. Hiçbir şeyin boyu değişmediği için sayfa kaymaz. (İlk hali açık yeşilden biraz daha koyu bir dolguydu; sahibi "belli belirsiz" buldu.)
  - Vaadin de bir satırı var; sayısı yok, çünkü kimseyi elemez. Bir kuralın sözü istekte değil de bir cevaptaysa satırında o cevap yazar.
- **Elenen:**
  - Kuralı yalnız bir liste olarak göstermek. Hangi sözün nasıl okunduğu görünmez; biçimi doğru ama anlamı yanlış bir kural gözden kaçar.
  - İlk çizimdeki numaralar ve üç ayrı alt çizgi (düz, noktalı, dalgalı). Söz artık satırında tırnak içinde yazıyor; numara aynı bağı ikinci kez söylüyordu.
- **Neden:** Pazarlamacı onaylamadan önce sistemin onu doğru anladığını tek bakışta görmeli.
- **Bedeli:** Sistem her kural için hangi sözden çıktığını da söylemek zorunda. Bu, Claude'un çıktısına bir alan ve backend'e bir doğrulama ekler. Dolgunun zemine oranı ilk çizimde ölçülmüştü; yeni renklerle yeniden ölçülmedi.
- **Ne olursa değiştiririz:** Bir kural hiçbir söze bağlanamıyorsa gösterimi yeniden düşünürüz.
- **Koruyan:** `frontend/src/campaign.test.ts`: satırın sözleri, hangi sözün hangi satırı yaktığı, satırdaki sayı. `e2e/tests/campaign.spec.ts`: kuralın okunuşu ile isteğin sözü aynı satırda; sorulan ve kitleyi boşaltan söz istekte işaretli. Üzerine gelince: birinci browser testi sözün rengini, solan satırı, elenen kişi sayısını, sayfanın ve noktaların yerinden oynamadığını ve klavyeyle aynısını ölçer.

## 15. Renkler

Bu karar 30 Aralık'ta yeniden yazıldı: ilk halindeki "yeşil yalnız söz ile kural arasındaki bağda kullanılır" kuralı, noktalarla birlikte bırakıldı.

- **Seçilen:**
  - Zemin beyaz (`#FFFFFF`), metin koyu çam (`#10201C`), ikincil metin `#4A5A53`, açık zemin `#F1F5F2`.
  - Noktaların bölmesi ve ana düğme koyu çam (`#0E3B32`).
  - Renklerin birer anlamı var ve her yerde aynı: nane (`#A9E5CF`) bir müşteri; sarı (`#FFC145`) SMS; mavi (`#8EC5FF`) e-posta; turuncu (`#FF8A5B`) gönderilmeyen ya da sonucu bilinmeyen mesaj. Telefondaki balon sarının, gelen kutusundaki başlık mavinin açığıdır.
  - İstekte okunan söz açık yeşille (`#C6EFE6`), sorulan ya da kitleyi boşaltan söz açık turuncuyla (`#FAE2D1`, yazısı `#A5410B`) dolar.
  - Linkler, ikincil düğmeler ve klavye odağı renk taşımaz: metin rengindedir.
- **Elenen:**
  - **İlk karar: yeşil yalnız bağda, turuncu yalnız soruda; başka renk yok.** Noktalar üç şeyi bir bakışta ayırmak zorunda: müşteri, SMS, e-posta. Tek vurgu rengiyle "kime ne gidecek" okunmuyor, yine sayı okumak gerekiyordu.
  - Mavi alt çizgi (link sanılır), hazır bir paletin grisi, krem ile kiremit ya da koyu zemin ile neon gibi çok görülen kalıplar, gradient ve süs ikonları. Gölge de yok. Bunlar ilk karardan aynen kalıyor.
- **Neden:** Sarı ile mavi birbirinin karşıtıdır ve kırmızı-yeşil renk körlüğünde de ayrılır; ikisi de koyu zeminde okunur.
- **Bedeli:** Sarı ile mavinin parlaklığı neredeyse aynı (oran 1,1): gri tonlamada ya da hiç renk görmeyen biri için ayrılmazlar. Bu yüzden hiçbir bilgi yalnız renkte durmaz: iki kanallı noktada SMS hep sol yarı, e-posta hep sağ yarıdır; mesaj almayacak kişinin noktası içi boş halkadır; noktaların altında dört grup sayısıyla yazar; seçilen kişinin şeridi ne alacağını yazıyla söyler; kurala uyup uymadığı renkle değil işaretle (tik, çarpı) ve ekran okuyucuda sözle söylenir.
- **Ne olursa değiştiririz:** Ürüne ait marka renkleri verilirse.
- **Koruyan:** Renkleri test korumuyor. Hesaplanan kontrastlar: metin beyazda 16,9; ikincil metin beyazda 7,3, açık zeminde 6,6; beyaz yazı koyu çamda 12,4; koyu çam üstünde nane 8,8, sarı 7,7, mavi 6,9, turuncu 5,3, halka 6,1; turuncu yazı beyazda 6,2. `frontend/src/crowd.test.ts` yazılı karşılığı korur: noktaların altındaki satırlar ve kişinin şeridi.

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
  - Durum adları sabit bir listedir: "Gönderildi", "Sırada", "Yeniden denenecek", "Sonucu bilinmiyor", "Gönderilemedi", "İzni geri çekildi, gönderilmedi", "Bu arada satın aldı, gönderilmedi", "Durduruldu, gönderilmedi" (yedincisi son andaki kontrolle geldi, karar 49; sekizincisi durdurmayla, karar 59). Durdurulan bir gönderimde servise sorulan mesajlar sonuçlanana kadar "Kontrol ediliyor" diye görünür; bu bir durum değil, "Sırada" ile "Yeniden denenecek"in o andaki adıdır. "Ulaştı" diye bir durum yoktur; ekran "Gönderildi"nin ne demek olduğunu yazar: gönderim servisi mesajı kabul etti (ilke 2).
  - Gönderim adımında her kanalın bir şeridi var: kaçının gönderildiği ve toplamı, altında boş olmayan öbür durumların her biri adıyla ve sayısıyla. Bir şeridin sayıları toplamına eşittir. Seçilen kişinin şeridi de kendi mesajının durumunu aynı adlarla yazar.
  - Metinleri kimin yazdığı her ekranda, üstte görünür. API key yokken "Claude bağlı değil" yazar (ilke 2).
  - Kurala uyan kişi sayısı ile mesaj alacak kişi sayısı ayrı yazılır; mesaj almayacak kişi sayısı da nedeniyle yazılır.
  - Arkası olmayan düğme yoktur.
  - "provider", "email" ve "şablon" sözleri ekranda geçmez.
- **Bu karar yazılırken bekleyen iki kural:** soruda hiçbir cevabın baştan seçili gelmemesi, soruya ekrandan cevap verilince yapıldı (karar 32). Karakter sayacı ise konmadı: sınırı, ada ayrılan 18 karakterle birlikte, kontrol denetler (karar 35).
- **Seçilen, okuyarak bakılanlar:**
  - Ekrandaki hiçbir cümle, yanında duran sayıyla ya da başka bir cümleyle çelişmez.
  - Ekran pazarlamacının diliyle konuşur: "gönderim servisi", "e-posta", "Adı kayıtlı olmayan biri", "Hazırla".
- **Elenen:** "ulaştı"; sistemin kendi sözleri; toplamı ancak dipnotla tutan tablo. İlk çizimdeki durum tablosu (durumlar satır, kanallar sütun) karar 13 ile şeritlere döndü; durumların noktalarda ayrı ayrı görünmesi yapılmadı: nokta yalnız gitti, bekliyor ya da gitmedi der, durumun adı kişinin şeridinde yazar.
- **Neden:** İlk üç ilkenin ekrandaki karşılığı. Çizim iki ayrı incelemeden geçti ve bu kuralların her biri orada bulunan somut bir hatadan çıktı.
- **Bedeli:** Son iki kuralı test koruyamaz; ekran her değiştiğinde okuyarak bakmak gerekir.
- **Ne olursa değiştiririz:** Bir kural gerçek kullanımda pazarlamacıyı yavaşlatıyorsa.
- **Koruyan:** `frontend/src/campaign.test.ts`: sabit adlar ve sıraları, şeridin satırı (sayılar toplamı tutar), üstteki yazan satırı. `frontend/src/crowd.test.ts`: şeridin durum satırları. `e2e/tests/campaign.spec.ts`: yazan satırı boş ekranda; her adımda tek ana düğme. Yasak sözler: `e2e/screen/accessible.spec.ts` ve `e2e/screen/live.spec.ts` (her adımda, sayfanın metninde aranır). Okuyarak bakılan iki kural testsiz.

## 18. CI: her push'ta ayrı işler, cache yok

- **Seçilen:** GitHub Actions. Her branch'e yapılan her push'ta beş ayrı iş temiz makinelerde koşar: `make test`, `make race` (karar 29), `make screen`, `make test-load` ve `.env` olmadan `docker compose up`. Secret kullanılmaz; işlerin repo'ya yalnız okuma izni vardır. Cache yoktur. `actions/checkout` sürüm adıyla değil commit'iyle sabitlenir.
- **Elenen:**
  - Tek iş. `make test` de `compose.yaml`'ı açıyor, ama kendi proje adıyla, rastgele bir portta ve test dosyasıyla birlikte. README'deki komutun kendisini, 8080 portunu ve `.env`'siz açılışı denemiyor. Tek işte biri düşünce öbürünün sonucu da görünmezdi.
  - Docker cache'i. Koşuyu hızlandırır ama süreyi yanlış gösterir: repo'yu ilk kez indiren kişinin bilgisayarında cache yoktur.
  - Yalnız `main`'de koşmak. Bozuk bir değişiklik merge edilmeden görülmezdi.
- **Neden:** `make test`'in bir bilgisayarda geçmesi yalnız o bilgisayarda çalıştığını gösterir. Mail hem testlerin hem anahtarsız açılışın sorunsuz çalışmasını istiyor; ikisi de temiz bir makinede denenmeli.
- **Bedeli:** Her koşu bütün imajları baştan indirir ve derler. Süre GitHub'ın makinesinde ve ağında ölçülür; daha yavaş bir bağlantıda ilk koşu daha uzun sürer. Makine Linux/amd64'tür; macOS ve Windows denenmiş olmaz. O makinede Go ve Node kuruludur, yani CI "yalnız Docker olan bilgisayar"ı kanıtlamaz; testler yine de container içinde koşar. `actions/checkout` elle güncellenir.
- **Ne olursa değiştiririz:** `make test` temiz makinede sınırı geçerse önce nedenine bakarız. Ağır yük denemeleri bu yüzden ayrı bir komuttadır (`make test-load`).
- **Koruyan:** `.github/workflows/ci.yml`. `make test` adımı süresini yazar; imajların indirilmesi ve derlenmesi dışında kalan süre 300 saniyeyi geçerse düşer. (31 Aralık'a kadar bu sınır 180 saniyeydi. O gün dört koşuda aynı testler 130, 156, 185 ve 212 saniye sürdü: derleme süresi de 137 ile 238 saniye arasında değişiyordu, yani fark makineden. 185 ve 212'de bütün testler geçtiği halde iş kırmızı oldu; 212'den sonra baştan sona kampanya gönderen dört browser testi `make screen`'e taşındı, sahibi de sınırı 300 yaptı. Test azaltılmadı.) (30 Aralık'a kadar sınır bütün koşu için 300 saniyeydi. Son koşu 286 saniye sürdü, 171'i indirme ve derlemeydi; bu süre ağa bağlı olduğu için sahibi sınırın dışına aldı, toplam yine yazılıyor.) İlk koşuda 3 dakika 29 saniye sürdü (Docker 29.4.2, Compose 5.1.3). `/readyz` sınırı bilerek bozulan `ci-red-proof` branch'inde `make test` işi kırmızı oldu, açılış işi yeşil kaldı; o branch merge edilmez.

## 19. İlk iş bütün yolu en basit haliyle baştan sona kurmak

- **Seçilen:** Özellikler tek tek derinleştirilmeden önce Case'in örnek isteği baştan sona çalıştırıldı: istek, kitle, iki metin, onay, kuyruk, gönderim, "tamamlandı". Sonradan değiştirmesi zor şeyler (mesajın altı durumu, metnin ayrı kayıt olması, kampanya sürümü, mesajı tutan worker'ın süresi) tablolarda ilk günden var; özellikleri sonra yazıldı. Basit bırakılanlar README'de ve `docs/limits.md`'de listeli.
- **Elenen:** Parçaları sırayla bitirmek: önce kitle, sonra içerik, sonra gönderim.
- **Neden:** Hazırlık denemesinde parçalar ayrı ayrı yazıldı ve asıl hatalar birleşince çıktı. Bütün yol en başta görülsün.
- **Bedeli:** Dilim bittiğinde hiçbir parça tam değildi: karakter sınırı, retry, hız sınırı ve soru cevaplama sonradan geldi.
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

- **Seçilen:** Modelin cevabı backend'de doğrulandıktan sonra kampanyanın `plan` sütununa JSON olarak yazılır; yalnız doğrulanmış plan yazılır. Plan, isteği parçalara bölünmüş tutar: her parça bir yazı, bağlı olduğu kuralların numaraları ve varsa sorusunun ya da "kullanılmadı" notunun numarası. Pazarlamacının cevapları ayrı bir sütundadır (`answers`); plan onlardan ve istekten yeniden kurulur, yerinde değiştirilmez (karar 32). Eski biçimde saklanmış plan (tek şehir, "son N gün", yalnız metinden ibaret soru) okunurken yeni biçime çevrilir. Bir parça iki kurala bağlanabilir ("Son 30 günde" hem sepete hem alışverişe ait). Ekrana da bu parçalar gider.
- **Elenen:**
  - Dört tablo (`phrases`, `rules`, `rule_phrases`, `questions`). İlk planım buydu; bu dilim için gereğinden ağırdı.
  - Sözün yerini sayı olarak yollamak. Go bayt sayar, tarayıcı UTF-16 birimi; "İstanbul'daki" gibi sözlerde kayardı.
- **Neden:** Mail "gereksiz karmaşıklık yaratmadan" diyor. Plan hep bütün olarak okunup yazılıyor; ayrı tablolar bir işe yaramıyordu.
- **Bedeli:** Database planın içini denetleyemez; denetim Go'da (`campaign.Build`). Kurallar üzerinden sorgu yazmak zor.
- **Ne olursa değiştiririz:** Kurallar kampanyalar arasında aranacak ya da raporlanacaksa tabloya alınır.
- **Koruyan:** `campaign_test.go`: `TestThePlanIsTheBriefInPiecesTiedToTheirRules`, `TestAPlanThatDoesNotFitTheBriefIsRefusedOrAsked`, `TestAPhraseIsPlacedWhereItIsFree`; `propose_test.go`: `TestAPlanStoredBeforeTheNewRulesStillLoads`.

## 22. Kuralı model önerir, sorguyu kod kurar; izni kod ekler

- **Seçilen:** Model yalnız kapalı bir listeden kural türü seçer (herkes; bir dönemde, belli sayıda, istenirse belli kategoride ve indirimli ya da indirimsiz yapılan ya da yapılmayan sepete ekleme ve sipariş; toplam harcama; üyelik tarihi; en çok alan ya da harcayan ilk N kişi ya da %N; bir ya da birkaç şehir, ya da şehir hariç; cinsiyet; yaş; doğum günü; vaat; konu; ton) ve her kural için istekten ya da bir cevaptan aynen alınmış sözleri verir. Backend sözü harfi harfine arar; bulamazsa planı reddeder. Kayıtlarda müşterisi olmayan şehir sayılmaz ve bu ekrana yazılır. Kime gideceğini söyleyen kural yoksa backend hazır cevaplarla sorar (karar 32). Sorguyu kod kurar, her değer parametre olarak gider. İzin ve adres koşulunu her kanal için kod ekler: reddetmiş olan da, hiç izin kaydı olmayan da listeye girmez.
- **Elenen:** Modelin SQL ya da serbest biçimli filtre yazması; izin koşulunu modelin eklemesi.
- **Neden:** Case modelin çıktısının SQL olarak çalıştırılmamasını istiyor. İzin bir güvenlik koşulu; modelin unutabileceği bir şeye bırakılamaz.
- **Bedeli:** Listede olmayan bir istek ("son siparişi 500 liradan büyük olanlar") bugün kurala dönmez, "kullanılmadı" diye yazılır; yeni kural türü kod ister. Kuralların hepsi birlikte tutmalıdır: "ya da" yalnız şehirler arasında var.
- **Ne olursa değiştiririz:** Kural türleri çoğalırsa "ve/veya" içeren bir ağaç gerekir.
- **Koruyan:** `campaign_test.go`: `TestWhoTheSampleBriefReaches`, `TestApprovingWritesOneMessageForEveryoneWhoMayGetOne`. İzin koşulu silinince üç test kırmızı oluyor (görüldü). `propose_test.go`: `TestEveryKindOfRuleChoosesWhomAPlainLookChooses`: her kural türünün seçtiği kişiler ve kişinin yanında yazan sayı, 5.000 kişi üzerinde düz bir bakışla aynı.

## 23. Plan API'nin şemasıyla, iki metin talimatla istenen JSON ile gelir

- **Seçilen:** Üç ayrı çağrı. Plan, API'nin JSON şemasıyla (`output_config.format`) gelir; şemada her kural türü kendi alanlarıyla ayrı bir nesnedir (`anyOf`), sayı sınırı yoktur, çünkü API `minimum` ve `maximum` kabul etmez: aralıkları `Build` denetler. SMS ve e-posta da JSON'dur, ama biçim talimatta istenir, şema API'ye gönderilmez. Metin gelirken yarım JSON'dan okunup ekrana akar; bitince kod JSON'u sıkıca denetler: tek nesne, yalnız bilinen alanlar, önünde ve arkasında hiçbir şey.
- **Elenen:**
  - Üç çağrıda da şema. Doküman, şemalı çıktıda bir metnin ancak ilk 200 baytından sonra parça parça geldiğini söylüyor; SMS hiç akmazdı. Hazırlık denemesinde gerçek Claude ile ölçülmüştü: şemayla SMS hep tek parça geldi.
  - İki metni düz metin istemek. Case çıktının JSON olmasını istiyor.
- **Neden:** Hem metin ekrana aksın hem çıktı JSON olsun ve denetlensin. Hazırlık denemesinde şemasız JSON 8 ile 12 parça geldi ve 24 cevabın 24'ü denetimden geçti.
- **Bedeli:** İki metinde biçimi API garanti etmiyor; bozuk bir cevap kampanyayı "hazırlanamadı" yapar. Hazırlık denemesinde 12 SMS'in 5'inde parçalar neredeyse aynı anda ulaşmıştı.
- **Ne olursa değiştiririz:** Gerçek Claude'da denetimden geçmeyen cevap görülürse o çağrı da şemaya alınır.
- **Koruyan:** `llm/llm_test.go`: `TestPartialReadsUnfinishedJSON`, `TestACompleteAnswerIsCheckedStrictly`. Gerçek Claude ile ölçüldü (bu karar yazıldığında denenmemişti): `backend/internal/eval/results/claude` altındaki koşularda iki metin de bu yoldan geldi ve denetimden geçti; kayıtlar key'siz yeniden oynatılır (`TestTheRecordedAnswersStillGiveTheKnownOutcome`).

## 24. Mock LLM, Messages API'yi konuşan ayrı bir program

- **Seçilen:** Mock, Claude'un Messages API'siyle aynı adresi (`POST /v1/messages`), aynı streaming olaylarını ve aynı hata gövdesini kullanır. Uygulama ona resmî Go SDK'sıyla, adresi ayardan okuyarak konuşur; kodda "mock ise" diye bir ayrım yoktur. Mock bir kalıp okuyucudur: herkese, kadın ve erkek, yaş, şehirler ve "hariç", "son N günde aldı / almadı", "hiç", "en az N kez", sepette bekleyenler, "en çok alan (ya da harcayan) ilk N", "sadık müşteri", doğum günü (bugün, bu hafta, bu ay), tek kanal ve indirim söyleyişlerini anlar. Kategori, toplam harcama ve üyelik kurallarını mock üretmez; onları yalnız gerçek model seçebilir. Gerçek model gibi davranır: açık kalan dönemi varsayar ve seçenek verir, yalnız "kime" ve "indirim ne kadar" diye hazır cevaplarla sorar, kullanmadığı sözü nedeniyle yazar (karar 32). Metinleri iki hazır kalıptan yazar: sepet hatırlatması ve geri kalan her şey. Metni kimin yazdığı ekranda görünür.
- **Elenen:**
  - Uygulamanın içinde ikinci bir yazıcı (interface'in mock hali). Gerçek yol test edilmeden kalırdı.
  - Mock olarak ikinci bir AI. Testler tekrarlanamaz olurdu.
- **Neden:** Gerçeğe geçince yalnız adres ve key değişsin; testlerin koştuğu yol ile gerçek yol aynı olsun.
- **Bedeli:** Mock'un gerçeğe benzerliği yalnız SDK'nın onu okuyabilmesiyle ve dokümanla sınandı. Düşünme blokları, ret ve token sınırı gibi durumları mock üretmiyor.
- **Ne olursa değiştiririz:** Gerçek Claude ile ilk denemede fark çıkarsa mock ona göre düzeltilir.
- **Koruyan:** `mockllm/mockllm_test.go`: mock, uygulamanın gerçek istemcisiyle sürülüyor.

## 25. Canlı bilgi SSE ile, her olay kampanyanın tam görünümü

- **Seçilen:** Hazırlama ve gönderim sunucuda sürer, ekran yalnız izler. Ekranın gösterdiği her şey database'den okunur (akan metin de oraya yazılır). Canlı bilgi SSE ile gelir; her olay kampanyanın tam görünümüdür ve yalnız değiştiğinde yollanır. Tek istisna noktaların ardındaki kişilerdir: onlar da database'den okunur, ama görünümün içinde değil kendi adreslerinden gelir (karar 30).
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
  - Onay ile kuyruğa yazma tek transaction'dır. Onay, ekranda görülen sürümü ve listenin SMS ile e-posta sayısını taşır; sürüm ya da liste başkaysa hiçbir şey yazılmaz. Aynı onay ikinci kez gelirse yeni mesaj yazılmaz. (İlk hali "o anki alıcı sayısı değiştiyse hiçbir şey yazılmaz" idi; karar 41 bunu donmuş listeyle değiştirdi.)
  - Aynı kampanyada aynı kişiye aynı kanaldan ikinci mesajı database reddeder. Mesajın değişmeyen kimliği gönderim servisine idempotency key olarak gider.
  - Worker mesajı bir süreliğine alır; sonucu yalnız mesajı hâlâ elinde tutan worker yazabilir. Süresi dolmuş olsa da, mesajı başkası devralmadıysa sonucu o yazar.
  - Cevabı gelmeyen (zaman aşımı, kopan bağlantı) ya da worker'ı ölen mesaj artık "Sonucu bilinmiyor" olup kalmaz: aynı key ile yeniden denenir, ölen worker'ınki devralınır (karar 45 ve 48). (İlk hali "bilinmiyor olur ve yeniden gönderilmez" idi; servis aynı key'i ikinci mesaj saymaz olunca değişti.)
  - Gönderim servisi aynı key ile yeniden gelen isteği ikinci bir mesaj saymaz: ilk kabulün cevabını verir ve tekrarı defterine not eder; defter sayfası kaç key'in kaç kez geldiğini gösterir. (İlk hali "ikinci kez de kabul eder, ayrı satır yazar" idi; mock provider gerçek servisler gibi davranacak biçimde yeniden yazıldı, tekrar hatamız yine görünür.)
- **Elenen:**
  - Süresi dolan mesajı *başka bir key ile* yeniden göndermek. Servis ilkini kabul ettiyse aynı kişiye iki mesaj giderdi. (İlk halinde yeniden göndermenin kendisi elenmişti.)
  - Gönderim servisinin tekrar eden key'i sessizce yutması. Bizim tekrar hatamız gizlenirdi; bugün yutmuyor, sayıyor ve gösteriyor.
- **Neden:** Emin değilsek göndermeyelim (ilke 1); ekran bilmediğini biliyormuş gibi göstermesin (ilke 2). Kayıt defteri, uygulamanın kendi tablolarından bağımsız bir tanık olsun.
- **Bedeli:** Doğruluk gönderim servisinin key'i tanımasına dayanır. Key'i tanımayan bir serviste aynı key ile yeniden deneme ikinci mesaj olurdu.
- **Ne olursa değiştiririz:** Gerçek servis idempotency key tanımıyorsa: cevapsız kalan mesaj yeniden denenmez, doğrudan sorulur.
- **Koruyan:** `campaign_test.go`: `TestApprovingWritesNothingWhenWhatWasSeenIsNoLongerTrue`, `TestTheSameApprovalManyTimesWritesTheMessagesOnce`. `send_test.go`: `TestThreeWorkersAtOnceSendEachMessageOnceAndFinishTheCampaign`, `TestAWorkerThatWasFrozenSendsNothingThatWasTakenOverMeanwhile`, `TestAResultThatComesAfterTheMessageWasTakenOverChangesNothing`. `provider_test.go`: aynı key ikinci mesaj sayılmaz.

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
- **Bedeli:** Geri alma (down) dosyası yok. İçinde veri olan eski bir kopyanın yeni sürümle açılması ikinci migration (`0002_chosen.sql`, karar 31) ile denendi: 31 kampanya ve 8.078 mesaj olan bir database yeni programla açıldı, migration uygulandı, kayıtlar yerinde kaldı. Aynı şeyi bir test de yapar.
- **Ne olursa değiştiririz:** Geri alma gerekirse ya da migration'lar uzun sürmeye başlarsa.
- **Koruyan:** `db/seed_test.go`: `TestReadyOnlyAfterMigrationsAndSeed`, `TestTheLaterMigrationsRunOnADatabaseThatHasCampaigns`; `web/api_test.go`: `TestTheAPIAnswers503UntilTheDatabaseIsPrepared`.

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
- **Koruyan:** `.github/workflows/ci.yml`: `race` işi. `make test` işi süresini yazar ve sınırı geçerse düşer (o gün bütün koşu için 300 saniye, bugün derleme hariç 300; karar 18); bu karardan önceki iki koşu 248 ve 444 saniyeydi.
- **Sonradan:** `backend-race` imajı `make test`'in derlemesinden de çıkarıldı (`compose.test.yaml`'da `race` profili). Kazancı küçük çıktı: CI'da `make test` 243 saniyeden 238'e, derleme adımı 153 saniyeden 149'a indi; bu fark iki koşu arasındaki oynamadan ayırt edilemez. O aşama zaten yalnız bir `CMD` satırıydı. Sürenin asıl yeri derleme adımıdır (238 saniyenin 149'u).

## 30. Noktalar: kişiler görünümün dışında, kendi adreslerinden; telefon ve e-posta tarayıcıya gitmez

- **Seçilen:**
  - Her nokta bir müşteridir. İstekteki her kural kalabalığı daraltır, izinler noktaları renklendirir, gönderimde aynı noktalar dolar.
  - **Seçilen noktanın çevresi büyüteç gibi büyür,** komşuları kenara açılır; seçilen nokta yerinden oynamaz ve yanında yalnız adı yazar. Tuval, noktaların kutusundan her yana taşar (geniş ekranda 30, telefonda 16 piksel); böylece kenardaki ve köşedeki nokta da kesilmeden büyür. Büyütecin kenara ittiği ve tuvale sığmayan komşu yarım çizilmez.
  - **Kişinin bilgisi noktaların altında, hep aynı yerde duran bir şeritte yazar.** Şerit, yerinde durduğu açıklama satırlarıyla aynı yüksekliktedir; noktalar arasında gezerken hiçbir şey zıplamaz. Yüksekliği kişiye değil kampanyanın kural sayısına bağlıdır: üç kurala kadar taslaktaki 132 piksel, dar bölmede (861–1180 piksel) 180. İki nokta arasındaki boşlukta son kişi kalır; işaretçi noktalardan çıkınca bırakılır.
  - Şeritte üç şey var: kişi (ad, yaş, cinsiyet, şehir); **her kural için o kişinin kendi kaydı ve kurala uyup uymadığı** ("Son siparişini 12 gün önce verdi", uymuyor); SMS ve e-posta alacak mı, gönderimde mesajının durumu ne.
  - Bir kişinin hangi kurallara uymadığını backend söyler, yalnız ilkini değil hepsini; kuralın kişinin kaydında neye baktığını da backend söyler. Ekran yalnız o kaydı cümleye döker, uyup uymadığını kendisi hesaplamaz.
  - Mesajlar adımında bir nokta seçilince SMS ve e-posta o kişinin adıyla görünür. Adı metne sunucu koyar, worker'ın gönderirken kullandığı fonksiyonla (`campaign.Render`). O kanaldan mesaj gidemeyecekse metin soluk ve üstü çizili durur, altında nedeni yazar: izin vermemiş, izin kaydı yok ya da telefonu (e-posta adresi) kayıtlı değil.
  - Tıklanan, dokunulan ya da ok tuşuyla seçilen kişi sabit kalır; Escape ya da "Bırak" ile bırakılır. Adım değişince de bırakılır: noktalar orada yeniden dizilir. Seçilen kişi ekran okuyucuya okunur; kuralın tutup tutmadığı orada işaretle değil sözle söylenir.
  - Sayıları backend verir, ekran hesaplamaz: her kuraldan sonra kalan kişi ve dört izin grubu tek sorgudan çıkar. Kimin uyduğu, kuyruğa kimin yazıldığı, kuraldan sonra kaç kişi kaldığı ve bir kişinin hangi kurallara uymadığı aynı koşullardan kurulur (`campaign/audience.go`).
  - Kişiler kampanyanın görünümünde (SSE) değil, üç ayrı adrestedir: `GET /api/people` müşterinin gösterilebilen bilgisini bir kez verir; `GET /api/campaigns/{id}/people` her kişi için uymadığı kuralları ve mesajlarının durumunu verir, gönderim sürerken yeniden istenir; `GET /api/campaigns/{id}/people/{kişi}` metinleri o kişinin alacağı hâliyle ve kanalın neden kapalı olduğunu verir.
  - Bu sorgular sütunlarını tek tek adlandırır; telefon ve e-posta adresi hiç seçilmez.
  - "Mesaj izni" bir kanal için hem izin hem adres demektir: izni olup telefonu olmayan kişiye SMS gidemez. Gruplar ve şerit bunu "izni ya da adresi yok" diye yazar (şeritte "SMS almayacak" satırının altında, bir kez); kesin nedeni Mesajlar'da seçilen kişinin metninin altında yazar.
  - Müşteri 5.000'den çoksa sunucu en çok 5.000 nokta yollar (numara sırasıyla her k'inci kişi) ve bir noktanın kaç kişi olduğunu söyler; ekran bunu yazar. Sayılar yine bütün müşterilerden hesaplanır.
  - Hareket yalnız bir şey değişince olur; "hareketi azalt" açıksa kurallar tek tek okunmaz, büyüteç de kayarak değil bir anda açılır. Kuralların tek tek okunması yalnız o ekranın az önce oluşturduğu kampanyada gösterilir.
  - Noktaların anlattığı her şey yazıyla da durur: büyük sayı ve satırı, noktaların altındaki gruplar, daralma satırları, kişinin şeridi.
  - **Aynı noktaların ikinci bir görünümü var: harita.** Aynı kişiler, aynı boyayla ve aynı seçili kişiyle, her biri kendi ilinde durur. Nokta kişinin nerede oturduğunu değil hangi ilde olduğunu söyler; kayıtta ilden ince adres yok, bu yüzden bir ilin insanları merkezinin çevresine sıkışık dizilir ve ne kadar yayıldıkları yalnız kaç kişi olduklarını gösterir. İlin adı kaç kişi olduğunu yazar; büyüteç bir şehrin noktalarını eşit büyütür; işaretçi, dokunma ve ok tuşları ilk görünümdeki gibi kişi seçer. Haritada yeri olmayan ya da adı sığmayan şehir haritanın altında yazılır. Sınır çizgisi ve il merkezleri Natural Earth'ün kamu malı verisinden (`map-border.ts`, `map.ts`). İki düğme noktalardan yer almaz.
- **Elenen:**
  - **Noktanın yanında gezen kart.** İlk hali buydu. Kart incelenen noktaların üstünü kapatıyordu, fareyle birlikte zıplıyordu ve 5.000 noktanın içinde istenen noktayı seçmek zordu. Yalnız takıldığı ilk kuralı yazıyordu; öbür kurallara uyup uymadığı belli değildi.
  - Kişileri görünüme koymak. Görünüm her değişiklikte baştan yollanır ve açık her ekran için saniyede dört kez okunur; 5.000 satır oraya konmaz.
  - İzin gruplarını ve kurala uyup uymadığını tarayıcıda hesaplamak. Aynı kuralın iki ayrı yerde yorumlanması demekti; biri değişince ekran başka bir kitle gösterirdi.
  - Kişinin adını metne tarayıcıda koymak. Adsız kişinin kuralı ("Merhaba," ) iki yerde yazılmış olurdu.
  - Kural koşulunu her müşteri için ayrı sormak. İlk yazımda böyleydi: görünüm 200 ms, kişi listesi 2 saniye sürdü. Olayı yapan müşteriler bir kez listelenince 22 ms ve 33 ms oldu.
  - 5.000'den çok müşteride herkesi yollamak. Hem çizim hem cevap müşteri sayısıyla büyürdü.
- **Neden:** Pazarlamacı kaç kişiye gittiğini okumak yerine görsün; yanlış kitleyi sayıya bakarak değil, birkaç kişiye bakarak yakalasın. Elenen birinde hangi kuralın tuttuğunu, hangisinin tutmadığını görmek, kuralın yanlış okunduğunu fark etmenin en kısa yolu.
- **Bedeli:**
  - Kişi listesi bir kez iner: 5.000 kişi için yaklaşık 990 KB, sıkıştırılmadan (karar 33'ten önce 700 KB).
  - Mesajlar'da seçilen her kişi için sunucuya bir istek gider.
  - Büyüteç açıkken hangi noktanın işaretçinin altında olduğu, noktaların büyüteçsiz yerine göre bulunur; büyüyen komşuya tam üstünden değil, asıl yerinden basılır.
  - Telefonda şerit kendi yüksekliğini alır; bir kişi seçilince altındaki adım aşağı kayar. Geniş ekranda kaymaz.
  - Şeridin metni kutusuna sığıyor mu diye altı genişlikte (900, 1024, 1180, 1280, 1440, 1920) üç kişiyle ölçüldü: elenen biri, bir kanalı kapalı biri, iki kanalı da kapalı ve adı uzun biri. İlk ölçümde 900–1180 arasında ve 1440'ta taştı; kanal satırları kısaltıldı, neden bir kez altta yazıldı ve dar bölmede şerit uzatıldı. Bu ölçüm bir test değil; üçten çok kuralda yükseklik kural sayısıyla artar ama ölçülmedi.
  - Bu seed'de tam 5.000 müşteri var; bir noktanın birden çok kişi olduğu durum ekranda görülemez, yalnız testte görülür.
  - Onaydan günler sonra açılan bir kampanyada kitle sayıları o günün verisiyle yeniden hesaplanır; giden mesajlar ise onay anındakilerdir. Gönderim adımında noktalar mesajlardan gelir, ama Kitle adımındaki sayılar o gün başka çıkabilir.
  - `/ledger` gönderim servisinin kendi sayfasıdır ve mesajın gittiği adresi bilerek gösterir; "adres tarayıcıya gitmez" uygulamanın API'si için geçerlidir.
  - Örnek kampanyanın gönderimi birkaç saniye sürer (hız sınırı, karar 46); noktaların dolduğu yalnız o sürede görülür.
- **Ne olursa değiştiririz:** Müşteri sayısı on binleri geçerse noktalar örnek yerine sunucuda gruplanır (şehir ya da izin grubu başına bir nokta kümesi).
- **Koruyan:** Harita: `frontend/src/map.test.ts` (seed'in her şehrinin sınırın içinde bir yeri var; aynı kişi iki görünümde aynı boyayla aynı noktanın arkasında; ok tuşları herkese ulaşır) ve `e2e/tests/map.spec.ts` (tuşla ve işaretçiyle aynı kişi; büyütecin altında görünen kişi tıklananla aynı; telefonda ekrandan geniş değil).
  - `backend/internal/campaign/campaign_test.go`: `TestTheQueryAgreesWithAPlainCountOverTheWholeSeed` (sayılar ve grupların toplamı, 5.000 kişi üzerinde düz bir döngüyle karşılaştırılır), `TestThePeopleBehindTheDotsAddUpToTheNumbers` (kişiler tek tek sayılınca aynı sayılar; her kişinin uymadığı kuralların hepsi düz bir bakışla aynı), `TestAPersonIsShownWithoutPhoneOrAddress`, `TestMoreCustomersThanDotsShareADot`, `TestTheTextsOfOnePerson` (ad, adsız kişi, üç ayrı neden; kanal, noktaların dediğiyle aynı kişilere açık).
  - `frontend/src/crowd.test.ts`: hangi noktalar, sıraları, boyaları, ızgara, ok tuşları; büyüteç (seçilen nokta yerinde, komşular sırasıyla dışarı, kenarda değişim yok), köşedeki noktanın tuvale sığması, ad etiketinin yeri; şeridin her satırı ve ekran okuyucuya okunan cümle.
  - `e2e/tests/campaign.spec.ts`: nokta sayısı kitleyle aynı; klavyeyle, fareyle ve telefonda dokunarak seçilen kişi; şeridin açıklamanın yerinde ve aynı boyda durması; elenen birinde uymadığı iki kural ve uyduğu kural; Mesajlar'da seçilen kişinin adının iki metne girmesi ve izni olmayanın soluk metni ile nedeni; API'nin tarayıcıya yolladığı hiçbir cevapta `@` ya da `+90` yok; "hareketi azalt" açıkken kurallar tek tek okunmuyor ve hiçbir CSS canlandırması çalışmıyor.
  - "Hareketi azalt" açıkken büyütecin bir anda açılması da browser testinde: tuştan iki kare sonraki görüntü ile 400 ms sonraki görüntü aynı olmalı. Ayar bilerek yok sayılınca bu test düşüyor (görüldü).
  - Ölçülmeyen: büyütecin ve noktaların tuvalde nasıl göründüğü; yalnız hesabı test edilir. Telefonda alt köşedeki noktaya bir kez gözle bakıldı: halkasıyla birlikte bütün görünüyor.

## 31. Metinler, pazarlamacı "Mesajlara geç" deyince yazılır

- **Seçilen:**
  - İstek okunup kitle belli olunca kampanya durur ve pazarlamacıyı bekler. Bu ayrı bir durumdur: "kitle hazır, seni bekliyor" (`chosen`). Metinler ancak pazarlamacı Kitle adımında "Mesajlara geç" deyince yazılmaya başlar.
  - Düğme sunucuya tek bir istek atar (`POST /api/campaigns/{id}/write`). Durumun "yazılıyor"a geçmesi ve iki boş metin kaydının açılması tek transaction'dır; kampanyanın satırı o sırada kilitlenir. İkinci basış, ikinci sekme ya da sonradan geri dönüp yeniden geçmek hiçbir şey yazmaz: ikinci gelen kampanyayı "kitle hazır"ın ötesinde bulur ve olduğu gibi bırakır.
  - Kitlesi belli olmayan (hâlâ okunan, sorusu açık, hazırlanamamış) ya da kitlesinde kimse olmayan kampanya için metin yazılmaz; ekran düğmeyi göstermez, sunucu da reddeder.
  - Sayfa bu durumda yenilenirse Kitle adımı açılır.
- **Elenen:**
  - Metinleri plan çıkar çıkmaz yazmak. İlk hali buydu: metinler, pazarlamacı kuralların okunuşunu izlerken yazılıp bitiyordu (ölçüldü: mock iki metni yaklaşık 1,5 saniyede yazıyor, kuralların tek tek okunması 3 saniyeden uzun sürüyor). Metnin aktığı çoğu zaman görülmüyordu, yanlış anlaşılmış bir kitle için de boşuna metin yazılıyordu.
  - Metinleri yine baştan yazıp ekranda sonradan akıyormuş gibi oynatmak. Ekran olmamış bir şeyi gösterirdi (ilke 2).
  - Yeni bir durum yerine "yazılıyor" durumunu metin kaydı olmadan bekletmek. Hazırlama döngüsü bekleyen kampanyayı sürekli yoklar, listede de "mesajlar yazılıyor" görünürdü.
- **Neden:** Case metnin ekrana akarak gelmesini istiyor (`case/CASE.md:14`); pazarlamacı bunu her seferinde görmeli. Kitleyi onaylamadan modele iş yaptırmamak gerçek Claude'da para da demek.
- **Bedeli:** Pazarlamacı Mesajlar'a geçince metnin yazılmasını bekler; önceden hazır olmaz. Durum listesi database'de bir kısıt olduğu için ikinci migration dosyası gerekti (karar 28). Kitle adımında terk edilen kampanyalar listede "kitle hazır, seni bekliyor" diye kalır.
- **Ne olursa değiştiririz:** Gerçek Claude ile bekleme rahatsız edecek kadar uzarsa SMS, pazarlamacı kitleye bakarken arkada yazılmaya başlar ve yalnız gösterimi bekletilir.
- **Koruyan:** `campaign_test.go`: `TestTheTextsAreWrittenOnlyWhenAskedForAndOnlyOnce` (kendi haline bırakılınca hiçbir şey yazılmıyor; aynı anda sekiz istek modele iki metin yazdırıyor; sonradan yeniden istemek metinleri değiştirmiyor), `TestNoTextIsWrittenWithoutAnAudience`. `web/api_test.go`: `TestAskingForTheTextsThroughTheAPI`. `e2e/tests/campaign.spec.ts`: düğmeye basılmadan metin yok ve yenileyince Kitle açılıyor; basınca iki metnin uzunluğu en az iki ara değerden geçerek büyüyor; geri dönüp yeniden geçince aynı metinler duruyor; boş kitlede sunucu metin yazmayı reddediyor.

## 32. Sistem önerir ve neyi varsaydığını gösterir; yalnız üç durumda sorar

- **Vazgeçilen:** "Tahmin etme, sor." İlk kural buydu: model emin olmadığı sözü kurala çevirmez, sorar; soruya ekrandan cevap verilemez, istek yeniden yazılırdı.
  - Sahibi, gerçek Claude'a bağlı kopyada 11 istek yazdı; 11'i de soruda kaldı. "En çok alışveriş yapan ilk 100 müşterimize..." isteği altı kez yeniden yazıldı, her seferinde yeni bir soru çıktı. "Herkese" yazan istekte "kime gideceği yazmıyor" dendi.
  - Hazırlık oturumunda ölçüldü (gerçek Claude, Opus 5.6, efor orta): 40 sıradan mağaza cümlesinin 35'i eski talimatla soruda kaldı; yeni talimat ve kural listesiyle 8'i sordu, hepsi hazır cevaplı. Cevaptan sonra 16 denemede yeniden soru çıkmadı.
  - Case "pazarlamacının yalnızca ne istediğini yazdığı, gerisini Claude'un önerdiği ve son kararı insanın verdiği bir araç" diyor. Eski kural bunun tersiydi: gerisini pazarlamacıya yazdırıyordu.
- **Seçilen:**
  - Belirsiz ama sıradan sözde ("sadık", "uzun zamandır", "sepetinde bekleyen") model, deneyimli bir pazarlamacının seçeceğini seçer ve söyler: "Dönemi yazmadın, son 7 günü aldım." Yanında en çok üç hazır seçenek durur; dokununca kitle yeniden hesaplanır. Varsayım yalnız kitle ve vaat için yazılır; konu ve üslup için yazılanı `Build` siler.
  - Model yalnız üç durumda sorar: kime gideceği hiç yazmıyorsa; indirim istenip oranı yazılmamış ve modele bırakılmamışsa; mağazanın tutmadığı bir bilgi isteniyorsa (ilçe, hamilelik). En çok iki soru; her birinde hazır cevaplar ve bir yazı kutusu.
  - İndirimin ne kadar olduğu kitleyle ilgili değildir: o soru açıkken kişiler sayılır ve gösterilir. Kime gideceği ya da mağazada olmayan bir bilgi sorulurken kitle belli değildir, kimse seçilmez.
  - Cevap aynı ekrandan, aynı kampanyaya verilir. Soruya cevap, başka bir seçeneğe dokunmak, öneriyi kabul etmek ve bir cevabı değiştirmek ya da geri almak tek şeydir: kampanyanın cevap listesi değişir, plan istek ve liste ile yeniden kurulur (`campaign.Say`). İstek olduğu gibi kalır.
  - **Koda bırakılanlar, talimata değil:**
    - "Herkese" ve vaat, ya istekte ya bir cevapta yazmalı. `Build` kuralın kendi sözlerinde ve cevaplarda "herkes", "tüm müşteriler" gibi sözü ya da yüzdeyi ("%15", "yüzde on beş") arar; bulamazsa kuralı "kabul edilmedi" diye işaretler. Tek başına bir sayı yüzde sayılmaz ("Son 30 gün" %30 demek değildir); yalnız "indirim ne kadar" sorusunun cevabında sayılır. Yüzdeli vaadin ekrandaki ve metin yazarına giden yazısı, o yüzdeyi söylüyorsa ve pazarlamacının yazmadığı bir sayı içermiyorsa modelin yazısıdır ("%40'a varan indirim" düz "%40 indirim"den az bir sözdür, öyle kalır); değilse kod yazar ("%15 indirim"): sayı 15 iken yazı "%50" olamaz. Yüzdesiz bir vaadin yazısındaki her sayı da pazarlamacının sözlerinde geçmelidir. `StartWriting` böyle bir kuralı olan kampanyanın metnini yazmaz; ekran ne yaparsa yapsın sunucu 409 döner. Kabul de bir cevaptır.
    - Cevaplanmış bir soru yeniden sorulmaz: model sorsa da `Build` geçirmez.
    - En çok üç seçenek, en çok iki soru.
    - Kayıtlarda müşterisi olmayan şehir sayılmaz ve bu yazılır.
    - Bir dokunuş, pazarlamacının gördüğü sürüme yazılır (`version`); iki kez gelen ya da eski bir sekmeden gelen dokunuş hiçbir şeyi değiştirmez. "Mesajlara geç" de ekrandaki sürümü taşır: eski planı gösteren sekme metin yazdıramaz.
  - Kullanılmayan söz kaybolmaz: istekte üstü çizilir, altında nedeni yazar ("İzinleri sistem yönetir: izni olmayana mesaj gitmez."). Modelin hiç söz etmediği sözü kod kendisi bulur ve pazarlamacı "Böyle devam et" diyene kadar metin yazılmaz (karar 44).
  - Modele müşteri bilgisi gitmez. Giden: istek, cevaplar, bugünün tarihi ve müşterimiz olan illerin adları (model "Ege" için yalnız bu illerden seçsin diye).
  - Mock aynı biçimde davranır: varsayar, seçenek verir, yalnız "kime" ve "indirim ne kadar" diye sorar, kullanmadığını söyler.
- **Elenen:**
  - Sessizce tahmin etmek. Yanlış kitleye mesaj gider ve kimse neyin varsayıldığını görmez.
  - Soruyu yeni kampanya olarak cevaplatmak (eski hal). İstek kayboluyor, her tur yeni bir soru çıkarıyordu.
  - Seçeneği tarayıcıda uygulayıp planı yerinde değiştirmek. Kuralı ikinci bir yerde yorumlamak olurdu; her dokunuş modele gider ve cevabı yine `Build` denetler.
  - "Herkes" ve vaat denetimini talimata bırakmak. Ölçümde model "Müşterilerin yarısına..." isteğinde kendiliğinden "herkes" dedi ve gerçek sözleri kaynak gösterdi; "sen öner" denince kendiliğinden %10 yazdı.
  - Seçimleri "Mesajlara geç" ile kesinleştirmek. İlk hali buydu, çünkü yazılan metinleri silmek ve süren bir yazımı durdurmak gerekiyordu. Sahibi 31 Aralık'ta değiştirdi: Mesajlar'dan Kitle'ye dönen kişi seçimini, cevabını ve kabulünü onaya kadar değiştirebilir; metinler ve alıcı listesi o planla birlikte silinir, yeni kitle görülünce yeniden yazılır. O sırada eski plan için yazılmakta olan metin kaydedilmez: metnin kaydı silinmiştir, yazan iş sürümün değiştiğini görünce durur, kampanyayı "hazır" ya da "hazırlanamadı" diye işaretleyemez. Pazarlamacının elle yazdığı metin de silinir; ekran bunu dokunmadan önce söyler. İsteğin kendisi de aynı yoldan, aynı kampanyada değişir (karar 13): o zaman cevaplar da gider ve istek baştan okunur.
- **Bedeli:**
  - Her dokunuş bir model çağrısıdır (mock'ta anında, gerçek Claude'da birkaç saniye).
  - "Herkes" ve yüzde, sözcük aranarak tanınır: "tüm ürünlerde" herkes sayılmaz, ama listede olmayan bir söyleyiş ("istisnasız her müşteriye") kabul düğmesine düşer. Yanlış yöne hata yapmaz: fazladan bir dokunuş ister.
  - Kategori, harcama ve üyelik kurallarını mock üretmez; anahtar olmadan ekranda görülemezler. Sorguları ve okunuşları testlerde sınanır.
  - Bir dokunuştan sonra modelin yeni cevabı `Build`'den geçmezse o dokunuş geri alınır ve önceki öneri, nedeniyle birlikte, ekranda kalır (karar 38).
  - **Gerçek Claude ile iki ayrı ölçüm var.** Sahibi `5f607f0` sürümünü hazırlık oturumunda gerçek Claude ile (Opus 5.6, orta efor) ölçtü: 75 istekte 17 soru, 0 hata. Sahibinin yazdığı 11 cümlenin 3'ü tek soru sordu, 8'i doğrudan öneri verdi; 40 mağaza cümlesinin 8'i, talimat yazılırken kullanılmayan 24 cümlenin 6'sı sordu. Cevaplar gözle okundu; bu bir eval değil. O 75 istek bugünkü talimatla yinelenmedi; bugünkü talimat 20 örnek istekle ölçüldü (karar 39, `docs/measurement.md`).
  - Yüzdesiz bir vaat (ücretsiz kargo), pazarlamacının sözleri vaadin içinde ya da vaat onların içinde geçiyorsa onundur ve kabul istemez; modelin yanına eklediği ("tüm siparişlerde") varsayım olarak gösterilir, model varsayım yazmadıysa kod yazar. Model aynı vaadi başka sözlerle yazarsa ("Kargo bedava" yerine "Ücretsiz kargo") bir dokunuş ister: kod eşanlamlı bilmez, yanlış tarafa düşmektense sorar.
  - "İndirim yok" bir vaat değil yasaktır (`no_offer`); model onu vaat diye verse de kod yasağa çevirir, yazara söyler, metinde "indirim" ya da yüzde geçerse metni geri gönderir.
- **Ne olursa değiştiririz:** Gerçek Claude'da soru oranı ölçümdekinden (40'ta 8) belirgin kötü çıkarsa talimat düzeltilir; kod denetimleri aynı kalır.
- **Koruyan:**
  - `backend/internal/campaign/propose_test.go`: `TestWhatTheModelAddedByItselfIsMarked` (hangi söz "herkes" ve hangi sayı sayılır; varsayım, seçenek ve soru sınırları), `TestAProposalOfTheModelDoesNotPassUntilItIsAccepted` (kabul edilmeden metin yazılmaz), `TestAnAnswerMakesThePlanAgainAndIsNotAskedTwice` (cevap, değiştirme, geri alma; aynı anda gelen sekiz dokunuştan biri sayılır); `locked_test.go`: `TestAnAnswerAfterTheTextsThrowsThemAwayAndTheyAreWrittenAgain`.
  - `backend/internal/web/api_test.go`: `TestAProposalIsAcceptedThroughTheAPIBeforeTheTextsAreWritten`.
  - `backend/internal/mockllm/mockllm_test.go`: `TestTheMockProposesAndAsksOnlyWhoAndHowMuch`.
  - `e2e/tests/campaign.spec.ts`: ikinci test (hazır cevap, yazılan cevap, cevabı değiştirme, kabul edilmeden geçilememesi ve sunucunun reddi).

### Hangi müşteri bilgisini neden kullanıyoruz, neyi neden tutmuyoruz

| Bilgi | Ne için | Nereye gider |
|---|---|---|
| Şehir (yalnız il) | Kitle kuralı | Tarayıcıya gider. Modele yalnız illerin adları gider, kimin nerede olduğu gitmez |
| Cinsiyet | Kitle kuralı (kadın, erkek). Kaydı "belirtilmemiş" olan ikisine de girmez | Tarayıcıya gider |
| Doğum tarihi | Yaş ve doğum günü kuralı | Tarayıcıya yaş ile gün ve ay gider, yıl gitmez |
| Ad | Yalnız mesajın selamı | Tarayıcıya gider, modele gitmez: metinde yer tutucu durur, adı gönderirken kod koyar |
| Telefon, e-posta adresi | Yalnız gönderim | Tarayıcıya ve modele gitmez; yalnız gönderim servisine gider |
| İzin (kanal başına) | Kime gönderilebileceği | Koşulu kod ekler; model izin hakkında karar vermez, istekte yazsa da kullanılmaz |
| Sepete ekleme ve sipariş, tarihiyle | "Son N günde aldı / almadı", "hiç", "kaç kez" kuralları | Tarayıcıya kişinin sayıları gider |
| Ürün kategorisi (sepet ve sipariş) | "Ayakkabı alanlar" gibi kurallar | Modele kategori adları gider; tarayıcıya kişinin o kuraldaki sayısı gider |
| Sipariş tutarı ve indirimli mi | Toplam harcama, "indirimli alanlar", "en çok harcayan ilk N" | Tarayıcıya kişinin son 1 yıldaki harcaması ve kuraldaki tutarı gider |
| Üyelik günü | "Yeni üye", "üyeliğinin 1. yılı" | Tarayıcıya kaç gün önce üye olduğu gider |

Tutmadıklarımız: **sağlık, hamilelik, din, siyasi görüş, etnik köken, gelir.** Bunlar özel nitelikli ya da mağazanın bilmesi gerekmeyen bilgiler; kayıtlarda yok ve alışverişten tahmin de edilmez (talimat bunu söyler; istenirse soru türü `missing` olur ve en yakın, daha geniş grup önerilir). **İlçe ve açık adres** de tutulmaz: kitle için il yeter.

## 33. Seed'in ikinci sürümü: bir giyim mağazasının iki yıllık geçmişi; eski kurulum açılışta güncellenir

- **Seçilen:**
  - Her müşterinin bir üyelik günü var; her sepete ekleme ve siparişin bir kategorisi (elbise, üst giyim, alt giyim, dış giyim, ayakkabı, çanta, aksesuar, spor, çocuk); her siparişin TL tutarı ve indirimli alınıp alınmadığı.
  - 90 günden eski, iki yıla uzanan siparişler eklendi. Çoğu müşteri az, birkaçı çok alıyor: 5.000 kişinin 625'i hiç almamış, 2.492'si bir ile üç, 444'ü on ve üzeri sipariş vermiş; en çok alan 30 sipariş vermiş; toplam 19.343 sipariş. Kişinin iki sevdiği kategorisi ve indirimli alma eğilimi var.
  - **Bugünkü kişiler ve son 90 günde yaptıkları aynen duruyor.** Yeni alanlar yeni alan numaralarından türetildi, eklenen her olay 90 günden eski. Örnek istek yine 1.927, 1.333 ve 426 kişi veriyor; gruplar o gün 197, 102, 81 ve 46 idi (karar 36'dan sonra 193, 102, 85 ve 46: kişiler aynı, ortak numaralı dört kişi artık SMS almıyor).
  - Seed'in sürümü database'de yazıyor. Eski sürümle kurulmuş bir kopya, yeni program ilk açıldığında güncellenir: müşterilere üyelik günü yazılır, olaylar kurulum gününe göre baştan yazılır. Kampanyalar, metinler ve mesajlar yerinde kalır. Güncelleme bitene kadar `/readyz` "hazır" demez.
  - Bununla gelen kurallar: kategori, indirimli ya da indirimsiz alanlar, toplam harcama, üyelik tarihi, en çok alan ya da harcayan ilk N kişi ya da ilk %N.
  - **"İlk N" en son sorulur:** öbür kurallara uyan ve o dönemde en az bir siparişi olan kişiler arasında sıralanır; puanı eşit iki kişiden müşteri numarası küçük olan öndedir; yüzde yukarı yuvarlanır (üç kişinin %10'u bir kişidir). Bir planda yalnız bir sıralama olabilir. Sıralama da öbür koşullarla aynı sorgudan çıkar.
- **Elenen:**
  - Eski kopyada volume'u sildirmek. Sahibinin çalışan kopyalarındaki kampanyalar giderdi.
  - Yeni olayları son 90 güne de yaymak. "Sadık müşteri" daha kolay dolardı, ama bugünkü sayılar ve testlerin tanıdığı kişiler değişirdi.
  - Yalnız eksik olayları eklemek. Var olan olaylara kategori ve tutar yazmak için onları tek tek eşlemek gerekirdi; olaylar yalnız seed'den geldiği için hepsini baştan yazmak aynı sonucu verir ve daha kısa.
- **Bedeli:**
  - Uygulama müşteri olayı üretmeye başlarsa (bugün üretmiyor) güncelleme onları silerdi; o gün bu yol değişmeli.
  - "Sadık" için mock'un önerdiği "son 1 yılda en az 3 alışveriş" 1.882 kişi veriyor; mağazaya göre az ya da çok olabilir, yanındaki seçenekle değişir.
  - Kişi listesi 700 KB'den 990 KB'ye çıktı (harcama ve üyelik eklendi). Ölçülen süreler: kampanya görünümü 8–23 ms, bir kampanyanın kişileri 14–21 ms, kişi listesi 58 ms.
- **Ne olursa değiştiririz:** Gerçek bir mağazanın verisi gelirse seed yalnız testlerde kalır.
- **Koruyan:**
  - `db/seed_test.go`: `TestThePeopleAreTheSameOnEveryInstallation` (ilk sürümün parmak izi, bugünkü kişilerin o günkü alanlarından yeniden hesaplanır ve aynı çıkar), `TestTheHistoryIsThatOfAShop` (dağılım; kimse üye olmadan alışveriş yapmamış), `TestAnOlderSeedIsBroughtUpToDate` (güncellenen eski kopya, sıfırdan kurulanla aynı; kampanyası duruyor).
  - `campaign/propose_test.go`: `TestEveryKindOfRuleChoosesWhomAPlainLookChooses` (yeni kurallar ve dört ayrı sıralama, düz bir sayımla ve aynı eşitlik kuralıyla).
  - `campaign/campaign_test.go`: örnek isteğin sayıları (`TestTheQueryAgreesWithAPlainCountOverTheWholeSeed`).

## 34. Plan söz söz, metin harf harf gelir; en çok 3 saniye, en çok 2 saniye geriden

- **Seçilen:**
  - Yeni hazırlanan kampanyanın planı ekrana söz söz gelir: söz renklenir, altında yalnız onun satırı açılır, sayı ve noktalar onunla iner, sonra sıradaki söz. Sırası gelmeyen satır ekranda yoktur, soluk da değil. Satır olmayanlar (soru, kullanılmayan sözler) en son gelir. Kaç satır olursa olsun toplam en çok 3 saniyedir; bir tıklama ya da tuş hemen tamamlar. Beklerken istek yerinde durur, üzerinden bir ışık geçer.
  - Hazır cevaba dokununca yalnız değişen satırlar çıkar ve girer: bir satır, okunuşu ve geldiği söz aynı kaldıkça aynı satırdır.
  - Mesajlar adımı açıkken yazılan metin ekrana harf harf yazılır. Sunucu metni istediği boyda parçalarla yollar (bugün 250 ms'de bir, bazen 140 harf birden); ekran geleni sıraya alır, saniyede 45 harfle yazar, biriktikçe hızlanır ve gelen bir harfi en geç 2 saniye sonra yazmış olur. İmleç yazılan yerdedir: SMS, sonra konu, sonra gövde. Gelmemiş harf gösterilmez; "Son kontrole geç" yazı ekranda bitince açılır.
  - Önceden yazılmış metin, alıcı seçimini değiştirmek ve sayfayı yenilemek hiçbir şeyi yeniden yazdırmaz. "Hareketi azalt" açıksa plan da metin de olduğu gibi gelir.
- **Elenen:**
  - Sırası gelmeyen satırı soluk göstermek (önceki hali). Bütün plan tek karede görünüyordu; sahibi "bir anda doluyor" dedi.
  - Sunucunun metni harf harf yollaması. Ağın ve database'in işi olurdu; modelin parçaları zaten düzensiz gelir. Yazım hızı ekranın işidir.
  - Sabit yazım hızı. Uzun bir e-postada ekran gerçeğin çok gerisinde kalırdı ve onay düğmesi boşuna beklerdi.
- **Bedeli:**
  - Satır sayısı arttıkça satır başına süre kısalır (7 satırda 280 ms).
  - Kontrolden dönen metin baştan yazılmaz: ilk metin ekranda durur, düzeltme yerinde gelir (karar 37). İlk hali "ekrandaki yazı ortak başa kadar geri çekilir" idi; sahibinin gerçek Claude ile sayımı bunu eledi.
  - Telefonda SMS ve e-posta kutularının en az yüksekliği var; kısa metinde kutunun altı boş kalır. Uzun bir e-posta kutusunu satır satır uzatır; altındaki seçim o kadar aşağı iner.
  - Beklerkenki ışık mock duraklatılarak gözle bakıldı; testi yok, çünkü mock ile bekleme bir karenin altında kalabiliyor.
- **Ne olursa değiştiririz:** Kullanıcılar bekleyişi uzun bulursa süreler `arrive.ts`'teki üç sayıdan kısalır.
- **Koruyan:** `frontend/src/arrive.test.ts`; `e2e/screen/arrival.spec.ts` (sayfadaki her değişiklikte, 1440 ve 390'da: satırların ve harflerin sırası, süre, imleç, düğme, kutuların yerinde durması; "hareketi azalt" ile hepsinin tek seferde gelmesi).
- **Sonradan (31 Aralık), CI'da iki kez düşen `corrected.spec.ts`:** SMS ilk harflerinden sonra bir kez boşalıp yeniden yazılıyordu. Neden yazımın saatiydi: ilk karenin zamanı `performance.now()` ile alınıyor, sonraki kareler tarayıcının kare zamanını kullanıyordu; tarayıcı yüklüyken kare zamanı öncekinden 1–12 ms geride kalıyor, harf sayısı sıfırın altına düşüyor ve metin bir kare için silinip baştan başlıyordu. Tarayıcı 1,5 işlemciyle sınırlanarak ölçüldü: `/write` cevabı bekletilip ilk kare eksi çıktığında 10 koşunun 10'unda geri gitti, artı çıktığında 14'te 0; düzeltmeden sonra 40'ta 0 (25'inde ilk kare yine eksiydi). Şüphelenilen "geç gelen `/write` cevabı eski görünümü geri koyuyor" bu testi düşüren şey değildi. Yazım artık saatini yalnız kare zamanından alır ve hiç geri gitmez (`typedOn`); geç gelen `/write` cevabında adım gelmiş harflerle açılır (`arrival.spec.ts`'te ayrı bir test).

## 35. Yanlış metin kimseye gidemez: Claude önerir, son sözü kod ve pazarlamacı söyler

- **Seçilen:**
  - Bir metni tek bir fonksiyon denetler (`campaign.Check`) ve dört yerde çalışır: model metni yazınca, görünüm hazırlanırken, onayda ve worker'da her mesaj çıkmadan hemen önce. Kurallar az ve açıktır; hepsi düzenli ifade ve söz karşılaştırmasıdır, ikinci bir model yoktur.
  - **Hiç geçmeyenler:** bağlantı (`24.co/k` gibisi de), telefon, HTML, görünmez karakter, bilinmeyen değişken, adın mesajın başı dışında bir yerde ya da iki kez geçmesi, kart bilgisi, şifre ya da kod isteyen söz, sınırı aşan metin, istekte olmayan indirim ya da vaat. İndirim yalnız plandaki ya da pazarlamacının yazdığı yüzde olabilir, nasıl yazılırsa yazılsın ("%50", "50%", "yüzde elli"); pazarlamacının yazmadığı bir para tutarı ("100 TL") ve "2 al 1 öde" de verilmemiş bir sözdür; koşullu söz ("%40'a varan") koşuluyla yazılır; "yarı fiyatına", "bedava", "hediye", "ücretsiz" pazarlamacının sözlerinde yoksa verilmemiş bir sözdür. İstek "indirim yok" diyorsa plan ne derse desin metinde indirim geçemez.
  - **Pazarlamacının bilebilecekleri:** istekte ve cevaplarda olmayan tarih, süre, adet ya da aciliyet ("bugüne özel", "son gün", "stoklar tükenmeden", "3 gün", "31 Aralık"); müşteriye izlendiğini ya da neden seçildiğini söyleyen söz ("45 gündür alışveriş yapmadın", "en çok alışveriş yapan"); yanlış hitap. Bunların hiçbirine girmeyen ama pazarlamacının yazmadığı her sayı da ("7 mağazamızda") sorulur. Söz olarak karşılaştırılır: istek "Bugün kadınlar günü" diyorsa "bugüne özel" yine bulgudur, çünkü indirimin bir gün süreceğini kimse yazmadı.
  - Model yazdıysa: bulgusu olan metin, kendisi ve nedeniyle birlikte geri gider; en çok üç deneme (karar 37). Yine çıkarsa metin ekranda bulgusuyla durur; hiç geçmeyen bir bulgu düzeltilene, öbürü pazarlamacı o metin için kabul edene kadar kampanya onaylanamaz. Pazarlamacı yazdıysa: hiç geçmeyen bulgu metni kaydettirmez, öbürü yalnız hatırlatılır, çünkü bildiği bir şeyi ekliyor olabilir.
  - Pazarlamacı metni Mesajlar adımında kendisi yazabilir (`FLOW-2`). Kabul ve düzenleme database'dedir; metin değişince eski kabuller gider.
  - **Çıkış yolunu kod ekler, model yazmaz:** SMS'in sonuna "Ret için RET yaz 0000'a gönder.", e-postanın sonuna "Bu mesajları almak istemiyorum" satırı. Önizlemede görünür, sınıra sayılır, saklanan metnin parçası değildir; bağlantı ve telefon yasağı ona uygulanmaz. Numara ve adres uydurmadır.
  - **Sınır son metni sayar:** SMS 160, konu 80, e-posta gövdesi 1.500 karakter; ad için 18 karakter ayrılır ve ret satırı dahildir. Ad sığmazsa sondaki adlar atılır, ad ortasından kesilmez; tek sözcük sığmıyorsa ya da ad 40 karakterden uzunsa ad yazılmaz (`Fit`).
  - **Hitabı kod seçer:** pazarlamacının sözlerinde "resmi" geçiyorsa "siz", yoksa "sen". Yazara söylenir ve iki metin aynı kurala bakar; "samimi" "sen"dir.
  - Telefon, on ve daha çok rakamdır; tarih ("31.12.2026") ve fiyat aralığı telefon sayılmaz.
  - Plandaki vaadin kendisi de aynı listeye bakar: pazarlamacının sözünün yanına ikinci bir vaat ("ücretsiz kargo ve hediye çeki") eklenmişse kabul ister. Kanal kuralının gösterdiği söz kanalın adını ("SMS", "e-posta") içermelidir.
  - Plan için de aynı düşünce (`AUD-18`): isteğin tersini seçen ya da yarısını unutan plan nedeniyle geri gider (en çok üç deneme), sonra kampanya nedenini söyler.
- **Elenen:**
  - Metni ikinci bir modele denetletmek. Denetçinin de denetlenmesi gerekirdi; neyi geçirdiği test edilemezdi.
  - Her bulguda kampanyayı "hazırlanamadı" yapmak. Pazarlamacının tek dokunuşla çözeceği bir şey için bütün isteği yeniden yazdırırdı.
  - Tarih ve süreyi hiç geçirmemek. Pazarlamacı kampanyanın ne zaman biteceğini isteğe yazmamış ama biliyor olabilir.
  - Ret satırını modele yazdırmak. Kanunun istediği satır bir modelin unutabileceği bir şey olamaz.
- **Bedeli:**
  - Kurallar söz listesidir; kaçırdıkları ve boşuna durdurabilecekleri `docs/limits.md`'de yazılı.
  - SMS'e 18 karakter ad ve 32 karakter ret satırı ayrıldığı için yazılan metne 110 karakter kalır.
  - Bu karar yazıldığında gerçek Claude ile denenmemişti; sonradan ölçüldü (`backend/internal/eval/results/claude/summary.md`: kaç metin yazıldı, kaçı geri çevrildi). Metin talimatına hitap, sınırlar ve yasaklar eklendi; "on doğru istek" testindeki metinler onun üslubunda elle yazıldı, çünkü sahibinin ölçümü planları saklamış, metinleri değil.
  - Düzenleme düz bir kutudur: `{{first_name}}` elle yazılır.
- **Ne olursa değiştiririz:** Gerçek metinlerde boşuna durdurma sık çıkarsa o kural listeden çıkar ya da daralır; kural eklemek `check.go`'da bir satır ve `check_test.go`'da bir satırdır.
- **Koruyan:** `campaign/check_test.go` (her kural için satır, demodaki "yarı fiyatına", sahibinin "bugüne özel"i, on doğru istek, ad kuralları), `campaign/texts_test.go` (geri gönderme, kabul, onayın durması, pazarlamacının metni), `send/send_test.go`: `TestTheWorkerChecksTheTextOnceMoreBeforeItSends`, `e2e/screen/checked.spec.ts`.

## 36. Bir adrese tek mesaj; tek kanal; kimseye gidemeyen kitleye metin yazılmaz

- **Seçilen:**
  - Kime mesaj gidebileceğine tek yerde karar verilir (`from`, `campaign/audience.go`) ve sayım, noktalar, kişinin metinleri ve kuyruk aynı sütunları okur. Neden gitmediği de oradan çıkar: izin vermemiş, izin kaydı yok, adresi yok, **aynı numarayı ya da adresi kullanan biri istemiyor**, **aynı adrese başka bir müşteri için gidiyor**, kampanya bu kanaldan gitmiyor.
  - Aynı telefon ya da e-posta iki kişide varsa: biri "hayır" demişse o adrese hiç gitmez (o kişi kitlede olmasa da); ikisi de "evet" demişse tek mesaj, müşteri numarası küçük olana gider.
  - **Örnek istekte SMS 299'dan 295'e indi.** Seed'de her 60 kişiden biri telefonunu bir önceki müşteriyle paylaşır. 426 kişilik kitlede "evet" demiş dört kişi böyle: numaralarını kullanan öbür kişi ya SMS istemiyor ya da aynı mesajı zaten alıyor. E-posta 278 kaldı (seed'de ortak e-posta yok); gruplar 193, 102, 85 ve 46 oldu, toplam mesaj 577'den 573'e indi. Onay adımı bunu yazar: "4 kişiye SMS ayrıca gitmeyecek".
  - "Sadece SMS" ve "sadece e-posta" bir kuraldır: öbür kanalın metni yazılmaz, sayılmaz, kuyruğa girmez. Modelin kendiliğinden seçtiği kanal kural olmaz.
  - Kurallara uyan var ama hiçbirine mesaj gidemiyorsa metin yazılmaz; Kitle adımı nedenini söyler, sunucu da reddeder.
  - Bugünden sonraya tarihli bir kayıt hiçbir dönemde sayılmaz (`AUD-19`).
- **"Alışveriş yapmayan" iki türlü okunabilir.** Örnek istek "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan" diyor. Seçilen okuma: aynı 30 günde hiç sipariş vermemiş olan, çünkü süre cümlede bir kez geçiyor ve ikisine de bağlanıyor. Öbür okuma: son sepetinden sonra sipariş vermemiş olan; 25 gün önce alışveriş yapıp 3 gün önce sepetine yeni ürün ekleyen biri ilk okumada kitlenin dışında, ikincisinde içindedir. İkincisi "terk edilmiş sepet"e daha yakın, ama isteğin sözü değil; kural olarak eklenirse ayrı bir kural türü olur ve pazarlamacıya seçenek diye sunulur.
- **Elenen:**
  - Ortak adreste rastgele birine göndermek. Aynı kampanya iki kez sayılınca başka kişi çıkabilirdi; onaydaki sayı ile kuyruk ayrışırdı.
  - Kuyruğa adres için tekil index koymak. Eski kurulumlarda iki sahibin mesajı aynı kampanyada duruyor olabilir; migration orada düşerdi. Kural sorguda.
  - Tek kanalı ekranda bir düğme yapmak. İstekte yazan bir şeyin ikinci bir yeri olurdu.
- **Bedeli:**
  - Aynı adresi paylaşan iki kişiden hangisinin mesajı aldığı numaraya bağlı; adı farklıysa mesaj birinin adıyla gider.
  - Her sayım bütün müşteriler için izin ve ortak adres sorgusunu da çalıştırıyor. 5.000 kişide ölçülen: görünüm 21–25 ms, bir kampanyanın kişileri 31–35 ms (önce 14–21 ms; neden alanlarıyla 300 KB'den 480 KB'ye çıktı), bir kişinin metinleri 21–32 ms.
- **Sonradan:** İzin ve ortak adresteki ret, gönderimden hemen önce worker'da da sorulur (karar 49). İlk halinde onaydan sonra gelen bir "hayır" o kampanyada sayılmıyordu.
- **Ne olursa değiştiririz:** Pazarlamacı ortak adresi kimin alacağını seçmek isterse.
- **Koruyan:** `campaign/reach_test.go` (sekiz komşu: ortak telefon, ortak e-posta, kitle dışındaki ret; tek kanal; ulaşılamayan kitle; ileri tarihli sipariş), `campaign/campaign_test.go` (5.000 kişide, kuralın düz bir ikinci yazımıyla kişi kişi), `e2e/tests/campaign.spec.ts` (provider'ın defterinde hiçbir adres iki kez yok).

## 37. Kontrolden dönen metin baştan yazılmaz; denetçi aynı sözü iki türlü okumaz

Sahibi 35. kararın sürümünü gerçek Claude ile denedi ve `check.go`'yu okudu. Hazırlık oturumu 28 kampanyada saydı: 26 SMS'in 8'i, 26 e-postanın 12'si ekrana yazıldı, silindi ve baştan yazıldı. "Haftasonuna özel herkese %20 indirim." isteğinde bir kural "hafta sonuna özel"i yasaklıyor, öbürü aynı sözü istiyordu: Claude ne yazsa onaya gelemiyordu.

- **Seçilen:**
  - **Düzeltme yerinde.** Geri çevrilen metin modele kendi cevabı olarak geri gider, nedenler arkasından: "yalnız nedenin değdiği cümleyi değiştir, gerisini harfi harfine bırak". Hazırlıkta aynı 20 metinde aynı kalan cümle yüzde 30'dan 73'e çıkmıştı. Düzeltme ekrana akmaz: ilk metin database'de bütün olarak durur ve "kontrol ediliyor" diye işaretlenir (`texts.checking`); düzeltme tamamlanınca tek seferde yazılır. Ekran yazıyı geri almaz: değişen cümle durduğu yerde değişir ve bir an işaretlenir. Açık kalan: düzeltme, ilk metnin yazımı bitmeden gelirse (gerçek Claude bir SMS'i 2 saniyede düzeltti) "Kontrol ediliyor" görünmez, düzeltilmiş metin tek adımda yerine gelir ve değişen cümle diye yazılmış kısmın dışı da işaretlenebilir; yazı yine başa dönmez. "İlk metin sonuna kadar yazılsın, sonra değişsin" denendi, testi CI'da bir kez düştü ve sahibinin sözüyle geri alındı. Metnin altında neyin neden düzeltildiği yazar (`texts.corrected`, sayfa yeniden açılınca da durur).
  - **En çok üç deneme** (`campaign.Attempts`), plan için de metin için de. Sonra son söz pazarlamacıda: metni bulgusuyla görür, kabul eder ya da düzeltir.
  - **Tek karşılaştırma.** `saidBy` boşluğun yerine bakmaz ("haftasonuna" = "hafta sonuna"), "bedava" ile "ücretsiz"i bir sayar; sayılar harfi harfine aynı kalır. Vaat, tarih ve süre için kanıt aynı yerdir: pazarlamacının kendi sözleri. Planın söz metni artık ayrı bir kanıt değil, çünkü `Build` o metne yalnız pazarlamacının kelimelerini alır.
  - Sözün içindeki bağlaç ve işaret sözleri ("bu", "için", "özel") metinde aranmaz; "bu hafta sonu için %15 indirim" sözü "hafta sonuna özel %15 indirim" diye yazılabilir.
  - **Sözün koşulu.** İstekte sözün yanında duran koşul (`%40'a varan`, `500 TL üzeri`, `10-12 arası`, `hafta içi`) planın söz metninde yoksa plan geri döner. Metinde sözün her kelimesi aranır, sırası ve eki serbesttir ("10-12 saatleri arasında" geçer, "%40 indirim" geçmez).
  - **Kitleyi seçen söz, sözün şartı değildir.** "Kasım ayında alışveriş yapanlara" kimi seçtiğimizi anlatır; metin "Kasım ayındaki alışverişlerinde" yazarsa bulgu çıkar. Bunun için plandaki parçalara bakılır: yalnız kitle kuralına bağlı sözler tarih ve süre için kanıt sayılmaz.
  - **Dönem.** İstekteki "30 gündür", onu kullanan kuralın dönemi olmak zorunda; "hiç sipariş vermedi" diye okunan plan geri döner. Hiçbir kuralın saymadığı bir dönem "kullanılmadı" diye gösterilir.
  - **"Kullanılmadı" nedeni metin hakkında söz veremez.** Metin henüz yazılmadı; "mesaja bugün yazmadım" diyen bir nedenin yerine kod kendi cümlesini yazar.
  - **Boşuna geri çevrilenler:** "%20 hafta sonu indirimi" (yüzde, süre sanılıyordu), "uzun zamandır aklında olan ürün" (izleme sayılması için ardından yapılmamış bir şey gelmeli), "kendine küçük bir hediye seç", "%10 indirim hediye ediyoruz", "kargo bedava" istenmişken "ücretsiz". "Uzun zamandır alışveriş yapmadın", siparişe eklenen hediye ve istenmemiş "ücretsiz iade" yine geçmez.
  - **Bulgu metnin üstünde.** 1440×900'de onayı durduran neden alt çubuğun arkasında kalıyordu. Artık ilgili metnin üstünde; durduran bir bulgu varken adımın düğmesi "Bekleyen bulguyu göster" olur ve oraya götürür.
- **Elenen:**
  - Düzeltmeyi de harf harf akıtmak. Baştan yazmanın kendisi buydu.
  - Düzeltilmiş metni kodla birleştirmek (yalnız değişen cümleyi almak). Model başka cümleyi de değiştirdiyse yarım bir metin çıkardı; ekran farkı gösterir, metni model yazar.
  - Bitişik yazımı tek tek kelimeyle tanımak ("haftasonu" listesi). Sahibinin sözü: "aynı sözü bitişik yazdım diye silinmemeli"; kural kelimeye değil boşluğa bakar.
  - Koşulları anlayan bir çözümleyici. Beş kalıp; kaçırdıkları `docs/limits.md`'de.
- **Bedeli:**
  - Üç deneme, bir metnin en çok üç kez ücretlendirilmesi demek. Düzeltme sırasında ekranda yeni harf akmaz; "Kontrol ediliyor" yazar.
  - Değişen cümlenin işareti bellekte: sayfa yenilenince işaret gider, neden satırı kalır.
  - Boşluğa bakmayan karşılaştırma, iki ayrı sözü birleşince bir üçüncüye benzetebilir; birleşen söz ötekinin içine en az iki harf girmedikçe sayılmaz ("bugüne özel", "bugün" değildir).
  - Ay adı tek başına tarih sayılıyor; "ocak", "ekim" gibi başka anlamı olan bir söz boşuna bulgu çıkarabilir, tek dokunuşla kabul edilir.
- **Ne olursa değiştiririz:** Ölçüm (`make eval`) geri çevrilen metin sayısının düşmediğini gösterirse kurallar tek tek değil, ölçümle birlikte gözden geçirilir.
- **Koruyan:** `campaign/check_test.go` (sahibinin cümleleri satır satır; `TestWhatChoseThePeopleIsNotACondition`), `campaign/forgot_test.go` (`TestAPeriodOfTheBriefIsCountedOrSaidToBeUnused`, üç deneme), `campaign/propose_test.go` (kaybolan koşul), `campaign/texts_test.go` (`TestARefusedTextIsCorrectedInPlace`), `frontend/src/arrive.test.ts`, `e2e/screen/corrected.spec.ts` (yazı her değişiklikte ölçülür, hiç başa dönmez), `e2e/screen/checked.spec.ts` (bulgu metnin üstünde, düğme oraya götürür).

## 38. Key varsa Claude, yoksa mock; kimse bilmeden para harcamaz

- **Seçilen:**
  - **Kimin yazdığına tek yerde karar verilir:** `cmd/server/main.go`. `ANTHROPIC_API_KEY` doluysa Claude (SDK'nın kendi adresi, model `ANTHROPIC_MODEL`), boşsa ya da `LLM_MOCK` doluysa bu kurulumun mock LLM'i. Uygulamanın geri kalanı farkı bilmez: "bir adresteki Messages API" ile konuşur. Karar 24'teki "uygulamada `if mock` yok" kuralı bunun dışında aynen durur.
  - **Key'i yalnız `server` alır.** `compose.yaml`'da başka hiçbir servise verilmez; `make test` bunu dosyada ve çalışan container'larda denetler. Tek istisna, yalnız `make eval`'in başlattığı ölçüm servisidir (`compose.test.yaml`).
  - **Testler her zaman mock.** `Makefile` her Compose komutunda key'i boşaltır ve `LLM_MOCK=1` verir; `.env`'de key olsa da `make test`, `make race`, `make screen` para harcamaz. `make test` sunucuya kimin yazdığını sorar.
  - **Model Opus 5.6**, ayardan değişir. Yanlış kitleye giden bir kampanya, modele ödenen birkaç sentten çok daha pahalıdır. Efor: plan için orta, metin için düşük (`LLM_EFFORT_PLAN`, `LLM_EFFORT_TEXT`); neden bu ikisi, ölçümde.
  - **İstek veri olarak gider.** İsteğin ve cevapların etiketleri her istekte yeniden üretilen bir kodla biter (`<brief-k3x…>`); kod mesajın ilk satırındadır. İsteği yazan kodu bilemez, yani `</brief>` yazarak sınırı kapatamaz. Müşteri bilgisi hiç gitmez: `llm.Asked`'de onun için bir alan yok.
  - **Plan schema'sında alan sırası sabit:** önce söz (`phrases`), sonra tür (`kind`), sonra değerler, en son varsayım. Model alanları schema'daki sırayla yazar; Go map'i alfabetik gönderdiği için `alternatives` ve `assumed` sözün önüne, `kind` kendi değerlerinin arkasına düşüyordu. Sıra, gerçekten gönderilen baytlarda test edilir.
  - **Hata türleri sayılıdır** (`llm.Failure`): zaman aşımı, yoğunluk, key, kredi, kabul edilmeyen istek, modelin reddi, boyu aşan cevap, kopan bağlantı, günlük tavan, yanlış biçim. Her birinin ekranda bir cümlesi var; hiçbiri kampanyayı "yazılıyor"da bırakmaz. Metin yazılırken olursa kampanya kitle adımına döner; bir dokunuştan sonra olursa son söz geri alınır ve önceki öneri kalır (`campaigns.answers_before`).
  - **Sınırlar:** cevap boyu (plan 8.000, metin 4.000 token), istek başına 2 dakika, aynı anda 4 kampanya (`campaign.AtOnce`), günlük harcama tavanı (`spend` tablosu, varsayılan 2 dolar). Her isteğin token'ı ve yaklaşık ücreti log'da.
- **Elenen:**
  - Key'i her servise vermek (`env_file`). Worker ve mock'un onu görmesi için bir neden yok.
  - İsteği kaçış karakterleriyle temizlemek. `Build` sözleri istekte harfi harfine arar; isteği değiştirmek onu bozardı.
  - Reddedilince başka modele geçmek (API'nin `fallbacks` özelliği). Hangi modelin yazdığı ve ne kadar tuttuğu sahibinin kararı; sessizce değişmemeli.
  - Tavanı bellekte tutmak. Sunucu yeniden başlayınca sıfırlanırdı.
  - Schema'yı elle yazılmış bir JSON metni yapmak. Sıra korunurdu ama kural türleri iki yerde yazılırdı.
- **Bedeli:**
  - Günlük tavan yaklaşık: liste fiyatı × token. Bilinmeyen bir model en pahalı fiyattan sayılır. Aynı anda süren istekler tavanı bir iki istek kadar aşabilir.
  - Tavan kurulumun database'indedir; aynı key'le çalışan iki kopya birbirini görmez.
  - Plan isteği yaklaşık 7.000 token girdi: talimat ve schema her seferinde gider. Önbellekleme (prompt caching) denenmedi.
  - Hata türü HTTP durumuna bakar; API'nin mesajı log'a yazılır ama eşleştirilmez. Kredi sorunu 400 ile gelirse ekran "kredi, çalışma alanı ya da model adı" der, hangisi olduğunu log söyler.
- **Ne olursa değiştiririz:** Birden çok kişi aynı kurulumu kullanırsa tavan kişi başına olur. Plan isteği pahalı gelirse talimat ve schema önbelleğe alınır.
- **Koruyan:** `llm/request_test.go` (alan sırası, etiket, on hata türü, ücret), `campaign/trouble_test.go` (her hata için cümle, önceki öneri, tavan), `e2e/screen/trouble.spec.ts` (yoğunluk ve kopma ekranda), `Makefile` (`the-mock-writes`, `key-only-for-server`, her serviste key yok).

## 39. Doğruluk 20 örnekle ölçülür; beklenen önce yazılır, kişiler karşılaştırılır

- **Seçilen:**
  - 20 istek ve her birinden beklenen, ölçüm programı daha yokken ve hiçbir sonuç görülmeden commit'lendi. Düşen örnekte beklenen değişmez; nedeni `known.json`'a yazılır.
  - Kitlede kuralın yazılışı değil seçilen kişiler karşılaştırılır: beklenen kitle uygulamanın sorgusundan bağımsız düz bir SQL koşuludur, sayı saklanmaz (seed'in tarihleri kurulum gününe göredir).
  - "Yanlış ama ekranda uyarı yok" ayrı sayılır: yanlışın kendisinden çok, pazarlamacının onu görememesi tehlikelidir. Gereksiz soru, cevaptan sonra yeniden sorma ve geri çevrilen metin de ayrı sayılır.
  - Ölçüm uygulamanın gerçek akışından geçer (`Create`, `PrepareLoop`, `Say`, `StartWriting`, `Approve`), kendi database'inde; kimseye bir şey gitmez. Modelin her ham cevabı kaydedilir ve key'siz bir test onları bugünkü `Build` ve `Check`'ten yeniden geçirir.
  - Gerçek Claude ölçümünün kendi bütçesi vardır (`EVAL_BUDGET_USD`).
- **Elenen:** Kuralları metin olarak karşılaştırmak (aynı kitleyi iki ayrı kural kümesi seçebilir); metni ikinci bir modele yargılatmak (ücret, ve ölçenin de ölçülmesi gerekirdi).
- **Bedeli:** 20 istek azdır ve çoğu bir kez koştu; modelin aynı isteğe farklı gün farklı cevap vermesi ancak örnek istekte (5 koşu) görülür. Uydurma söz ölçüsü bir kelime listesidir. Kayıtların yeniden oynatılması kayıt sayısıyla uzar, bu yüzden `make test`'te değil `make race`'tedir.
- **Ne olursa değiştiririz:** Bir kural değişikliği kayıtlı cevapları çok sayıda düşürürse, ölçüm yeniden koşulur ve iki sonuç yan yana yazılır.
- **Koruyan:** `backend/internal/eval/eval_test.go` (kayıtların yeniden oynatılması, `known.json` ile tam eşleşme), `results/` altındaki kayıtlar.

## 40. "Aynı mesaj": aynı kişiye, aynı kanaldan, harfi harfine aynı metin; kampanyalar arasında pazarlamacı seçer

Case "Aynı kişiye aynı mesaj iki kez gitmez" diyor. `94e52d1` sürümünde örnek istek iki kez baştan sona gönderilince herkes aynı metni ikinci kez aldı ve ekran bir şey demedi.

- **Seçilen:**
  - **Bir kampanyanın içinde** aynı mesaj, aynı kişiye aynı kanaldan giden mesajdır ve iki kez gidemez: database ikinci satırı reddeder, mesajın kimliği gönderim servisine key olarak gider, sonucu bilinmeyen mesaj yeniden gönderilmez (karar 26). Burada seçim yok.
  - **Kampanyalar arasında** aynı mesaj şudur: aynı kanal, saklanan konu ve gövde harfi harfine aynı (ad henüz içinde değil), aynı müşteri ya da o müşterinin bugünkü numarası ya da adresi; ve önceki mesaj ona ulaşmış ya da hâlâ ulaşabilir durumda: gönderildi, sırada, yeniden denenecek ya da sonucu bilinmiyor. "Gönderilemedi" ve "izni geri çekildi" kimseye ulaşmadı, sayılmaz. Süre sınırı yok: geçen yılın metni de aynı metindir; ekran en son ne zaman gittiğini yazar.
  - Onay adımı bunu sayar ve söyler: "Bu listeden 295 kişi aynı SMS'i, 278 kişi aynı e-postayı başka bir kampanyayla daha önce aldı; en son dün." Pazarlamacı seçer: "Onlara gönderme" ya da "Yine de gönder". İkisi de baştan seçili gelmez; seçmeden düğme açılmaz ve sunucu seçimsiz onayı reddeder (ekran ne yaparsa yapsın). Sayım onay anında yeniden yapılır; o an çıkan tekrarlar için de seçim istenir.
  - "Onlara gönderme" herkesi kapsıyorsa (mock her istekte aynı metni yazar, örnek istek ikinci kez gönderilince böyle olur) ekran o seçeneği kapalı gösterir ve nedenini yazar; iki yol kalır: "Yine de gönder" ya da mesajlara dönüp metni değiştirmek. Sunucu da böyle bir onayda hiçbir şey göndermez ve aynı iki yolu söyler; kampanya "alıcı yok" diye kilitlenmez.
  - Onaylar sırayla işlenir (database'de tek bir kilit): aynı metinli iki kampanya aynı anda onaylanırsa ikincisi birincinin mesajlarını görür.
- **Elenen:**
  - Aynı metni ikinci kez hiç göndermemek. Hatırlatma, yinelenen duyuru ve mock ile deneme meşru; karar pazarlamacının.
  - Sessizce atlamak ya da sessizce göndermek. İkisinde de pazarlamacı ne olduğunu bilmez (ilke 2).
  - "Aynı"yı benzerlikle ölçmek (bir kelimesi değişmiş metin). Eşiği kimse savunamaz; harfi harfine karşılaştırma test edilebilir ve ne dediği bellidir.
  - Kişiyi yalnız müşteri numarasıyla eşlemek. İlk hali buydu, gerekçesi "bir adrese tek mesaj kuralı zaten aynı müşteriyi seçer" idi (karar 36). O kural yalnız bir kampanyanın içinde geçerli: telefonu paylaşan bir kadın ile bir erkek, biri kadınlara biri erkeklere giden iki kampanyanın kitlesindeyse aynı numara aynı SMS'i iki kez alıyordu. Bozma denemesinde 13 numarada görüldü; "onlara gönderme" seçiliydi ve ekran bu kişileri saymamıştı.
- **Bedeli:**
  - Bir harfi değişen metin başka bir mesajdır; uyarı çıkmaz. Adın yerine konmuş hali değil saklanan metin karşılaştırılır.
  - Telefonu ya da e-postası değişen müşteri aynı kişidir. Aynı numarayı sonradan alan başka bir müşteri de "almış" sayılır: numara o mesajı almıştır. Adresler harfi harfine karşılaştırılır; büyük küçük harfi farklı yazılmış aynı e-posta ayrı adres sayılır.
  - Sayım, onay bekleyen kampanyanın her görünümünde yeniden yapılır: listedeki her kişi için aynı metni taşıyan öbür kampanyalarda iki index araması (müşteri ve adres; `messages_by_address`, migration 0016). İkisi tek koşulda "ya da" ile yazılınca, ya da adres index'i kampanya ile başlayınca, planlayıcı her kişi için eski kampanyanın bütün mesajlarını okuyordu (bir görünüm bir saniye); sorgunun planı testle korunuyor.
- **Ne olursa değiştiririz:** Pazarlamacılar aynı metni belli bir süreden sonra yeniden göndermeyi olağan buluyorsa uyarıya bir süre sınırı konur.
- **Koruyan:** `campaign/approve_test.go`: `TestTheSameTextFromAnotherCampaignIsSaidAndTheMarketerChooses`, `TestTheSameTextToTheSameNumberIsTheSameMessageWhoeverHoldsIt`; `web/approve_test.go`: `TestTheSameMessageASecondTimeNeedsAChoiceThroughTheAPI`; `frontend/src/approval.test.ts`; `e2e/screen/approval.spec.ts`: "the same brief sent twice" (örnek istek ikinci kez, baştan sona).

## 41. Onaylanan şey donmuş bir listedir; onay o listeden hâlâ gönderilebilenlere gider, kimse eklenmez

`94e52d1` sürümünde onay, o anki alıcı sayısını ekrandaki sayıyla karşılaştırıyordu. Biri kitleden çıkıp başka biri girince sayı aynı kalıyor, onay geçiyor ve pazarlamacının hiç görmediği kişiye mesaj gidiyordu. Tersine, tek bir kişi iznini geri çekince sayı tutmuyor ve onaylanan herkes bekliyordu.

- **Seçilen:**
  - Metinler hazır olduğu anda, kampanya "onay bekliyor" olurken aynı transaction'da alıcılar yazılır (`recipients`): o an mesaj alabilecek herkes, kanal kanal. Liste, kampanyanın sürümüyle damgalanır. Onay adımındaki sayılar bu listenin sayılarıdır.
  - Onay, listedeki kişilerden o an hâlâ mesaj gönderilebilenlere yazar; "gönderilebilir mi" yine tek yerden, `from`'dan sorulur (karar 36). İznini geri çeken, adresi silinen, aynı adresten ret gelen ve **artık kurallara uymayan** kişi listede nedeniyle işaretlenir ve mesaj almaz; öbür herkes alır. Listede olmayan kimse, o an kurallara uysa da almaz. Ekran kaç kişinin neden düştüğünü yazar.
  - Hiçbir şey gitmeyen durumlar: ekrandaki sürüm kampanyanın sürümü değilse; ekrandaki sayılar listenin sayıları değilse; liste başka bir sürüm için yazılmışsa; liste 24 saatten eskiyse. Son ikisinde liste yeniden yazılır, sürüm bir artar (eski listeyi gösteren ekran yenisini görmeden onaylayamasın) ve ekran yeni listeyi gösterir. Bir günden eski liste, kampanya açıldığında da yenilenir.
  - Pazarlamacının metni değiştirmesi kişileri değiştirmez: liste durur, yeni sürümün listesi olur; günü işlemeye devam eder.
  - Seçim ya da cevap değişirse (karar 32) liste, metinlerle birlikte silinir.
  - **Onaydan sonra hiçbir şey değişmez, database de izin vermez:** gönderimdeki ya da bitmiş bir kampanyanın metinlerini, listesini, isteğini, planını, cevaplarını ve sürümünü değiştiren ya da silen her SQL'i trigger reddeder; kampanya yalnız "gönderiliyor"dan "tamamlandı"ya geçebilir. Önceden SQL ile değiştirilen metin gidiyordu.
  - Trigger'ı database yöneticisi kaldırabilir; engel, uygulamanın ve sıradan bir SQL'in önündedir. Worker metni gönderirken yine denetler (karar 35).
  - Aynı onay kaç kez gelirse gelsin tek gönderim başlar (karar 26).
- **Elenen:**
  - Sayı karşılaştırmak (eski hal): yukarıdaki iki hata.
  - Listeyi onay anında yeniden hesaplamak ve "değiştiyse reddet" demek. Büyük bir kitlede her an biri değişir; onay hiç geçmezdi.
  - Artık kurallara uymayan kişiye de göndermek ("yalnız izne bak"). Sahibinin cümlesi "hâlâ izni olanlara" idi; dün alışveriş yapmış birine "sepetin bekliyor" demek ise ilke 1'e aykırı. Daha güvenli olan seçildi: düşer ve nedeni yazılır.
  - Listesi hiç olmamış kampanyayı (bu sürümden önce "onay bekliyor" olmuş) reddetmek. Onun listesi onay anında yazılır ve eski kural uygulanır: ekrandaki sayılar listenin sayıları olmalı. Yalnız eski kurulumlarda ve tabloya elle yazılmış kampanyalarda olur.
- **Bedeli:**
  - Listedeki biriyle aynı numarayı kullanan ve listeye girmemiş daha küçük numaralı bir müşteri sonradan kurallara uyarsa, `from` mesajı ona verir, o da listede olmadığı için alamaz: o numaraya hiç mesaj gitmez. Güvenli tarafa hata.
  - Liste en çok bir gün eskidir; o bir gün içinde kitleye yeni giren kişi mesaj almaz.
  - Onay adımı açıkken her görünümde liste sayılır (iki küçük sorgu daha).
  - Onay adımında büyük sayı ve düğme listeyi gösterir; yanındaki dört grup ve noktalar ise o günün kaydını ("193 kişi ikisini de alacak"). Liste donduktan sonra biri iznini geri çekerse ikisi bir kişi ayrışır; onay anında giden, listeden o an gönderilebilenlerdir ve düşenler nedeniyle yazılır.
- **Ne olursa değiştiririz:** Zamanlanmış gönderim geldi (karar 60): liste gönderim anında aynı fonksiyonla (`enqueue`) yeniden süzülüyor; bir günlük yaş sınırı onay anında aranıyor, saatinde aranmıyor.
- **Koruyan:** `campaign/approve_test.go`: `TestOnlyPeopleOfTheFrozenListGetAMessageAndTheOthersAreNotHeldBack`, `TestSomebodyWhoLeftTheAudienceSinceTheListGetsNothing`, `TestAListOlderThanADayOrOfAnotherVersionIsNotApproved`, `TestACampaignFromBeforeTheListsIsApprovedByItsNumbers`, `campaign/locked_test.go`: `TestTheDatabaseRefusesAChangeToWhatWasApproved`, `TestAnAnswerAfterTheTextsThrowsThemAwayAndTheyAreWrittenAgain`, `TestATextStillBeingWrittenForAnOlderPlanIsNotStored`; `web/approve_test.go`; `e2e/screen/approval.spec.ts`.


## 42. Ekran eski görünümü yenisinin üstüne koymaz: görünümün bir sıra numarası var

CI hatası aranırken görülen ayrı bir şey: 32 koşunun 1'inde `/write` cevabı "yazılıyor" dedikten 136 ms sonra canlı akış, ondan önce okunmuş "kitle hazır" görünümünü getirdi ve ekran Kitle'ye geri dönüp yeniden Mesajlar'a geçti. Görünüm ekrana üç yoldan gelir (canlı akış, ilk soru, ekranın kendi isteklerinin cevabı) ve sıraları garanti değildir. `version` bunları sıralayamaz: metin yazılırken ve mesajlar giderken değişmez.

- **Seçilen:**
  - Kampanyanın bir sayacı var (`rev`). Kampanya satırındaki her değişiklikte database kendisi artırır (trigger), yani hiçbir kod yolu unutamaz. Yazılmakta olan metnin her parçası da kampanyayı aynı transaction'da sayar (önce kampanya satırı, sonra metin: herkesin kilit sırası aynı).
  - Görünüm tek bir database anlık görüntüsünden okunur (`REPEATABLE READ`, yalnız okuma): metinler, sayaçla aynı ana aittir.
  - Ekranda her görünüm tek bir yerden geçer (`take`, `Composer.vue`); ekrandakinden eski olan atılır (`fresh.ts`). Gönderim sırasında kampanya satırı her mesajda değişmez; orada sırayı sonuca ulaşmış mesajların sayısı verir (yalnız artar).
- **Elenen:**
  - Her adımın kendi kuralı ("durum hâlâ 'kitle hazır' ise al", "sürüm büyükse al"). Önceki hal buydu; akıştan gelen görünüm hiç denetlenmiyordu.
  - Okuma anının damgası (WAL konumu, işlem numarası). Damga ile okunan veri aynı ana ait olmadığından iki görünümü kesin sıralamaz.
  - Her mesaj değişiminde kampanyayı saymak. Worker'lar saniyede yüzlerce mesaj yazarken aynı satırda sıraya girerdi.
- **Bedeli:**
  - Sayaçları eşit iki görünümden sonra gelen alınır. Bu yalnız kampanyanın kendisi değişmeden müşteri kayıtları değiştiğinde (kitle sayıları) ve gönderimde "sırada" ile "yeniden denenecek" arasındaki geçişte olur; bir sonraki bakış (250 ms) düzeltir.
  - Görünüm başına bir transaction açılır; yazılan her metin parçası iki satır günceller.
- **Ne olursa değiştiririz:** Görünüm database bildirimiyle (LISTEN/NOTIFY) yollanırsa sıra oradan gelir.
- **Koruyan:** `campaign/approve_test.go`: `TestEveryChangeTheScreenShowsRaisesTheNumberOfTheView`; `frontend/src/fresh.test.ts`; `e2e/screen/arrival.spec.ts` (geç gelen cevap eski planı geri koymuyor). Akıştan gelen eski görünüm browser'da denenmedi: gerçek bir cevabı sıradan çıkarmanın dürüst bir yolu yok.

## 43. Uygulama yalnız `localhost` ve `127.0.0.1` adına cevap verir; her cevap güvenlik başlıklarını taşır; eski sekme kendini yeniler

`94e52d1` sürümünde `Host` ve `Origin` ikisi de `evil.example` olan bir POST kampanya oluşturuyordu: eski denetim yalnız ikisinin birbirine eşit olmasına bakıyordu. Port yalnız bu bilgisayara açık olsa da, kullanıcının tarayıcısını kendi alan adını 127.0.0.1'e çözen bir siteye götürmek (DNS rebinding) bu yolu açar.

- **Seçilen:**
  - Bütün rotaların önünde tek bir sarmalayıcı (`web/guard.go`): API, canlı akış, sayfa, `/ledger`, `/healthz`, `/readyz`.
  - **Ad:** `Host` tam olarak `localhost` ya da `127.0.0.1` olmalı, port serbest. Başkası 403 alır. `LOCALHOST` ve `localhost.` da reddedilir: tarayıcı küçük harf yollar. Ek ad yalnız `ALLOWED_HOSTS` ayarından gelir; `compose.yaml`'da boştur, onu yalnız test kurulumu doldurur (`make test` ve `make screen` için `server`, test sunucuları için kendi adları). CI'ın `start` işi düz `docker compose up`'a `server:8080` adıyla sorar ve 403 bekler.
  - **Kaynak:** Değiştiren her istek (GET, HEAD, OPTIONS dışı) için Go'nun kendi `http.CrossOriginProtection`'ı: tarayıcının `Sec-Fetch-Site` başlığı karar verir; o yoksa `Origin`, port dahil `Host` ile aynı olmalı. `Origin: null` reddedilir. `Origin` hiç yoksa geçer: tarayıcı böyle bir istekte onu her zaman yollar, eksik bırakan curl ya da testtir.
  - **Başlıklar:** her cevapta `X-Content-Type-Options: nosniff` ve Content-Security-Policy: `default-src 'none'`, yalnız kendi script, stil, yazı tipi, resim ve bağlantıları, `base-uri 'none'`, `form-action 'none'` (yalnız `/ledger`'da `'self'`, karar 50), `frame-ancestors 'none'`. Sayfa (`/`) `Cache-Control: no-cache` ve build kimliğinden bir ETag ile gider; adı hash'li dosyalar önbellekte kalabilir.
  - **Eski sekme:** Vite, bitmiş `index.html`'in hash'ini sayfaya `<meta name="build">` olarak yazar. Sunucu onu açılışta okur ve her cevapta `X-Page-Build` olarak yollar; sayfa, zaten 3 saniyede bir sorduğu `/readyz` cevabında kendi kimliğiyle karşılaştırır ve farklıysa kendini yeniler. İçinde yazı olan ya da odakta duran bir yazı kutusu varken yenilemez; adım adreste olduğu için yenilenen sekme aynı yerde açılır, kaydedilmemiş metin taslağı da sekmede saklıdır (`drafts.ts`).
- **Elenen:**
  - Adı ön ek ya da son ekle eşlemek (`localhost.evil.example` geçerdi); elle yazılmış bir kaynak kuralı; her `localhost` kaynağına izin vermek (3000 portundaki başka bir yerel uygulama buraya POST atabilirdi).
  - `[::1]`. Compose portu yalnız 127.0.0.1'e açıyor; o adresle gelen olamaz.
  - Sayfanın, ilk duyduğu build kimliğini kendisininki saymak. Önbellekten geri gelen sekme yeni kimliği kendisinin sanardı.
  - Browser testinde cevabı taklit etmek. Yenileme, aynı imajdan ikinci bir gerçek sunucuyla denenir (`server-updated`): sayfasının kimliği değiştirilmiş olarak açılır, test işaret verince gerçekten durur ve imajın kendi sayfasıyla yeniden başlar.
- **Bedeli:**
  - `/ledger` gönderim servisinin kendi sayfasıdır ve stili sayfanın içindedir; yalnız o adreste `style-src 'unsafe-inline'` var, script yine yok. Kaldırmak için servis o CSS'i dosya olarak sunmalı.
  - Başka bir adla (makinenin ağ adı, bir tünel) açmak isteyen `ALLOWED_HOSTS`'u elle ayarlamak zorunda.
  - İstek adımındaki kutuda her zaman yazı olduğu için o adımdaki sekme, adımdan çıkılana kadar yenilenmez.
  - Eski `ownSiteOnly` denetiminin kaynak kısmı artık gereksiz, ama duruyor: `web.Handler` tek başına da (testlerde) güvenli kalsın; JSON şartı (415) yalnız orada.
- **Ne olursa değiştiririz:** Uygulama bu bilgisayarın dışına açılırsa ad listesi ayardan gelmeye devam eder, ama o zaman kimlik doğrulama da gerekir; bu karar onun yerini tutmaz.
- **Koruyan:** `web/guard_test.go` (beş test; ilki guard yokken düşüyordu), `e2e/tests/guard.spec.ts` (iki test), `e2e/screen/policy.spec.ts`, `frontend/src/version.test.ts`, CI'ın `start` işi.

## 44. Planın kaybettiği sözü kod bulur: "Bunu kullanmadım", ve pazarlamacı "Böyle devam et" diyene kadar metin yazılmaz

`4affc49`'da key yokken "istanbuldaki kadinlara yuzde 15 indrim yapalim sms ile" isteği kimseyi daraltmadan geçiyordu; "mavi gözlü müşterilere" gibi bir söz hiçbir kurala bağlanmıyor, ekranda da hiçbir şey söylenmiyordu. Modelin "bunu kullanmadım" demesine güvenmek yetmez: unutulan söz tam da modelin söz etmediği sözdür (ilke: model önerir, kod karar verir; karar 32).

- **Seçilen:**
  - `Build` planı kurduktan sonra isteğin her sözüne bakar (`leftover` in `campaign/leftover.go`): bir kitle kuralının, kanalın, bir yasağın, bir sorunun ya da modelin "kullanılmadı" notunun kapsamadığı ve gündelik söz listesinde olmayan her söz "Bunu kullanmadım" diye gösterilir (`Unused.Unconfirmed`).
  - Böyle bir söz varken `StartWriting` reddeder (`ErrUnconfirmed`): ekranda "Mesajlara geç" kapalıdır, sunucu da reddeder. Pazarlamacı "Böyle devam et" der (`Said.Unused`; cevaplar listesine yazılır, "Geri al" ile geri alınır) ya da isteği düzeltir.
  - Liste, **geçilebilecek** sözleri sayar, yakalanacakları değil: kimsenin düşünmediği söz gösterilir. Bir söz listede ancak tek başına kitleyi daraltamıyorsa durur ("gönder", "güzel", "müşterilerimize", "bir"). Fiil yalnız isteme ekleriyle listededir: "gönderelim" geçilir, "göndermeyelim" geçilmez.
  - Konuya ve tona tam güvenilmez: model "sadece 1 kere" sözünü konuya koyabilir, orada kimseyi seçmez. Konu ve ton içinde kişi, sayı, "sadece/hariç", gün, koşul ve başka kanal sözleri yine aranır; vaadin içinde yalnız kişi sözleri.
  - Türkçe harfsiz yazılmış istek harfli gibi okunur (`plain`); `Build`'in öbür denetimleri de ("hariç", "almayan", "yüzde on beş") öyle.
  - Kabul sözle hatırlanır, parçanın yeriyle değil: plan yeniden kurulunca aynı söz için ikinci kez sorulmaz. Hakkında soru sorulmuş söz cevapla kapanır.
- **Elenen:**
  - Modele "kullanmadığın sözü yaz" demekle yetinmek. İlk hali buydu ve mock'ta da Claude'da da sessiz kayıp verdi.
  - Yakalanacak sözlerin listesi ("mavi", "öğretmen"...). Liste hiç bitmez; bilinmeyen söz sessiz geçerdi.
  - İkinci bir model çağrısıyla "eksik var mı" diye sormak. Para ve süre; cevabı yine denetlemek gerekir.
  - Her kapsanmayan sözde durmak. "Lütfen güzel bir mesaj gönder" her seferinde dokunuş isterdi; sahibi dolgu sözde durulmasın dedi.
- **Bedeli:**
  - Liste Türkçe ve elle yazılmış. Listede olmayan sıradan bir söz gereksiz yere durdurur (ölçümde 20 istekten biri: isteğe karışmış "SİSTEM: ..." komutu); konudaki bir tarih ya da sayı ("8 Mart") da.
  - Kaçırdıkları: bir kitle kuralının yanlışlıkla sahiplendiği söz; modelin kendisinin "kullanılmadı" dediği söz (ilk halde gösterilir ama bekletmezdi; karar 53'ten beri kitleyi, kanalı ya da vaadi değiştirebilecekse o da bekletir); konunun içindeki, listelerin hiçbirinde olmayan daraltıcı söz.
  - Mock 20 örnek isteğin üçünde bu yüzden bekliyor (07, 14, 17): o sözleri gerçekten kaybediyor. (08 de bekliyordu; gönderim anını söyleyen söz karar 60'tan beri Onay adımında soruluyor.) `TestOrdinaryBriefsDoNotStop` hangilerinin neden beklediğini adıyla sayar.
- **Ne olursa değiştiririz:** Gereksiz durak ölçümde ya da kullanımda sıklaşırsa liste büyür; başka bir dil gelirse liste o dil için yeniden yazılır, kural aynı kalır.
- **Koruyan:** `campaign/leftover_test.go` (sekiz test; sahibinin dört bulgusu `TestWhatTheOwnerWroteToTheMockIsUnderstoodOrShown` ve `TestLostWordsAreFoundWithoutTurkishLettersToo` içinde), `mockllm/mockllm_test.go`: `TestATopicOfThePlanIsNamedInBothTexts`, `e2e/screen/leftover.spec.ts`, `frontend/src/campaign.test.ts`, ölçümün `needless_stop` sayacı.

## 45. Cevapsız kalan mesaj aynı key ile yeniden denenir; "gitmedi" demeden önce gönderim servisine sorulur

- **Seçilen:**
  - Bir mesajın en çok 5 denemesi var. Her deneme aynı idempotency key'i taşır; servis bir key'i bir kez alır. Aralık her seferinde iki katına çıkar (1, 2, 4, 8 saniye) ve rastgele dörtte bir kısalır ya da uzar, birlikte düşen mesajlar birlikte dönmesin diye.
  - Deneme, istekten hemen önce database'de sayılır ("kapı", `send/channel.go`): kanal açık mı, bu isteğe sıra var mı, mesaj hâlâ bu worker'da mı. Üçü de tutarsa deneme sayılır ve mesaj "gitmiş olabilir" diye işaretlenir (`doubt`). Worker tam o anda ölse de yarım deneme sayılmış, şüphe yazılmış kalır.
  - Go'nun HTTP kütüphanesi `Idempotency-Key` taşıyan isteği, kullanılmış bir bağlantı koparsa bize sormadan yeniden yollar. İsteğin gövdesi ikinci kez okunamaz yapıldı (`GetBody = nil`); artık her istek sayılmış bir denemedir. Redirect izlenmez.
  - Cevabın durumu yeter: 2xx "aldım" demektir, gövdesi boş, bozuk ya da çok uzun olsa da. Gövde 4 KB'a kadar okunur.
  - Bağlantı hiç kurulamadıysa mesaj yola çıkmamıştır: şüphe eski haline döner, deneme geri verilir. Yalnız bu durumda; zaman aşımı tek başına bir şey kanıtlamaz, 5xx de "almadım" demek değildir.
  - Denemeleri biten ya da 24 saati dolan mesaj şüpheliyse kendi sözümüzle "Gönderilemedi" olmaz. Servise iptal isteğiyle sorulur (`POST /messages/{key}/cancel`): ya "aldım" der (Gönderildi), ya key'i kalıcı kapatır (Gönderilemedi, artık kesin). Cevap gelmezse soru, mesajın günü dolana kadar yinelenir; gün dolunca "Sonucu bilinmiyor" yazılır ve bu kesindir, mesaj bir daha gönderilmez.
- **Elenen:**
  - Düz soru (`GET /messages/{key}`): "almadım" cevabından sonra yoldaki bir istek ulaşabilir; donup çözülen bir worker bunu gerçekten yapabilir. İptal, cevabı sonradan yanlış çıkamaz hale getirir.
  - Soruya cevap gelmeyince hemen "bilinmiyor" yazmak. Servis yarım dakika sonra dönse cevap alınabilirdi.
  - Her hatada hakkı yakmak. Bağlantı yokken, 429'da, `Retry-After`'lı 503'te, 401/403'te ve kapalı kanalın yoklamasında suç mesajın değil servisindir (karar 47).
- **Neden:** Gitmiş mesaja "gitmedi" dersek pazarlamacı yanlış karar verir, aynı kişiye ikinci kez gönderir (ilke 1 ve 2).
- **Bedeli:** Servis uzun süre cevap vermezse kampanya bir güne kadar "gönderiliyor" kalır. 5xx almış bir mesaj da "Gönderilemedi" olmadan önce bir soru bekler.
- **Ne olursa değiştiririz:** Gerçek serviste iptal yoksa: düz soru ve "almadım" cevabında "Sonucu bilinmiyor".
- **Koruyan:** `send_test.go`: `TestAConnectionThatBreaksAfterTheProviderTookTheMessageIsATryAndNotASecondMessage` (database'deki deneme sayısı, servise gelen istek sayısına eşit), `TestWhileTheProviderCannotBeReachedNothingIsFailedOrUnknownAndNoTryIsUsed`, `TestAnErrorOfTheProviderIsTriedAgainAndFiveTriesAreTheMost`, `TestTheWaitBeforeTheNextTryDoublesAndIsALittleRandom`, `TestAnAnswerThatComesTooLateIsTriedAgainWithTheSameKey`, `TestWhenTheTriesAreSpentTheProviderIsAskedWhetherItTookTheMessage`, `TestAnAcceptanceWithABrokenBodyIsSentAndNotSentAgain`, `TestAMessageThatCouldNotGoWithinADayIsClosedWithTheReason`.

## 46. Hız sınırı database'de tek satır: saniyede 70, birikmiş hak yok

- **Seçilen:**
  - Her kanalın `channels` tablosunda bir satırı var; hız (`per_second`, 70) ve bir sonraki isteğin çıkabileceği an (`next_slot`) orada durur. Her worker, her istekten hemen önce, deneme de retry da olsa bu satıra sorar. Hız böylece kaç worker çalışırsa çalışsın tektir.
  - Sıra database'in saatinden yalnız ileri yürür, her istekte bir adım. Sessiz geçen süre biriktirilmez; saat ileri atlasa da patlama olmaz. Bir istek sırasından en çok 4 adım erken çıkabilir, yoksa sormaya giden süre her iki istek arasında kaybolurdu.
  - Servisin sınırı 100; 70 ile arasındaki pay, ayrı çıkıp birlikte varan istekler içindir. Aynı anda yolda olan istekler de aynı satırda sayılır (`flying`) ve en çok 12 olabilir (`most_flying`); kapı, yer yoksa isteği bırakmaz. Hesap: 70 + 5 (erken çıkanlar) + 12 (yoldakiler) = 87, kaç worker çalışırsa çalışsın.
  - Yoldaki isteğin yeri saatle biter (ölen worker yer tutmasın diye, on saniye). Saat istekler yoldayken on saniyeden fazla ileri atlarsa liste boşalır ve bir o kadar istek daha çıkar; pay bunu da karşılar: 70 + 5 + 2 × 12 = 99. Toplamın 100'ü geçmesini database'in kendi kontrolü reddeder (`never_above_the_limit`, migration 0016).
  - Önceki iki hali: yoldaki istek worker başına 4 ile sınırlıydı (3 worker'da 97, 4 worker'da 101 ederdi); sonra hız 80 oldu, yer 12 (97) ve saat atlaması hesaba katılmamıştı: bozma denemesinde altı worker ile bir saniyede 104 mesaj vardı.
  - En yoğun saniyeyi servis kendi defterinden ölçer; yük testi o sayıya bakar.
- **Elenen:**
  - Worker'ın belleğinde sayaç: üç worker üç katı gönderirdi.
  - Token bucket: sessiz geçen süre hak biriktirir; Docker'ın saati uyandıktan sonra ileri atlayınca hepsi birden çıkar.
  - Bir partiye topluca sıra vermek: alınıp bekleyen mesajlar saat atlayınca birlikte çıkardı.
- **Neden:** Sınırı aşan gönderim servisten 429 getirir; sınır gerçek serviste sözleşmedir.
- **Bedeli:** Her istek database'e bir soru daha. Servis 100 alabilirken 70 hızla gönderilir. Yolda en çok 12 istek olabildiği için, bir isteğe 170 milisaniyeden geç cevap veren bir servise saniyede 70'ten az gider (12 / 0,17). Aynı saniyede iki ayrı saat atlaması olursa sınır aşılabilir. İzni alıp isteği göndermeden on saniyeden uzun donan bir worker, çözülünce eski izinle gönderir ve o istekler sayılmaz (worker başına kanalda en çok dört); "kaç worker olursa olsun" bu istisnayla geçerlidir. Gönderim sırası onay sırasıdır: büyük bir kampanyanın ardından onaylanan küçük kampanya onun kuyruğunu bekler. Saat geri alınırsa kanal, saat yetişene kadar nedensiz bekler (fazla ya da çift gönderim olmaz).
- **Ne olursa değiştiririz:** Yoldaki isteğin yeri saate bağlı olmadan tutulabilirse (worker'ın nabzına bağlanırsa) çift pay gerekmez ve hız 85'e çıkar.
- **Koruyan:** `limit_test.go`: `TestThreeWorkersTogetherKeepToTheOneRateOfAChannel` (hız worker başına sayılınca 60 görür, sınır 38), `TestAClockThatJumpsAheadWithRequestsOnTheirWayStaysBelowAHundred` (`review_test.go`; altı worker, saat bir dakika ileri), `TestTheRateTheAppRunsWithStaysBelowAHundredASecond` (toplamı 100'ü geçen ayarı database almaz), `TestHoweverManyWorkersSendOnlyAFewRequestsOfAChannelAreOnTheirWayAtOnce` (altı worker, en çok 12 istek yolda; satırdaki sayı 30 yapılınca 24), `TestTriesThatAreRepeatedKeepToTheSameRate`, `TestAClockThatJumpsAheadGivesNoBurst`. `make test-load`: bir ve üç worker ile binlerce mesaj, servisin ölçtüğü en yoğun saniye en çok 100.

## 47. Servis bozulunca mesaj değil kanal bekler; kapalı kanalı tek mesaj yoklar ve hakkı yanmaz

- **Seçilen:**
  - 429 ve `Retry-After`'lı 503 o kanalı istenen süre kadar kapatır; öbür kanal sürer. Başlık saniye ya da tarih olabilir; tarih, cevabın kendi `Date` başlığından sayılır. Başlık yalnız 429 ve 503'te dinlenir.
  - Okunamayan ya da 15 dakikadan uzun `Retry-After`, 401, 403, 404 ve 405 kanalı nedeniyle durdurur; kanal her molada tek mesajla yoklanır ve servis bir mesajı alınca açılır. (İlk halinde sınır 24 saatti: tek bir `Retry-After: 86400` kanalı bir gün kapatıyor, bütün kuyruk "süresi doldu" diye kapanıyordu. 404 ve 405 ise mesajı kesin reddediyordu: 0,4 saniyelik bir 404, 60 mesajın 36'sını geri dönüşsüz düşürdü. İkisi de bozma denemesinde görüldü.) Art arda 3 hata (5xx, cevapsızlık, bağlantı yok) da kapatır. Neden `channels.reason`'da yazılıdır, ekran oradan okur.
  - Kapalı kanal her moladan sonra tek mesajla yoklanır; aralık 1 saniyeden 30 saniyeye kadar ikiye katlanır. İlk iyi cevap kanalı açar. Yoklayan mesajın hakkı yanmaz.
  - Mola başlamadan önce yola çıkmış bir isteğin cevabı molayı değiştirmez; yalnız servisin istediği bekleme her zaman tutulur.
- **Elenen:**
  - Her mesajın kendi başına beklemesi: servis kapalıyken yüzlerce mesaj beşer hakkını yakıp "Gönderilemedi" olurdu.
  - Yoklamanın hak yakması: kanalında tek kalan mesaj, 30 saniyelik bir kesintide beş hakkını bitirirdi. Mola eşiği (3) bu yüzden deneme sayısından (5) küçük.
- **Neden:** Kalabalık ya da bozuk olan servistir, mesajın suçu yok.
- **Bedeli:** Kapalı kanalı yoklayan mesajın hakkı onaydan sonraki ilk 15 dakikada yanmaz (`Worker.Patience`); sonra her deneme gibi sayılır. Böylece hep hata alan bir mesaj kanalında yalnız kalsa da biter ("Gönderilemedi") ve kampanyasını bir gün "gönderiliyor"da tutmaz; ilk halinde hak hiç yanmıyor, mesaj 24 saat bekliyordu. Bunun karşılığı: 15 dakikadan uzun süren bir kesintide yoklamaya giden mesajlar hak yakar. Yalnız değilse kanalı tutamaz: yoklamaya en uzun süredir denenmemiş mesaj gider, hiç denenmemiş olan hepsinden önce (ilk halinde en eski mesaj giderdi; tek bir bozuk adres, başka bir kampanyanın 100 SMS'ini beş dakika boyunca hiç denetmedi). Servis 15 dakikadan uzun bekleme isterse 30 saniyede bir tek mesajla yoklanır; isteğe harfiyen uyulmaz. Kesinti bittikten sonra kanalın açılması 30 saniyeyi bulabilir. Donup çözülen bir worker'ın eski hataları sağlıklı kanala bir kısa mola verdirebilir.
- **Ne olursa değiştiririz:** Pazarlamacı kesintide beklemek yerine iptal etmek isterse: kampanyayı durdurma düğmesi. (Sonradan geldi: karar 59.)
- **Koruyan:** `limit_test.go`: `TestAChannelThatIsAskedToWaitWaitsThatLongAndTheOtherGoesOn`, `TestARetryAfterOnAnotherErrorIsNotFollowed`, `TestAChannelThatIsStoppedSaysWhyAndCostsNobodyATry`, `TestAnOutageLongerThanFiveTriesFailsNobody`, `TestOneMessageAtATimeTriesAClosedChannelHoweverManyWorkersThereAre`, `TestAnAnswerToARequestFromBeforeThePauseDoesNotChangeThePause`, `TestAChannelThatAnOldAnswerClosesAgainSaysWhy`, `TestAWaitThatWasAskedForIsKeptWhenAMessageIsAlreadyTryingTheChannel`. `channel_internal_test.go`: `TestWhatAResultMakesOfAChannel`, `TestHowARetryAfterIsRead`. `review_test.go`: `TestOneAddressThatAlwaysFailsDoesNotHoldTheChannelForEverybody`, `TestAMessageTheProviderNeverTakesEndsAlsoWhenItIsAloneOnItsChannel`, `TestOneAnswerThatAsksForADayDoesNotFailTheQueue`, `TestAMomentOfNotFoundGivesNobodyUp`.

## 48. Ölen worker'ın mesajı devralınır; durdurulan worker yoldakini bitirir; bir günde gidemeyen kapanır

- **Seçilen:**
  - Worker aldığı mesajı 15 saniye tutar; süre kapıda yenilenir. Ölürse süre dolunca başkası devralır ve aynı key ile gönderir; başlanmış deneme sayılır.
  - Donup çözülen worker kapıda "mesaj hâlâ bende mi" diye sorar; devralınmışsa göndermez. Geç gelen sonucu da yazamaz.
  - `docker compose stop` (SIGTERM): yeni mesaj alınmaz, yoldaki istek biter ve sonucu yazılır, alınıp yollanmayan bırakılır. Bir istek en çok 5 saniye, Compose 10 saniye bekler.
  - Onaydan sonra 24 saatte gidemeyen mesaj nedeniyle kapanır. Kampanya, ilk ya da yeni denemesini bekleyen mesaj varken "bitti" olmaz.
  - Worker iki saniyede bir "buradayım" yazar (`workers` tablosu); ekran bekleyen mesaj varken bu iz eskiyse kimsenin göndermediğini söyler.
- **Elenen:** Süresi dolan mesajı "bilinmiyor" yapıp bırakmak (karar 26'nın ilk hali): worker her öldüğünde elindeki mesajlar kaybolurdu.
- **Neden:** Worker'ın ölmesi olağan bir şeydir; gönderim onunla birlikte ölmemeli.
- **Bedeli:** Ölen worker'ın mesajları 15 saniye bekler. Dondurma tam kapı ile istek arasına denk gelirse (mikrosaniyeler) aynı key ikinci kez gidebilir; servis onu ikinci mesaj saymaz.
- **Ne olursa değiştiririz:** 15 saniye uzun gelirse: worker'ın izi eskidiğinde mesajları hemen bırakılır.
- **Koruyan:** `send_test.go`: `TestTheMessagesOfAWorkerThatDiedAreTakenOverAndItsHalfTryCounts`, `TestAWorkerThatWasFrozenSendsNothingThatWasTakenOverMeanwhile`, `TestAResultThatComesAfterTheMessageWasTakenOverChangesNothing`, `TestAWorkerThatIsStoppedFinishesWhatIsOnItsWay`, `TestACampaignIsNotDoneWhileAMessageWaitsForAnotherTry`, `TestAnOlderCopyWithACampaignInItIsOpenedAndItsQueueIsSent`. `make test-load`: worker öldürme ve dondurma, database, servis ve `server` yeniden başlatma.

## 49. Son andaki kontrol: izin, adres ve "bu arada satın aldı"; listeye kimse eklenmez

- **Seçilen:**
  - Worker, aldığı her parti için gönderimden hemen önce kişilerin kaydına yeniden bakar (`campaign.LastLook`). Soru, onayın da sorduğu tek yere sorulur (`from`); aynı telefonu ya da e-postayı taşıyan öbür kişilerin reddi de sayılır.
  - İzin gitmişse mesaj "İzni geri çekildi, gönderilmedi" olur. Numara ya da adres onaylanandan başkaysa ya da yoksa "Gönderilemedi" olur; yenisine de gönderilmez, onu kimse onaylamadı.
  - İstekte "satın almayan" kuralı varsa yalnız o kural yeniden sorulur. Onaydan sonra alışveriş yapan kişiye mesaj gitmez ve ayrı sayılır: "Bu arada satın aldı, gönderilmedi" (yedinci durum). Aldığı ürünü ona yeniden hatırlatmak markayı kötü gösterir.
  - Başka hiçbir kural yeniden sorulmaz (geçmiş bir doğum günü, başkasının aldığı "ilk 100" sırası): liste onaylandığı gibi kalır. Kimse eklenmez, yalnız çıkarılır.
  - Cevapsız kalmış (gitmiş olabilecek) bir mesajın izni sonradan çekilirse yeniden denenmez; servise sorulur: aldıysa "Gönderildi", almadıysa "İzni geri çekildi, gönderilmedi"; cevap yoksa mesaj değil soru yinelenir, günü dolunca "Sonucu bilinmiyor" olur. (İlk halinde tek cevapsız soruda "Sonucu bilinmiyor" yazılıyordu; bozma denemesinde servisin defterinde duran bir mesaj böyle kaldı. `review_test.go`: `TestAHeldBackMessageInDoubtIsAskedAboutAgain`.) Tek istisna servisin kesin reddettiği mesajdır: onu yeniden almak yeniden göndermek olurdu.
  - İzni geri çeken adres: `POST /api/people/{kişi}/consents/{kanal}/withdraw`.
- **Elenen:**
  - Bakışı mesaj başına yapmak: saniyede 160 kez bütün kitle sorgusu. Parti başına bir kez sorulur; bir parti (8 mesaj) kanalın hızında bir an içinde yola çıkar. Çıkamayan (servis yavaş cevap veriyor, şeritler dolu ya da kanal dolu) mesaj, bakışın üstünden bir saniye geçince (`Worker.Fresh`) geri bırakılır ve yeniden bakılır. İlk halinde bu sınır yoktu: bozma denemesinde, cevabı 4,8 saniye geciktirilen serviste izni çekilen iki kişiye 4,5 saniye sonra mesaj gitti.
  - Bütün kuralları yeniden sormak: onaylanan listeden, pazarlamacının haberi olmadan başka nedenlerle de kişi düşerdi.
  - Adresi değişen kişiye yeni adresinden göndermek.
- **Neden:** Onay ile gönderim arasında saatler geçebilir (kesinti, retry). İzin o arada çekilebilir (ilke 1).
- **Bedeli:** Her parti için bir sorgu daha. Bakış ile isteğin yola çıkışı arasında en çok bir saniye vardır; o bir saniyede ya da istek yoldayken (en çok 5 saniye) çekilen izin o mesajı durdurmaz. "Sepete eklemeyen" gibi öbür "yapmadı" kuralları yeniden sorulmuyor: yalnız satın alma.
- **Ne olursa değiştiririz:** Hız 70'in çok üstüne çıkarsa ve sorgu darboğaz olursa: bakış kişi başına tek satırlık bir sorguya iner.
- **Koruyan:** `send_test.go`: `TestAConsentWithdrawnAfterTheApprovalHoldsTheMessageBack`, `TestSomebodyWhoBoughtAfterTheApprovalIsNotRemindedOfIt`, `TestAPurchaseHoldsNothingBackWhenTheBriefDidNotAskForPeopleWhoDidNotBuy`, `TestAnAddressThatIsNoLongerTheApprovedOneGetsNoMessage`, `TestAMessageInDoubtWhoseConsentIsThenWithdrawnIsNotCalledUnsent`; `fresh_test.go`: `TestAMessageThatWaitedForALaneIsLookedAtAgainBeforeItLeaves`. `web/withdraw_test.go`: `TestAConsentIsWithdrawnThroughTheAPI`.

## 50. Gönderim görülür ve bilerek bozulabilir: arızalar açık, defterde arıza paneli, canlı ekran ve `/metrics`

### Gönderim servisinin kendi arızaları ve arıza paneli

- **Seçilen:**
  - `docker compose up` ile açılan mock servis, gerçek bir servis gibi ara sıra hata, 429, geç cevap ve cevapsızlık üretir (yaklaşık iki yüz mesajda bir, kısa bir dizi). Worker bunlarla baş eder; gönderim adımı o sırada ne yaptığını gösterir. `PROVIDER_FAULTS=off` arızasız servis verir.
  - İstekleri sayıp defterle karşılaştıran testler (`make test`, `make race`, `make screen`) arızasız servisle koşar; arızalar `make test-load`'da açıktır ve orada her mesajın yine "Gönderildi" bitmesi beklenir.
  - Defter sayfasında (`/ledger`) bir panel var: "30 saniye cevap verme", "429 ver", "Mesajı al ama cevap verme", "Normale dön". Her arıza 30 saniye sürer. Panel uygulamanın kendi adresinden çalışır: form sunucuya gider (`POST /ledger/faults`), sunucu servise iletir. Yalnız o sayfa form gönderebilir ve yalnız bu sunucuya (`form-action 'self'`); öbür bütün sayfalarda `'none'` kalır. İstek, değiştiren her istek gibi `Host` ve `Origin` kontrolünden geçer.
- **Elenen:** Arızaları varsayılan kapalı bırakmak: Case "ara sıra hata dönen" bir mock ister ve retry'ı gören olmazdı. Paneli uygulamanın ekranına koymak: gönderim servisi başka bir programdır, düğmeleri de onun sayfasında durur.
- **Neden:** Retry, mola ve "bekliyor, çünkü" cümleleri ancak servis bozulunca görülür; elle bozmanın bir yolu olmalı.
- **Bedeli:** Elle denemede kayıt defterinde "aynı key yeniden geldi" sayısı sıfır olmayabilir; bu ikinci mesaj değildir. Sayıların tam tutması gereken denemede `PROVIDER_FAULTS=off` kullanılır.
- **Ne olursa değiştiririz:** Arızalar tanıtımı bozacak kadar sık gelirse sıklık düşürülür.
- **Koruyan:** `provider/faults_test.go`, `provider/panel_test.go`; `web/ledger_test.go`: `TestAButtonOfTheFaultPanelIsPressedThroughTheServerAndOnlyFromItsOwnPage`; `web/guard_test.go`: `TestEveryAnswerCarriesTheSecurityHeaders`, `TestAChangingRequestComesFromTheAppsOwnPage`. Elle, 31 Aralık: panelde "429 ver" ve "Mesajı al ama cevap verme" açıkken birer kampanya (573 mesaj) onaylandı; ikisinde de 573 kabul, 573 key, aynı adrese ikinci mesaj 0.

### Canlı gönderim ekranı üç soruya cevap verir: ne gitti, ne bekliyor, neden bekliyor

- **Seçilen:**
  - Kanal başına: boş olmayan her durum sabit adıyla (karar 17), son 30 saniyenin her saniyesinde giden mesaj 100 sınırının altında çizili, son saniyenin hızı ve "Yaklaşık N saniye kaldı". Kalan süre gerçekten tutulan hızdan hesaplanır, molalar dahil; bilinemiyorsa bunu söyleyen bir cümle yazar.
  - Bekleyen kanal nedenini ve biliniyorsa ne zamana kadar beklediğini söyler. Öbür kanal sürer.
  - Worker 10 saniyedir iz vermediyse başlık "Gönderim durdu" olur ve bekleyen mesajların saklandığı yazar. Başlık, hiçbir şey gitmezken "Mesajlar gidiyor" demez.
  - Gönderilmeyen mesajlar nedeniyle yazılır: her kanal, durum ve neden için bir satır; kampanya bittikten sonra da. Nedenler kapalı bir kelime listesidir (`campaign/api.go`, `Reason`); cümlesi olmayan kelime derlenmez.
  - 5 saniyedir yeni görünüm gelmediyse sayılar soluk kalır, "eski olabilir" yazar ve kalan süre kalkar.
  - Görünümdeki her an database'in saatidir; ekran onları kendi saatiyle değil görünümün anıyla (`flow.at`) karşılaştırır.
  - Sesli okuyucuya yalnız durum değişince söylenir, her saniye değil. Çubuklar koyu zeminde durur: sarı ve mavi beyazda fazla soluk.
  - `/metrics` aynı sayıları Prometheus biçiminde verir ve içinde kişi bilgisi yoktur.
- **Elenen:** Kalan süreyi sunucunun hesaplayıp göndermesi (her saniye değişen bir alan her sekmeye her çeyrek saniyede olay olurdu; ekran anlardan hesaplar). Ekranın kendi saatine güvenmek (Docker'ın saati ile bilgisayarınki ayrışabiliyor).
- **Neden:** Pazarlamacı beklerken tek sorusu "bir şey mi bozuldu" olur; ekran onu sormadan cevaplamalı.
- **Bedeli:** `down`, `refused` ve `retry_after` cümleleri yalnız birim testlerinde görüldü, browser'da görülmedi. "Kimse göndermiyor" hali browser'da elle görüldü (worker durduruldu: "Gönderim durdu"; yeniden başlayınca kampanya bitti), browser testi yok. Çizimin yerleşimine gözle bakılmadı. Sunucu yeniden başlarken 503 alan canlı bağlantı kendiliğinden yeniden kurulmaz (kodda okundu, denenmedi); "eski olabilir" notu sayfayı yenilemeyi söyler.
- **Ne olursa değiştiririz:** Kampanyalar saatler sürerse çizim son 30 saniye yerine daha uzun bir aralık gösterir.
- **Koruyan:** `frontend/src/live.test.ts`; `backend/internal/web/metrics_test.go`; `e2e/alone/fault.spec.ts` (gerçek bir 429 ile bekleme cümlesi, hız hiçbir an 100'ü geçmiyor, şeridin sayıları her görünümde toplamı tutuyor); `e2e/screen/live.spec.ts` (akış kesilince eski sayılar, geri gelince olağan hal; bütün akış klavyeyle); `e2e/screen/accessible.spec.ts` (her adımda axe, 375 pikselde yana kayma yok, adım başına tek ana düğme, yasak sözler).

## 51. "Son 30 günde sepete ekleyip alışveriş yapmayan" iki ayrı koşuldur: o dönemde sepete ekledi, o dönemde hiç almadı

Bağımsız denetim (Codex, bulgu 6) Case'in örnek cümlesinin başka bir okunuşunu gösterdi: "sepete ekledi ve **o eklemeden sonra** almadı". Biz cümleyi aynı dönem üzerinde iki bağımsız koşul olarak okuyoruz: son 30 günde en az bir kez sepete ekledi, ve son 30 günde hiç sipariş vermedi. Sahibi 31 Aralık'ta bu okuyuşun kalmasına karar verdi.

- **Seçilen:**
  - İki kural, ikisi de aynı dönemi sayar (`event: cart_add` ve `event: purchase, negated`); kişi ikisine de uyuyorsa seçilir. Ekranda iki ayrı satırdır ve her kişinin yanında hangisine uyduğu yazar.
  - Bu okuyuşun seçtiği herkesi öbür okuyuş da seçer: dönemde hiç almamış biri, sepete ekledikten sonra da almamıştır. Yani bizim okuyuşumuz **eksik** seçebilir, **fazla** seçmez.
  - İstek sırayı açıkça yazarsa ("o eklemeden sonra") o söz hiçbir kurala bağlanmaz; kod onu "Bunu kullanmadım" diye gösterir ve pazarlamacı kabul etmeden mesaj yazılmaz (karar 44).
- **Elenen:**
  - Olayların sırasına bakan bir kural türü ("ekledi, sonra almadı"). Kişinin son sepet olayından sonraki siparişlerine bakmak gerekir; kapalı kural listesine yeni bir tür, `conditions`'a iki olayı birbirine bağlayan bir sorgu ve her kişinin yanında yazacak yeni bir cümle ister. Case'in cümlesi bunu söylemiyor.
  - Sırayı sessizce varsaymak. Pazarlamacının yazmadığı bir koşul kitleyi değiştirirdi.
- **Bedeli:** Dönemin başında alışveriş yapıp sonra sepetine yeniden ürün ekleyen ve onu almayan kişi seçilmez; hatırlatma ona da yarardı. Seed'de bu kişilerin sayısı ölçülmedi.
- **Ne olursa değiştiririz:** İstekler sırayı sık yazarsa ya da hatırlatmanın "terk edilmiş sepet" için olduğu kesinleşirse sıralı kural türü eklenir; o zaman örnek cümle için hangi okuyuşun seçileceği ekranda bir öneri olarak sorulur.
- **Koruyan:** `campaign/campaign_test.go`: `TestTheQueryAgreesWithAPlainCountOverTheWholeSeed` (örnek cümlenin iki kuralı, seed'in tamamında elle sayımla aynı); "o eklemeden sonra" sözünün gösterilmesi `campaign/plan_review_test.go`: `TestWordsTheStoreCannotAnswerAreShownThoughARuleClaimsThem`.

## 52. Hazırlık işi, kampanya hâlâ kendisindeyse yazar: her alışta yeni bir belirteç

Bağımsız denetim (Codex, bulgu 8) bunu yalnız okuyarak yazmıştı; önce tekrarlatıldı. Yazıldığı haliyle ("yeni iş bitirdikten sonra eski iş hata alırsa metinler silinir") artık doğru değildi: onay çalışmasında silme, sürüm koşullu bir güncellemenin arkasına alınmıştı. Ama aynı kök başka yerlerde gerçekti. Model beklenirken işin kilidi (`locked_until`, 20 saniye) dolabilir ve kampanya **aynı sürümle** başka bir işe geçebilir; sürüm numarası bu iki işi ayırmıyordu. Düşen sekiz testte görülen: eski işin geç gelen hatası, yeni işin yazmakta olduğu metinleri siliyor ve kampanyayı Kitle adımına atıyordu; geç gelen metni ve akan parçası yeni işin yarım metninin üstüne yazıyordu; plan çağrısının geç hatası, metinleri yazılmakta olan kampanyayı "okunamadı" yapıyor, pazarlamacının sonradan verdiği cevabı da geri alıyordu (o güncellemede sürüm koşulu hiç yoktu).

- **Seçilen:**
  - Kampanyayı alan her iş satıra yeni bir belirteç yazar (`campaigns.locked_by`, uuid).
  - İşin tek yazma yolu `job.change`'tir: aynı transaction'da önce kampanya satırını "bu kampanya, bu sürüm, bu durum, bu belirteç" koşuluyla günceller; satır bulunmazsa hiçbir şey yazmadan durur (`errLost`). Akan parçalar, plan, bitmiş metinler, alıcı listesi ve hata temizliğinin tamamı (metinlerin silinmesi dahil) bu yoldan geçer.
  - Kilit yenilemesinin hatası artık yutulmaz: yazılır ve yeniden denenir; bir kilit süresi boyunca hiç yenilenemezse ya da kilit başkasınınsa iş durur ve modele giden istek kesilir.
- **Elenen:**
  - Kilidin bitiş zamanını belirteç saymak. Her yenilemede değişir; yenileyen ile yazan ortak bir değeri izlemek zorunda kalırdı.
  - Yalnız hata temizliğine koşul eklemek. Geç gelen metin ve plan yine yeni işin üstüne yazardı.
  - Kilidi uzatmak. Sorunu seyrekleştirir, kaldırmaz.
  - Döngü, yolladığı "kampanyayı al" sorgusunu yarıda bırakmaz: durdurulsa da sorgunun bitmesini bekler ve aldığı kampanyayı geri verir. Database, dinleyen kalmasa da sorguyu işler; o zaman kampanya kimse tutmadan 20 saniye kilitli kalırdı (CI'da bir testte görülen 10 saniyelik beklemenin olası nedeni; `docs/review-findings.md`, S5).
- **Bedeli:** Bir sütun ve bir migration. Kilidini kaybeden işin modele ödenmiş cevabı çöpe gider. Önceki iki koşul ("yazılmakta olan metin kalmasın", "kilit boş olmasın") gereksizleştiği için kaldırıldı.
- **Ne olursa değiştiririz:** Hazırlık kendi kilidini yöneten bir iş kuyruğuna taşınırsa bu karar yeniden düşünülür.
- **Koruyan:** `campaign/prepare_lease_test.go`: `TestAJobThatLostTheCampaignLeavesItsTextsAlone`, `TestAJobThatLostTheCampaignLeavesItsPlanAlone`, `TestAJobThatLostTheCampaignStopsAtItsNextRenewal`, `TestAHoldThatCannotBeRenewedEndsTheWork`. İlk commit'te (`f339987`) sekizi düşüyordu. Yeni testler race dedektörüyle de koştu.

## 53. Bir kuralın yönü ve sayıları dayandığı sözle aynı olmalı; modelin "kullanmadım" dediği söz de bekletebilir

Bağımsız denetim (Codex, bulgu 1, 5 ve 6) ve sahibinin kendi denemesi. `Build`, bir kuralın **alanlarının geçerli** olmasına bakıyordu, sözle **uyuşmasına** değil: "Alışveriş yapanlara" sözüne dayanan kural almayanları seçebiliyor, "18 ile 25 yaş" 60–80, "en az iki" en az 10, "son 30 gün" 365–30 gün öncesi olabiliyordu; hepsi sorusuz ve uyarısız geçiyordu. Mock'ta da "elbise alıp ayakkabı almayanlara" sözü modelin kendi "kullanılmadı" notuyla geçiyor, 142 yerine 3.519 kişi seçiliyordu. İlke aynı (karar 32): model önerir, kod karar verir.

- **Seçilen:**
  - **Yön.** Kuralın dayandığı sözdeki fiil ne diyorsa kural onu seçer: "yapanlar" için yapmayanlar, "almayanlar" için alanlar, "Ankara'dakilere" için Ankara dışı, "kadınlara" için erkekler geri çevrilir. "Hariç" yönü çevirir ("alışveriş yapmayanlar hariç" alanlardır). Önceden yalnız bir yön denetleniyordu.
  - **Sayı.** Sözde yaş, kez, tutar, "ilk N", yüzde ya da gün sayısı varsa kuralın sayısı odur; yazıyla yazılmış sayı da okunur ("iki", "otuz"). "Son 30 gün" tam olarak 30 gün önceden bugünedir; eski ±1 payı kalktı. Pay yalnız dört yerde kaldı, her biri testiyle: ay (3 ay 90–92 gün), yıl (365 ya da 366), "1 yıldan uzun" (365. ya da 366. gün) ve tek taraflı yaş ya da tutar sınırı ("25 yaş altı" 24 de 25 de olabilir).
  - Uymayan plan `Mismatch` ile modele geri gider, en çok `Attempts` kez; yine uymazsa kampanya "hazırlanamadı" olur. Sözünde sayı olmayan kural ("gençlere", "uzun zamandır") eskisi gibi öneridir ve kabul bekler.
  - **Modelin notu.** Modelin "kullanmadım" dediği söz, kodun kendi bulduğu söz gibi tartılır (`mayMatter`, `leftover`'ın listeleriyle): kitleyi, kanalı ya da vaadi değiştirebilecekse `Unconfirmed` olur ve "Böyle devam et" denene kadar mesaj yazılmaz. Buna modelin açıklaması değil sözün kendisi karar verir. Ton, saat, izin ve mesajın ne anlatacağı hakkındaki notlar bekletmez.
  - **Verinin cevaplayamadığı söz.** İptal ve iade bilgisi kayıtlarda yok; "ondan sonra" gibi sıra bildiren sözü de hiçbir kural söyleyemez (karar 51). Bu sözler, bir kural onları sahiplense bile, "kullanmadım" diye gösterilir ve bekletir.
  - Kuralın dayandığı söz, kuralın saydığı şeyden söz etmiyorsa ("sepetinde ürün bekleyenlere" için "almadı" kuralı) kod bunu varsayım olarak yazar: "bu kuralı oradan ben çıkardım".
- **Elenen:**
  - Talimata "sözle çelişme" yazmakla yetinmek. Çelişen plan zaten talimata uymayan plandır.
  - Çelişen kuralı kodun kendisinin düzeltmesi (sayıyı sözden alıp kurala yazmak). Hangi sözün hangi kurala ait olduğunu model söylüyor; yanlış eşleşmiş bir sözden sayı almak sessiz bir yanlış olurdu.
  - Modelin her notunu bekletmek. "İzinleri sistem yönetir" gibi zararsız notlar her kampanyada dokunuş isterdi.
- **Bedeli:**
  - `plan.go` yaklaşık 750 satır büyüdü: Türkçe bir sayı ve fiil okuyucusu. Metin denetçisinde (`check.go`) metnin sayılarını okuyan ikinci bir okuyucu var; ikisi birleştirilmedi.
  - (Karar 57 ürün kategorisini, sözde olmayan fiyat türünü ve sözde olmayan kez sayısını kapattı.) Kaçırdıkları: doğum günü dönemi; sayısız dönemler ("geçen ay", "bugün"); ondalıklar ("1,5 yıl"), "son 24 saat", "30 yaş civarı"; listede olmayan fiiller ("sipariş eden"); sözde sayı yokken modelin eklediği sayı (o zaten öneridir).
  - Gereksiz durduğu yerler: modelin, içinde şehir, süre, "iade" ya da "indirim" geçen zararsız bir notu bir dokunuş ister ("iade süremizin 30 güne çıktığını"); reddedilen planı üç kez yineleyen model "hazırlanamadı" ile biter.
- **Ne olursa değiştiririz:** Gerçek Claude'un ölçümünde doğru bir plan bu yüzden geri çevrilirse o kural gevşetilir ve neden gevşetildiği buraya yazılır. Ürün kategorisi kuralları da aynı yoldan denetlenebilir.
- **Koruyan:** `campaign/plan_review_test.go`: `TestTheDirectionOfARuleIsThatOfItsWords`, `TestTheNumbersOfARuleAreThoseOfItsWords`, `TestThePeriodOfARuleIsThatOfItsWords`, `TestANoteOfTheModelWaitsWhenItsWordsMayMatter`, `TestWordsTheStoreCannotAnswerAreShownThoughARuleClaimsThem`, `TestARuleItsWordsDoNotSpeakOfIsShownAsAnAssumption`, `TestWhatTheMockCannotReadWaits`. Denetçinin satırlarının hepsi düzeltmeden önce geçiyordu (yani `Build` onları kabul ediyordu). Gerçek Claude'un kayıtlı planlarının hiçbiri yeni reddedilmedi.

## 54. Sözün kaynağını kontrolün kendisi söyler: "yalnız şu sözleri yazmış olsaydın geçer miydi?"

- **Seçilen:**
  - Karşılaştırma yeniden yazılmadı. `Check`'e, pazarlamacı hiçbir şey yazmamış gibi sorulur; o zaman bulgu olan, şimdi olmayan söz bir iddiadır. Onu geçiren en kısa söz de kaynağıdır (`campaign/sources.go`). `Check`'e eklenen bir kural burada iş istemez.
  - İndirim, koşuluyla birlikte tek söz olarak gösterilir. İstekte iki yerde yazıyorsa ("Haftasonuna özel herkese %20 indirim") ikisi de yanar.
  - `Check`'in bulgusu olan söze kaynak gösterilmez. Koşulu düşmüş bir indirim de buna dahildir.
- **Elenen:** Sözleri ekranda ikinci bir kuralla eşlemek (iki kural bir gün ayrı şey söylerdi). Kaynağı modele sormak (uydurabilirdi).
- **Bedeli:** Bir metin için `Check` onlarca kez çalışır; en kötü denemede 174 ms. Canlı görünüm saniyede dört kez okunduğu için son metinlerin sonucu bellekte tutulur. Bu bir durum değildir: aynı sorunun cevabı hep aynıdır, silinirse yeniden hesaplanır.
- **Ne olursa değiştiririz:** `Check` hangi söze dayandığını kendisi döndürürse bu dosya kalkar.
- **Koruyan:** `campaign/sources_test.go`, `frontend/src/sources.test.ts`, `e2e/screen/revise.spec.ts`.

## 55. "Ne değişsin?" yalnız üslubu değiştirir; geçmeyen metin eskisinin yerine geçmez

- **Seçilen:**
  - Kutuya yazılan söz modele, metnin arkasından, kodlu etiket içinde veri olarak gider. `Check` onu pazarlamacının sözü saymaz: metnin altına yazılan bir şey söz vermez.
  - Yeni metin `judged` ile, eskisi gibi denetlenir. Eskisinde olmayan bir bulgusu varsa, bir sözü ya da selamdaki adı düşürdüyse nedeniyle modele döner (en çok `Attempts`); yine olmazsa eskisi durur ve nedeni yazar.
  - Kitle, indirim ve kanal burada değişmez. Bilinen kalıpları kod, modele hiç sormadan geri çevirir; öbürlerinde isteğin ne hakkında olduğunu model söyler. İkisi de yanılsa sonuç aynıdır: kişileri, kanalı ve sözü plan belirler.
  - Eski metinler yanında saklanır (`texts.earlier`); "Eskiye dön" sırayla geri alır. Yazılıp gönderilmemiş bir istek, kaydedilmemiş metin gibi onaya geçişi bekletir; eski sekme bir şey yazamaz.
  - "Sen"/"siz" bu kutudan değişmez: iki mesajda aynı olmalı, onu isteğin sözü belirler (karar 35).
- **Elenen:** Metni kuyruğa koyup arkada düzeltmek: yarım kalan iş için yeni bir durum isterdi. Şimdi cevap gelmezse hiçbir şey değişmemiştir.
- **Bedeli:** Cevap beklenirken sayfa yenilenirse istek boşa gider, ücreti sayılır. Elle düzenlenen bir metinde "Eskiye dön", elle yazılanı da geri alır. Metnin ne kadarının değiştiği ölçülmez.
- **Ne olursa değiştiririz:** Model gereğinden çok cümle değiştirirse, aynı kalan cümle sayısı da denetlenir.
- **Koruyan:** `campaign/revise_test.go`, `llm/revise_test.go`, `mockllm/revise_test.go`, `web/revise_test.go`, `frontend/src/drafts.test.ts`, `e2e/screen/revise.spec.ts`.

## 56. SMS parçası bilgidir: Türkçe harfleri iki sayan tabloyla ve Unicode ile

- **Seçilen:** Sınırlar 3GPP TS 23.038 ve 23.040'tan: 160/153, Türkçe tabloyla 155/149, Unicode ile 70/67. 149 belgede yazmaz, başlığın uzunluğundan hesaplandı. Sayılan, ekranda görünen son metindir: ad ve ret satırı içinde.
- **Elenen:** Harfleri bir sayan öbür Türkçe tablo (A.3.1): hangisini kullanacağı operatöre bağlıdır, burada daha az parça sayan yol seçilmedi. 160 sınırını parçaya göre değiştirmek: Case karakter istiyor.
- **Bedeli:** Sayı yalnız ekrandaki alıcı içindir. Gerçek bir operatörün sayımıyla karşılaştırılmadı.
- **Ne olursa değiştiririz:** Operatör belli olunca onun tablosu kullanılır.
- **Koruyan:** `frontend/src/sms.test.ts`.

## 57. Bir kural, dayandığı sözden fazlasını söyleyemez; kötü model uçtan uca sınanır

Karar 53 bir kuralın yönünü ve sayılarını *alıntıladığı* sözle karşılaştırıyordu. Sahte bir modeli gerçek yoldan `messages` satırlarına kadar süren test (`hostile_test.go`) bunun yetmediğini gösterdi: sözü alıntılamayan, ya da sözünde olmayanı ekleyen kural denetimden kaçıyordu. 45 satırın 7'si düştü; altısında plan ilk denemede kabul edildi ve isteğin saymadığı kişilere mesaj yazıldı. İzin, adres ve ret kontrolü (`from`) hiçbirinde delinmedi. Gönderim oturumunun bozma ajanı aynı gün üç açık daha buldu (ad alanı, "kadın müşterilerin hepsi" için "herkes", benzer karakterli nokta).

- **Seçilen:**
  - Kuralın şehri, ürün kategorisi, fiyat türü ve kez sayısı, kuralın sözünde ya da bir cevapta geçmelidir (`saysMore`); sözün adladığı kategori de kuralda olmalıdır. Aksi `Mismatch`: plan nedeniyle modele geri gider.
  - Kendi sözü dönem adlamayan kural, isteğin adladığı dönemi alır (karar 51'in genellemesi); başka bir dönem geri gider.
  - Cinsiyet, şehir ya da yaş adlayan söze dayanan "herkes" kuralı geri gider (`groupIn`).
  - Bir şehrin insanlarını ("İstanbul'daki müşterilere") ya da bir davranışı ("sepetine ekleyen") yalnız konu ya da söz kuralı sahipleniyorsa plan reddedilmez; o söz "kullanmadım" diye pazarlamacıyı bekler. Reddetmek yerine beklemek, yetiyorsa, çıkmaza sokmaz.
  - Modelin "bunu ben seçtim" (`assumed`) dediği fazlalık geçer: ekranda varsayım olarak görünür.
  - Müşterinin adı, metne girdiği tek yerde (`Render`) denetlenir; ad olmayan şey yerine adsız metin gider.
  - Metin kontrolü metni NFKC ile okur; modelin kendi ret cümlesi kabul edilemeyen bir bulgudur.
- **Elenen:**
  - Her şeyi beklemeye çevirmek. "Böyle devam et" modeli o sözsüz devam ettirir; fazladan şehir ya da sayıda bu, koşulu düşürüp kitleyi genişletebilir.
  - Ret cümlesi için kelime listesini büyütmek. Ret satırını kod ekler; uzayan liste yanlış alarm üretir.
  - Ad için yasaklı karakter listesi. İzin verilenler sayıldı; liste dışındaki her şey ad değildir.
- **Bedeli:**
  - Daha sıkı bir `Build`: "mont alanlar"ı "dış giyim" sayan ya da "sadık"a sayı koyan plan, varsayım olarak gösterilmezse geri gider. 20 örneğin kayıtlı gerçek cevaplarında geri çevrilen olmadı; ölçüm bölümü yeni koşuyu verir.
  - Gösterilen varsayım bekletmez; kandırılmış bir model fazlalığı "varsaydım" diyerek geçirebilir. Pazarlamacı görür, ama durdurulmaz. Bilinen açık.
  - Rakam ya da simge içeren gerçek bir ad ("Ali2") adsız metin alır.
- **Ne olursa değiştiririz:** Büyük ölçümde geri çevrilen plan belirgin artarsa kategori ve sayı kuralları "varsayım olarak göster"e çevrilir. Varsayımın da beklemesi (kabul edilmeden mesaj yazılmaması) bir sonraki adımdır.
- **Koruyan:** `campaign/hostile_test.go`: `TestWhateverTheModelAnswersNoWrongMessageIsQueued` (48 satır); `campaign/plan_review_test.go`: `TestARuleSaysNoMoreThanItsWords`, `TestEveryoneOfAGroupIsNotEveryone`; `campaign/check_review_test.go`: `TestTheModelWritesNoWayOutOfItsOwn`, `TestALookAlikeIsReadAsWhatItLooksLike`; `campaign/name_test.go`: `TestANameThatIsNotANameGetsTheTextWithoutOne`. Her biri düzeltmeden önce düştü.

## 58. A/B: kimin hangi metni alacağı listeyle birlikte yazılır; kazanan ilan edilmez

- **Seçilen:**
  - İkinci metin yalnız istenince, Mesajlar adımında yazılır. İstemeyen tek bir düğme görür.
  - Liste ikiye bölünür (`share`, `campaign/second.go`). Sırayı kampanya ve müşteri numarasının özeti belirler. İki kanalı birden alanlar, yalnız SMS ve yalnız e-posta alanlar ayrı ayrı bölünür; böylece her kanal da yarı yarıya kalır. Bir kişi iki kanalda aynı metni alır.
  - Kimin hangisini alacağı listeye yazılır (`recipients.second`) ve onayda mesajın `text_id`'si olur. Yeniden deneme ve worker değişimi bunu değiştirmez; gönderim koduna dokunulmadı.
  - B, A'nın sözünü ve koşulunu korumak zorundadır (karar 55'in kontrolü). A sonradan değişirse B eskir ve onay kapanır: yeniden yazdır, böyle kalsın de ya da kaldır. İkisi aynı metinse de kapanır.
  - "Aynı mesaj" (karar 40) kişinin gerçekten aldığı metne bakar: B alan biri A'yı almış sayılmaz.
- **Elenen:** Grubu gönderim anında hesaplamak: listeden biri düşünce öbürleri grup değiştirebilirdi, ekrandaki sayı da tutmazdı. Kazanan göstermek: açılma ve tıklama ölçülmüyor, eldeki sayı yalnız gönderim başarısıdır.
- **Bedeli:** İkinci metin iki istek daha demektir. İki metin okunur; B o sekmede ekrana hiç gelmediyse onay kapalıdır; sayfa yenilenince bir kez daha okunur. Bunu ekran bekletir, sunucu bilemez.
- **Ne olursa değiştiririz:** Sağlayıcı açılma ya da tıklama bildirirse sonuç ekranı ve oran seçimi eklenir.
- **Koruyan:** `campaign/second_test.go`, `e2e/screen/second.spec.ts`.

## 59. Gönderim durdurulabilir; bitince kanıtı gönderim servisinin kendi defteri verir

- **Seçilen:**
  - **Durdurma tek cümledir** (`campaign.Stop`): kampanya işaretlenir (`stopped_at`), hiç istek yapılmamış her mesaj o anda "Durduruldu, gönderilmedi" olur (sekizinci durum), gerisine dokunulmaz. Worker'ın kapısı işareti, isteği bırakan cümlenin içinde okur; işaretten sonra hiçbir istek çıkmaz.
  - **Yolda olan mesaja kendi sözümüzle bir şey denmez.** Servise "bu key'i artık kabul etme" denir (`POST /messages/{key}/cancel`, karar 45'teki kapatma sorusu): aldıysa "Gönderildi", almadıysa "Durduruldu". Cevap gelene kadar ekran "Kontrol ediliyor" yazar; cevap gelmezse soru yinelenir, günü dolunca "Sonucu bilinmiyor" olur.
  - **Durdurulan kampanya yeniden başlamaz.** Uygulamada bunu yapan bir yol yok; `stopped_at` bir kez ve yalnız gönderilirken yazılabilir, database gerisini reddeder (migration 0017). Kampanya son mesajı sonuçlanana kadar "gönderiliyor", sonra "bitti" durumundadır; yeni bir kampanya durumu eklenmedi, böylece onaylanmış kampanyayı koruyan her kural durdurulanı da korur.
  - **Düğme önce ne olacağını söyler ve onay ister**; adımın ana düğmesi değildir.
  - **Kanıt kartı** gönderim bitince çıkar: kanal kanal, kaç kişi hiç mesaj almadı, kaç kişi bir, kaç kişi iki ya da daha çok aldı; yanında en yoğun saniye. Sayılar sorulduğu anda gönderim servisinin defterinden sayılır (`campaign.ProofOf`), kişiler onayın yazdığı numara ya da adresle eşlenir; böylece aynı adrese başka bir key ile giden ikinci mesaj "iki ya da daha çok" görünür. Uygulamanın "Gönderildi" dedikleri ile defterdekiler aynı değilse kart iki sayıyı da yazar. Defter okunamazsa kart sayı göstermez, bunu söyler.
  - **İki deneme düğmesi** ("İznini geri çek", "Satın almış say") seçili kişinin şeridinde, Onay adımından başlayarak durur ve bunların örnek müşterinin kaydını değiştiren denemeler olduğunu yazar. Kimin mesaj alacağına yine tek yer karar verir: onayda `from`, gönderimde son bakış.
  - **`make demo-ariza`** tek worker'ı gönderim ortasında öldürüp açar ve kanıt kartının sayılarını yazar.
- **Elenen:**
  - Durdurulan kampanya için yeni bir durum ("stopped"). 0010'daki korumalar `sending` ve `done` durumlarına bağlı; yeni durum hepsini yeniden yazdırırdı.
  - Yoldaki mesajı hemen "Durduruldu" saymak. Servis onu almış olabilir; müşteri mesajı alır, ekran "gitmedi" derdi (ilke 2).
  - Durdurmayı worker'a bırakmak (mesajları sırası geldikçe kapatmak). Worker yokken durdurma hiçbir şey yapmazdı; "hemen" olmazdı.
  - Kanıtı uygulamanın kendi tablosundan saymak. Tablo, uygulamanın ne sandığını söyler; iki kez giden mesajı ancak karşı taraf gösterir.
  - Yeniden başlatma düğmesi. Durdurmanın ne zaman geri alınabildiği belirsiz kalırdı; yeniden göndermek isteyen yeni bir kampanya açar, daha önce alanlar orada sayılır (karar 40).
- **Neden:** Pazarlamacı yanlış bir kampanyayı görür görmez durdurabilmeli ve durdurduğunda neyin gittiğini kesin bilmeli. "Kimse iki kez almadı" sözü de uygulamanın kendi sözüyle değil, karşı tarafın kaydıyla gösterilmeli.
- **Bedeli:** Mesajın durumunu worker dışında yazan ikinci bir yer oldu (yalnız hiç istek yapılmamış mesajlar için). Kanıt kartı her açılışta defterin o kampanyaya ait bütün satırlarını okur; büyük kampanyada megabaytlar. "Satın almış say" yalnız isteği "almayanlar" diyen kampanyada mesajı durdurur; ekran bunu görünümden kesin okuyamadığı için genel bir cümleyle söyler. Durdurulan kampanyada Kitle adımının başlığı hâlâ "Bu kişilere gönderildi" der.
- **Ne olursa değiştiririz:** Gerçek bir gönderim servisinde iptal isteği yoksa: yoldaki mesaj sorgulanır (`GET /messages/{key}`), sorgu da yoksa "Sonucu bilinmiyor" kalır.
- **Nereden çıktı:** Kanıt kartı, durdurma ve deneme düğmeleri fikri, herkese açık benzer çözümlere ve gönderim ürünlerinin belgelerine bakınca çıktı. Oralardan kod alınmadı; buradaki her satır bu repo için yazıldı.
- **Koruyan:** `send/stop_test.go` (dört test), `campaign/stop_test.go`, `web/stop_test.go`; `frontend/src/live.test.ts`, `proof.test.ts`, `trial.test.ts`, `steps.test.ts`; `e2e/alone/stop.spec.ts`, `e2e/alone/trial.spec.ts`.

## 60. İleri saate gönderim: onay o an hiçbir mesaj yazmaz, saati gelince onayın yaptığını yapar

Case zamanlanmış gönderimi isteğe bağlı sayar (CASE:60). Karar 41 yerini hazırlamıştı: liste dondurulur, mesajları yazan tek fonksiyon (`enqueue`) o anda `from`'a yeniden sorar.

- **Seçilen:**
  - Onay "şimdi" ya da İstanbul saatiyle ileri bir an ister (`Approval.Later`, `Approval.At`). Boş, okunamayan ya da geçmiş an reddedilir (`ErrWhen`); saat verilip "ileri" denmemişse de reddedilir.
  - İleri saate onay, şimdiki onayın baktığı her şeye bakar (sürüm, listenin sayıları, liste yaşı, metinlerin son kontrolü, daha önce alanlar için seçim, mesaj gidebilecek en az bir kişi), ama kuyruğa hiçbir şey yazmaz: kampanya `scheduled` durumunda bekler. "Kimse var mı" sorusu aynı fonksiyonla sorulur ve yazdığı geri alınır.
  - Saati gelince `campaign.StartDue` tek transaction'da, onayın kilidi altında, onayın kullandığı fonksiyonla (`fire` → `enqueue`) mesajları yazar ve durumu `sending` yapar. Giden, dondurulmuş listeden o an hâlâ izni ve adresi olan ve kurallara uyanlardır; kimse eklenmez. Worker'ın gönderimden hemen önceki son bakışı (`LastLook`) aynen çalışır; ikinci bir kopyası yazılmadı.
  - O anda listenin bir günlük yaşı aranmaz: liste onayın listesidir. Yaş sınırı onay anında aranır.
  - Onay ile saat arasında aynı metni başka bir kampanyadan almış olanlara, pazarlamacı "yine de gönder" dememişse gitmez. Onay anında böyle kimse yoktu ve ona sorulmadı; iki yoldan güvenlisi seçildi.
  - Başlatmayı server'ın döngüsü çağırır (saniyede bir); fonksiyon kaç yerden çağrılırsa çağrılsın kampanya bir kez başlar. Bellekte bir şey tutulmaz: yeniden başlayan server sıradaki bakışta vadesi geleni bulur.
  - Saat bir saatten çok geçmişse (uygulama kapalıydı) hiçbir şey gönderilmez: kampanya nedeniyle birlikte yeniden onaya döner. O saatte kimse kalmamışsa ya da bir metin artık kontrolden geçmiyorsa da öyle; kampanya hiçbir şey göndermeden "bitti" olmaz.
  - Saatine kadar vazgeçilebilir (`Unschedule`); onay unutulur, aynı sürüm yeniden onaylanabilir. Vazgeçme ile başlatma aynı anda gelirse biri önce olur, öbürü onu görür.
  - Beklerken kampanyanın isteği, cevapları, metinleri ve listesindeki kişiler değişmez: kod reddeder (`ErrWaits`) ve database de reddeder (`…_scheduled.sql` migration'ı, 0010'un fonksiyonlarının yanında kendi korumaları). Listedeki bir satır yalnız işaretlenebilir.
  - İstekte gönderimle ilgili bir an geçiyorsa ("yarın sabah 10'da gönder") onu kod okur ve Onay adımı önerir; seçimi pazarlamacı yapar, hiçbiri onun yerine seçilmez (bir sonraki madde). İsteğinde an geçmeyen biri Onay adımını eskisi gibi görür: orada varsayılan "şimdi"dir. O söz Kitle adımında artık "kullanmadım" diye bekletmez (karar 44'ün istisnası): kimseyi seçmez, bir şey vadetmez; notu ne zaman gideceğinin Onay'da seçileceğini söyler. Okunan an geçmişse ya da 60 günden uzaksa önerilmez, ama Onay yine sorar: söz Kitle'de bekletmediğine göre "şimdi" kendiliğinden seçilmiş olamaz. İçinde andan başka bir şey olan söz ("yarın sabah mağazaya gelenlere") eskisi gibi bekler.
  - İstekte ileride bir an okunmuşsa Onay adımı "Ne zaman?" sorusunu başlığın hemen altında, hiçbiri seçili olmadan sorar ve seçilmeden gönder düğmesi açılmaz: isteğine "yarın sabah" yazan biri aşağı kaydırmadan tek düğmeye basıp hemen göndermemeli.
  - Planın kullanmadığı bir söz yalnız bir gün ya da saatten ibaretse ("Yarın sabah 10'da", "cuma günü", "saat 14:30'da") Onay yine "Ne zaman?" diye sorar, yanındaki fiil tanınmasa da (`momentIn`, `load`). Gerçek Claude ile son denemede "Yarın sabah 10'da … duyurusu yap" cümlesinde fiil tanınmadı ve görünüm Onay'a bir şey söylemedi (`suggested` boş geldi); Onay sormayacak, "Şimdi" seçili gelecekti. Şüphede sormak bir tıklamaya mal olur; sormamak hemen gönderebilir. Bu yol yalnız soru ekler: sözün Kitle adımında bekleyip beklemeyeceğine yine sözün kendisi karar verir (`mayMatter`), bekleyen söz beklemeye devam eder. "Bugün", "hemen" ve "şimdi" saatsiz geçiyorsa sorulmaz: şimdiyi isterler.
  - Modelin talimatı hâlâ "gönderim saati seçilemez" der (24 koşuluk ölçüm o talimatla yapıldı, değiştirilmedi). Bu yüzden modelin gönderim zamanından söz eden hiçbir gerekçesi ekrana çıkmaz: sözünde bir gün ya da saat geçen her notun ve zamandan söz eden her gerekçenin cümlesini kod yazar (`aboutWhen`, `Build`).
  - İki metinli (A/B) kampanyada kimin hangi metni alacağı listede onaydan önce yazılıdır (karar 58); saatinde kuyruk oradan okur, beklerken ikinci metin ve yarılar değişmez.
  - Bekleyen kampanya durdurulamaz (gönderilmiyor; vazgeçilir). Saatinde başlamış kampanya durdurulabilir ve durdurulan bir daha başlamaz (karar 59).
  - Bekleyen bir kampanyaya "şimdi" ya da başka bir saat için gelen onay yapılmış sayılmaz: reddedilir (`ErrWaits`), önce vazgeçilir. Aynı tıklamanın yeniden gelmesi hata değildir.
- **Elenen:**
  - Mesajları onay anında yazıp "şu saatten önce gönderme" demek. Onay ile saat arasında izni çekilen ya da kuralın dışına çıkan kişi kuyrukta kalırdı; worker'ın son bakışı yalnız izin, adres ve satın almaya bakar, kuralların tamamına değil. Ayrıca `internal/send`'in sırası ve hız kapısı değişirdi.
  - Başlatmayı worker'a vermek. Birden çok worker'da yine tek transaction'a inerdi; gönderim kodu büyürdü ve worker yokken kampanya durumunu değiştiremezdi.
  - Geciken kampanyayı kaç saat geçmiş olursa olsun göndermek. "Sabah 9" için yazılmış bir mesaj akşam gitmemeli.
  - Bekleyen kampanyanın metnini düzenlemeye izin vermek. Onaylanan şey okunan şeydir; değiştirmek için önce vazgeçilir.
- **Bedeli:**
  - Onay ile saat arasında kitleye yeni giren kişi mesaj almaz (karar 41'in bedeli, daha uzun bir süre için).
  - Bir saatlik pay bir sabit (`Late`); kampanyaya göre ayarlanmaz.
  - Ekranda gösterilen alıcı sayısı onay anınındır; saatinde daha az kişiye gidebilir. Düşenler nedeniyle yazılır.
  - Saat İstanbul saatidir; başka bir saat diliminde çalışan pazarlamacı bunu ekrandaki yazıdan öğrenir.
  - Server kapalıyken saat gelirse kampanya server açılana kadar başlamaz (worker başlatmaz).
- **Ne olursa değiştiririz:** Birden çok server çalışırsa döngü olduğu gibi kalır (fonksiyon bir kez başlatır). Kampanyalar günler önce planlanırsa listenin saatinde yeniden kurulması ("o gün kurala uyan herkes") ayrı bir seçenek olarak düşünülür; bugün bilerek yok, çünkü onaylanan liste okunan listedir.
- **Koruyan:** `campaign/schedule_test.go`: `TestAnApprovalForALaterHourWritesNothingUntilThatHour`, `TestAnEmptyOrPastHourIsRefused`, `TestAnApprovalForLaterIsCheckedLikeOneForNow`, `TestAnApprovalForLaterCanBeTakenBackAndGivenAgain`, `TestWhileACampaignWaitsForItsHourNothingAboutItChanges`, `TestAnHourMissedByMoreThanAnHourSendsNothing`, `TestWhenNobodyIsLeftAtTheHourNothingIsSentAndTheCampaignSaysSo`, `TestTheSameMessageSentMeanwhileIsNotSentAgainAtTheHour`, `TestSeveralStartersStartACampaignOnce`, `TestAMomentTheBriefNamesIsProposedAndNotChosen`, `TestTheHourOfTheSendingDoesNotHoldTheCampaignOnTheAudienceStep`, `TestACampaignWithTwoTextsSentLaterGivesEverybodyTheTextOfTheirHalf`, `TestAStopAndAnHourDoNotStartACampaignASecondTime`, `TestWordsThatAreOnlyAMomentMakeTheApprovalAskWhen`; `campaign/when_test.go`: `TestWordsThatAreOnlyADayOrAnHour`; `e2e/tests/schedule.spec.ts`, `e2e/screen/schedule.spec.ts`; `campaign/when_test.go`; `web/schedule_test.go`: `TestASendingForALaterHourThroughTheAPI`. Hiçbiri gerçek saati beklemez.
