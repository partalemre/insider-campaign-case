# Case maili (24 Aralık 2026, 10.01). Adlar ve izleme bağlantıları çıkarıldı, kalan metin aynen.

Merhaba [aday],

Ön görüşmemiz için tekrar teşekkürler. 😊

Insider One olarak işe alım sürecimizde bir sonraki adıma geçiyoruz! AI
Software Engineer rolü için hazırladığımız Smart Campaign Composer

case'ini seninle paylaşmak istiyorum.
Case Hakkında

Senden, bir pazarlamacının doğal dille yazdığı kampanya isteğini Claude
kullanarak hedef kitle segmentine ve SMS/e-posta içeriklerine dönüştüren,
bu içerikleri kullanıcı onayına sunan, gönderim sürecini yöneten ve
sonuçların canlı olarak takip edilmesini sağlayan uçtan uca bir sistem
geliştirmeni bekliyoruz.

Bağlamı, fonksiyonel gereksinimleri ve teknik değerlendirme kriterlerinin
tamamını case içerisinde bulabilirsin.

Backend için Go veya PHP kullanmanı bekliyoruz. Frontend framework seçimini
ise sana bırakıyoruz.
Teslim Etmeni Beklediğimiz Çıktılar

- GitHub veya GitLab repository linki.
- docker compose up ile tek komutla kurulum (seed verisi ve mock provider
   dahil). Uygulama, .env dosyası oluşturmadan ayağa kalkmalı ve API key
   olmadığında mock LLM ile uçtan uca çalışmalı.
- make test ile çalıştırılabilir testler. Testler, bilgisayarda Docker
   dışında Go, Node, PHP, Python, Playwright vb. herhangi bir bağımlılık
   kurulu olmadan ve API key gerektirmeden çalışmalı ve geçmeli.
- README.md: Kurulum adımları, kısa bir mimari özeti ve yetiştiremediğin
   noktalar.
- DECISIONS.md: Önemli teknik kararların, değerlendirdiğin alternatifler
   ve tercih nedenlerin.
- Projeye özgü bir CLAUDE.md veya AGENTS.md dosyası (ayrıntıları 5.
   maddede bulabilirsin).
- ai-sessions/: AI ile gerçekleştirdiğin çalışma oturumlarının ham
   kayıtları (ayrıntıları aşağıda bulabilirsin).

Çalışmanı tamamladığında repository linkini bu e-postaya Reply All yaparak
iletebilirsin.

Repository'yi değerlendirme sürecimiz sonuçlanana kadar public tutmanı rica
ediyoruz. Değerlendirme sırasında repository'ye erişemememiz durumunda
teslimini inceleyemiyoruz.
------------------------------
Değerlendirmede Nelere Dikkat Ediyoruz?

Bu case ile yalnızca çalışan bir ürün ortaya çıkarıp çıkaramadığını değil,
bir mühendis olarak problemi nasıl ele aldığını, AI ile nasıl çalıştığını
ve geliştirdiğin çözümün teknik sorumluluğunu nasıl üstlendiğini de anlamak
istiyoruz.
1. AI Kullanımı ve Problem Çözme Yaklaşımın

Claude Code, Cursor ve benzeri AI araçlarını kullanmanı serbest bırakıyor,
hatta teşvik ediyoruz.

Ancak bizim için önemli olan yalnızca AI yardımıyla ne kadar kod ürettiğin
değil, aynı zamanda:

- Problemi AI'a nasıl aktardığın ve yapılandırdığın,
- AI'ı hangi aşamalarda ve nasıl yönlendirdiğin,
- Önerilen çözümleri sorgulaman ve alternatifleri değerlendirmen,
- AI tarafından üretilen kodu anlaman ve doğrulaman,
- Gerektiğinde hataları tespit ederek kendi teknik kararlarınla süreci
   ilerletmen.

Bu yaklaşımını oturum kayıtlarında da görebilmek istiyoruz.

AI'ın bir önerisini reddettiğin, bir diff'i inceleyerek hata bulduğun veya
kendi teknik kararınla yön değiştirdiğin anların kayıtlarda görünür
olmasını bekliyoruz.

Kodu oturum dışında, örneğin IDE üzerinde incelediysen, bulgularını oturuma
kendi cümlelerinle aktarman yeterli.

Testleri ve incelemeleri yalnızca AI'a yaptırmak, senin gerçekleştireceğin
doğrulamanın yerine geçmiyor.
2. Teknik Mimari ve Kararların

Yalnızca hangi teknolojileri kullandığına değil, neden tercih ettiğine de
bakıyoruz.

- Mimari tercihlerinin problemin ihtiyaçlarıyla uyumlu olması,
- Bileşenler arasındaki sorumlulukların net bir şekilde ayrılması,
- Güvenlik, ölçeklenebilirlik ve sürdürülebilirliğin düşünülmesi,
- Gereksiz karmaşıklık yaratmadan doğru teknik çözümlerin tercih edilmesi,
- Alternatif yaklaşımların ve trade-off'ların değerlendirilmesi.

DECISIONS.md dosyasında yalnızca ne yaptığını değil, neden o şekilde
yaptığını da görmek istiyoruz.

Daha büyük bir mimari veya case kapsamı dışında geliştirilen ek özellikler,
tek başına daha iyi bir değerlendirme anlamına gelmiyor. Çekirdek
gereksinimler eksikken eklenen ekstra özellikler artı puan getirmiyor.
3. Fonksiyonel Gereksinimler ve Güvenilirlik

Uygulamanın yalnızca ideal senaryoda (happy path) çalışmasını yeterli
görmüyoruz. Özellikle aşağıdaki konulara dikkat ediyoruz:

AI çıktısının güvenli işlenmesi:
Claude'un ürettiği segment kuralı backend'de doğrulanmalı ve hiçbir zaman
doğrudan SQL olarak çalıştırılmamalı. Brief'i güvenilmeyen kullanıcı
girdisi olarak ele almanı (prompt injection) ve bunu nasıl yönettiğini
açıklamanı bekliyoruz.

AI çıktısının doğruluğu:
Claude'un ürettiği kuralın ve içeriğin doğruluğunu nasıl ölçtüğünü göster.
Örneğin, örnek brief'lerden ve beklenen sonuçlardan oluşan küçük bir eval
seti hazırlayabilirsin.

İzinler:
İzni olmayan kullanıcıya ilgili kanal üzerinden mesaj gönderilmemeli.
Kullanıcının iznini kampanya onayından sonra geri çekmesi durumunda
sistemin nasıl davranacağını da düşünmelisin.

*Eşzamanlılık ve tekrar eden istekler:*
Aynı onay iki kez geldiğinde veya birden fazla worker çalıştığında aynı
kişiye aynı mesaj iki kez gönderilmemeli. Kanal başına saniyede 100 mesaj
sınırı, birden fazla worker çalışırken de korunmalı.

*Hata durumları ve retry:*
Mock provider zaman zaman hata, gecikme ve 429 yanıtı üretmeli. 429 yanıtı
bir Retry-After header'ı taşımalı ve retry stratejin bu header'a uymalı.
Header, saniye veya HTTP tarihi formatında gelebilir.

Provider'ın bir mesajı kabul ettiği ancak yanıt veremeden bağlantının
koptuğu senaryoyu da tasarımında değerlendirmelisin.

Uçtan uca kullanıcı deneyimi: Temel kullanıcı akışının eksiksiz ve
bütünlüklü bir şekilde çalışmasını bekliyoruz.

Burada önemli olan, yalnızca gereksinimleri karşılayan değil, beklenmeyen
durumlarda da kontrollü ve öngörülebilir şekilde davranan bir sistem
geliştirebilmen.
4. Test, Doğrulama ve Çalışan Ürün

Geliştirdiğin çözümün gerçekten çalıştığını gösterebilmen,
değerlendirmemizin önemli bir parçası.

- Temel akışların ve kritik senaryoların, yukarıdaki güvenilirlik
   maddeleri dahil olmak üzere test edilmesi,
- Olumlu ve olumsuz senaryoların değerlendirilmesi,
- make test komutunun temiz bir ortamda, Docker dışında ek geliştirme
   bağımlılıkları gerektirmeden çalışması ve testlerin geçmesi,
- Uygulamanın README'deki adımlar takip edilerek ek müdahale olmadan
   kurulabilmesi,
- Mock servislerle API key gerektirmeden test edilebilmesi,
- Frontend ve backend arasındaki akışın bütünlüklü çalışması.

Çözümün çalıştığını varsaymak yerine, bunu nasıl doğruladığını görmek
istiyoruz.

Uygulamayı gerçek Claude API'siyle denemen tamamen isteğe bağlı. Eğer
denediysen bunu README'de belirtmeni ve ilgili kanıtları (çıktılar, loglar
veya session kaydındaki ilgili bölüm gibi) eklemeni rica ediyoruz. Kanıtı
bulunmayan bir iddiayı doğrulayamıyoruz.
5. AI ile Geliştirmeye Uygun Proje Yapısı ve Dokümantasyon

Projenin yalnızca bugün çalışması değil, gelecekte başka bir geliştirici
veya AI coding agent tarafından kolayca anlaşılabilir ve geliştirilebilir
olması da bizim için değerli.

- Proje yapısının anlaşılır ve modüler olması,
- README ve teknik dokümantasyonun güncel ve doğru olması,
- Repository'de projeye özgü bir CLAUDE.md veya AGENTS.md dosyasının
   bulunması,
- Bu dosyanın komutları, mimariyi ve projeye özgü kuralları içermesi,
- Dosyanın repository'ye commit edilmesi ve .gitignore kapsamına
   alınmaması,
- Kullanıyorsan rules, skills ve hooks gibi yapılandırmaların projeyi
   gerçekten desteklemesi ve teslim anında güncel olması,
- Dokümantasyonda belirtilen komutların ve süreçlerin çalışıyor olması.

Bu dosyalardaki yanlış veya güncelliğini yitirmiş bir bilgi; örneğin
çalışmayan bir komut, yanlış bir dosya adı ya da artık geçerli olmayan bir
kural, dosyayı okuyan bir agent'ı yanlış yönlendireceği için
değerlendirmeyi olumsuz etkiler.

Az ve doğru dokümantasyonu, kapsamlı ancak güncelliğini yitirmiş
dokümantasyona tercih ediyoruz.
6. Kapsam ve Önceliklendirme

Her şeyi yetiştirmeni beklemiyoruz. Bonus özelliklerin tamamını geliştirmek
yerine, temel gereksinimleri doğru ve güvenilir şekilde tamamlamanı tercih
ediyoruz.

Zamanını yönetirken aşağıdaki yaklaşımı benimsemeni öneriyoruz:

- Öncelikle core akışa odaklan.
- Geliştirdiğin özellikleri uçtan uca tamamla.
- Yetiştiremediğin veya bilinçli olarak kapsam dışında bıraktığın
   noktaları README'de açıkça belirt.
- Bilinen sınırlamaları ve geliştirme fırsatlarını şeffaf bir şekilde
   paylaş.

Eksiklerini açıkça belirtmen tek başına puan kaybettirmez; ancak bilinen
bir eksiği gizlemek değerlendirmeyi olumsuz etkiler.

Bu nedenle teslimden önce README'deki sınırlamalar bölümünü silmemeni ve
güncel tutmanı rica ediyoruz.

Case içerisinde yer alan bonus maddeler, CI pipeline dahil olmak üzere,
tamamen isteğe bağlıdır. Bu özellikleri geliştirmemek puan kaybettirmez.
------------------------------
AI Session Kayıtları, Commit Geçmişi ve Araçlara Erişim

Case boyunca AI ile gerçekleştirdiğin tüm çalışma oturumlarının ham
kayıtlarını repository'deki ai-sessions/ klasörüne eklemeni bekliyoruz.

Claude Code

- Her oturumun ham .jsonl dosyasını ekle.
- Dosyaları ~/.claude/projects/<proje-klasörü>/ dizini altında, her oturum
   için ayrı bir dosya olarak bulabilirsin.
- /export çıktısı araç çıktılarını içermediği için tek başına yeterli
   değildir. Dilersen ham kayıtların yanında ayrıca paylaşabilirsin.

Claude.ai

- Gerçekleştirdiğin sohbetlerin paylaşım linklerini ekle.

Claude dışındaki araçlar (ChatGPT, Gemini, Cursor, Codex vb.)

- Hangi aracı, hangi amaçla kullandığını belirt.
- İlgili oturum kayıtlarını paylaşım linki veya export olarak ekle.
- Prompt'larını başka bir AI aracına hazırlattıysan bunu da açıkça belirt.
   Bu, kendi başına bir sorun değildir; gizlenmesi ise değerlendirmeyi olumsuz
   etkiler.

Session kayıtlarıyla ilgili dikkat etmeni istediğimiz noktalar:

- Özetlenmiş, yeniden yazılmış veya sonradan düzenlenmiş metinler yerine
   oturumun orijinal kaydını görmek istiyoruz.
- Teslimden önce API key'lerini, şifrelerini ve kişisel bilgilerini
   maskele. Bunun dışında konuşmanın kendisini silme veya özetleme.
- Bir oturumu paylaşamıyorsan nedenini ai-sessions/README.md dosyasında
   belirt.
- Kayıtlar repository içerisinde bulunmalı. Drive gibi harici depolama
   alanlarına yüklemek yerine dosyaları repository'ye commit et.
- Dosya boyutuyla ilgili bir sorun yaşarsan bizimle iletişime geçebilirsin.

Commit Geçmişi

Commit geçmişiyle ilgili de dikkat etmeni istediğimiz birkaç nokta
bulunuyor:

- Çalışmanı küçük ve anlamlı adımlarla commit et. Tüm çalışmanı tek
   seferde büyük bir commit olarak paylaşma.
- Commit geçmişini yeniden yazma. Squash, rebase ile geçmişi silme veya
   force push yapma.
- Son session kaydından sonra gerçekleştirdiğin değişikliklerin de bir
   session kaydı bulunmalı.

Bu kayıtları ne kadar AI kullandığını ölçmek için değil; problemleri nasıl
ele aldığını, AI'ın önerilerine nasıl yaklaştığını, hangi teknik kararları
aldığını ve çıktıları nasıl doğruladığını anlamak için inceliyoruz.

AI kullanımı konusunda herhangi bir sınırlamamız bulunmuyor. Ancak ortaya
çıkan çözümü anlamanı, açıklayabilmeni ve teknik olarak sahiplenebilmeni
bekliyoruz.
AI Araçlarına Erişim ve Fırsat Eşitliği

Bir de küçük ama bizim için oldukça önemli bir notumuz var. 😊

Eğer aktif bir Claude üyeliğin bulunmuyorsa lütfen bizimle paylaş. Birlikte
nasıl bir çözüm üretebileceğimize bakalım.

Bunun senin için bir blocker olmasını veya diğer adaylara kıyasla
dezavantaj yaratmasını istemeyiz.

Amacımız, herkesin case sürecine mümkün olduğunca eşit koşullarda
başlayabilmesini sağlamak.
------------------------------
Teslimden Önce Kontrol Listesi

Teslimini gerçekleştirmeden önce aşağıdaki maddeleri kontrol etmeni
öneriyoruz:

- Repository public ve temiz bir kopyada docker compose up komutu .env
   dosyası olmadan çalışıyor.
- make test komutu ek geliştirme bağımlılıkları ve API key gerektirmeden
   çalışıyor, testler geçiyor.
- README içerisinde kurulum adımları, mimari özeti ve bilinen sınırlamalar
   güncel.
- DECISIONS.md ve CLAUDE.md veya AGENTS.md dosyaları repository içerisinde
   bulunuyor ve mevcut kodla uyumlu.
- ai-sessions/ klasörü, son değişiklikler dahil olmak üzere tüm AI
   oturumlarının ham kayıtlarını içeriyor.
- Commit geçmişi küçük ve anlamlı adımlardan oluşuyor, yeniden yazılmamış.
- API key'leri, şifreler ve kişisel bilgiler maskelenmiş.

Sonraki Adımlar

Tesliminin ardından bir hafta içerisinde değerlendirmemizi tamamlayarak,
sonuç olumlu ya da olumsuz olsun, sana muhakkak geri dönüş yapacağız.

Olumlu ilerlememiz halinde, geliştirdiğin çözümü ve aldığın teknik
kararları birlikte değerlendireceğimiz 30 dakikalık bir review görüşmesi
planlayacağız.

Bu görüşmede özellikle mimari tercihlerini, AI ile çalışma yaklaşımını,
karşılaştığın teknik problemleri ve bunları nasıl çözdüğünü konuşacağız.

Case kapsamında netleştirmek istediğin herhangi bir konu olursa, teknik bir
sorunla karşılaşırsan veya ek süreye ihtiyaç duyarsan bu e-postaya Reply
All yaparak bana ve [işe alım ekibi]'a ulaşabilirsin. Mümkün olduğunca hızlı dönüş
sağlamaya çalışacağız.

Bu süreçte yalnızca ortaya çıkardığın ürünü değil, düşünme biçimini ve
problem çözme yaklaşımını da keşfetmek için heyecanlıyız.

Şimdiden kolay gelsin, başarılar! 🚀

Gömülü case linkine erişememen durumunda aşağıdaki bağlantıyı
kullanabilirsin:

https://claude.ai/artifact/Vdtq1yNTx4buTo9A1jTvmj

Sevgiler,
