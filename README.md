# Smart Campaign Composer

Insider One'ın AI Software Engineer case'i için hazırlanan uygulama. Hedef: pazarlamacının doğal dille yazdığı kampanya isteğini kitleye ve mesajlara çevirmek, onaya sunmak, gönderip durumunu canlı göstermek. Case metni ve mail `case/` klasöründe, gereksinimlerin tamamı kaynak satırlarıyla `docs/requirements.md` dosyasında.

Şu an yalnız iskelet var: database, sunucu, iki health check ve sunucunun durumunu gösteren tek bir sayfa. Ürün özellikleri henüz yok; ayrıntısı aşağıda "Sınırlamalar" bölümünde.

## Kurulum

Yalnız Docker gerekir. `.env` dosyası gerekmez.

```bash
docker compose up
```

Sayfa http://localhost:8080 adresinde açılır ve yalnız bu bilgisayardan erişilebilir. Sayfa, sunucuya birkaç saniyede bir sorar ve aldığı cevabı gösterir: hazır, database'e ulaşılamıyor ya da sunucudan cevap yok.

- `http://localhost:8080/healthz`: program çalışıyor mu.
- `http://localhost:8080/readyz`: program database'e ulaşabiliyor mu. En çok 2 saniyede cevap verir; ulaşamıyorsa 503 döner.

Port doluysa başka bir portla açın:

```bash
APP_PORT=8090 docker compose up
```

Kalıcı olsun isterseniz `.env.example` dosyasını `.env` adıyla kopyalayıp içindeki değeri değiştirin.

## Testler

```bash
make test
```

Yalnız make ve Docker gerekir; bilgisayarda Go, Node ya da başka bir araç kurulu olması gerekmez, API key de gerekmez. `Makefile` ayrıca macOS ve Linux'ta hazır gelen `sh`, `grep`, `cut` ve `cksum` komutlarını kullanır. Testler kendi Compose projesinde ve rastgele bir portta çalışır; açık duran uygulamaya ve database'ine dokunmaz.

`make test` sırasıyla şunları yapar:

1. İmajları derler.
2. `docker compose up` ile açılan aynı `compose.yaml`'ı açar ve servislerin sağlıklı olmasını bekler.
3. Sunucu portunun yalnız `127.0.0.1`'e bağlı olduğunu, database portunun hiç açılmadığını ve sunucunun root olmayan kullanıcıyla çalıştığını kontrol eder.
4. Backend testlerini gerçek database'e karşı koşar (`gofmt`, `go vet`, `go test -race`).
5. Frontend'in type kontrolünü ve testlerini koşar (`vue-tsc`, `vitest`).
6. Browser testlerini gerçek bir Chromium ile, açtığı sunucuya karşı koşar (Playwright). "Database'e ulaşılamıyor" durumu için database adresi boş bir yeri gösteren ikinci bir sunucu açar; cevap taklit edilmez.
7. Açtığı her şeyi kapatır ve siler. Bir adım düşerse `make test` de düşer; silmeden önce her servisin durumunu ve son 20 log satırını yazar, böylece neden düştüğü kaybolmaz.

## CI

Her branch'e yapılan her push'ta GitHub Actions iki ayrı iş koşar (`.github/workflows/ci.yml`), her seferinde temiz bir makinede:

- **`make test`**: yukarıdaki adımların tamamı.
- **`.env` olmadan `docker compose up`**: `.env` dosyası ve API key yokken uygulamayı açar, servisler sağlıklı olana kadar bekler, sonra 8080 portundan `/healthz`, `/readyz` ve sayfayı ister.

İki iş birbirine bağlı değildir; biri düşse de öbürü koşar. Hiçbir secret kullanılmaz ve işlerin repo'ya yalnız okuma izni vardır. Bilerek cache kullanılmaz: her koşu imajları baştan indirir ve derler, yani temiz bir makinedeki ilk koşudur. `make test`'in süresi orada ölçülür ve 5 dakikayı geçerse `make test` işi düşer. Bu, GitHub'ın makinesindeki ve ağındaki süredir; daha yavaş bir bağlantıda ilk koşu daha uzun sürer.

## Mimari

- `backend/`: Go ile yazılmış sunucu. `cmd/server` programı başlatır, `internal/web` HTTP adreslerini tutar. Aynı program derlenmiş sayfayı da sunar; ayrı bir web sunucusu yoktur.
- `frontend/`: Vue ve TypeScript ile yazılmış sayfa. `src/readiness.ts` sunucunun cevabını sayfanın gösterdiği duruma çevirir.
- `e2e/`: browser testleri.
- `compose.yaml`: iki servis. `db` PostgreSQL 18, `server` uygulamanın kendisi.
- `compose.test.yaml`: yalnız `make test` kullanır; `compose.yaml`'ın üstüne test servislerini ekler, hiçbir şeyi değiştirmez.
- `.github/workflows/ci.yml`: CI'ın iki işi.
- `Dockerfile`: tek dosya; uygulamanın ve test gruplarının imajlarını aşama aşama üretir.
- `.gitattributes`: metin dosyaları her bilgisayara aynı satır sonuyla (LF) iner; Windows'ta indirilen kopyada da script'ler container içinde çalışır. `ai-sessions/` altındaki dosyalara dokunulmaz.

Kararlar ve nedenleri `DECISIONS.md` dosyasında.

## Sınırlamalar

- Ürün özelliklerinin hiçbiri henüz yok: kitle çıkarma, mesaj üretme, onay, gönderim, canlı takip, mock provider ve seed verisi.
- Ekranda yalnız sunucunun durumu var.
- Çöken servis kendiliğinden geri gelir, ama donup kalan (çıkmayan) bir program yeniden başlatılmaz.
- Aynı klasörde aynı anda iki `make test` çalıştırılırsa ikisi aynı test projesini kullanır ve birbirini bozar. Bir koşu bitmeden aynı klasörde ikincisini başlatmayın. Farklı klasörlerdeki koşular birbirini etkilemez.
- Aynı adlı iki klasörden (farklı üst klasörlerde) `docker compose up` çalıştırılırsa ikisi aynı Compose projesini paylaşır. Ayırmak için birinde `COMPOSE_PROJECT_NAME=baska-ad docker compose up` kullanın. Farklı adlı klasörlerde ve `make test`'te bu sorun yoktur.
