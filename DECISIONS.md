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
