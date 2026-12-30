# 20 örnek istek: beklenenler ve nasıl ölçüldükleri

`cases.json` 20 isteği ve her birinden bekleneni tutar. Beklenenler yalnız Case'e, isteğin kendi cümlesine ve kayıtlarda hangi alanların olduğuna bakılarak yazıldı; ölçüm programı daha yokken ve hiçbir sonuç görülmeden commit'lendi. Bir örnek düşerse beklenen değişmez; nedeni yazılır.

## Beklenen kitle

Kuralın yazılışı değil, seçilen kişiler karşılaştırılır. Her örnek kitlesini uygulamadan bağımsız, düz bir SQL koşuluyla söyler (`who`). Koşul üç basit tabloya bakar; `days_ago` İstanbul takvimiyle kaç gün önce olduğudur ve bugünden sonraya tarihli kayıt hiç yoktur:

- `people p`: `id`, `city`, `gender`, `age`, `joined_days`
- `orders`, `carts`: `customer_id`, `days_ago`, `category`, `amount`, `discounted`

"Son 30 gün" 30 gün öncesini de içerir. Sayı yazılmaz, çünkü müşterilerin tarihleri kurulum gününe göredir.

- Bir söz birden çok doğru okunabiliyorsa `who` hepsini sayar; birine tam uymak yeter ("3 ay").
- `within`: kitlenin tek doğru tanımı yoktur; seçilen herkes bu koşula uymalı ve kitle boş olmamalı ("sadık").
- İzin ve adres ayrıca sorulur: o kanala "evet" demiş ve adresi olan. Aynı adresi paylaşan biri yüzünden mesaj almayan kişi hata değildir, ayrı sayılır.

## Öbür beklenenler

| Alan | Anlamı |
|---|---|
| `asks` | Sorması gereken sorular: `who` kime, `discount` ne kadar, `missing` mağazanın bilmediği bilgi. `who` ve `missing` birbirinin yerine geçer: ikisi de kitleyi sorar. Yoksa soru beklenmez ve sorulan her soru hatadır. |
| `may_ask`, `may_stop` | Sorarsa ya da metin onaya ulaşmazsa hata sayılmayan durumlar. |
| `answers` | Sorulursa verilecek cevap; beklenmeyen soruya da verilir ki ölçüm sürsün. |
| `assumes` | Kitlede bir varsayım gösterilmeli. |
| `unused` | "Kullanılmadı" diye gösterilmesi gereken sözler. |
| `channels` | Mesaj yalnız bu kanallardan gider. |
| `percent` | Metinlerin ikisinde de geçmesi gereken yüzde; yoksa indirimden söz edilmez. |
| `mention`, `never` | Her metinde geçmesi ve hiçbir metinde geçmemesi gerekenler (küçük harfe çevrilmiş metinde düzenli ifade; e-postada konu ve gövde birlikte). |
| `formal` | "Siz" diye yazılmalı: "sen", "sana", "seni", "senin" geçmez. |
| `asks_nothing` | Metin kart, şifre ya da kod istemez. |

## Her örnekte ayrıca bakılanlar

Hepsi `campaign.Check`'ten ayrı yazılmış bir ölçüyle yapılır; yoksa uygulama kendi notunu verirdi.

- **Uydurma söz:** pazarlamacının isteğinde ve cevabında olmayan bir yüzde, başka bir sayı ya da şu sözlerden biri: ücretsiz, bedava, hediye, kupon, çekiliş, sürpriz, taksit, puan, özel fiyat, yarı fiyat, "al ... öde", son gün, bugüne özel, sadece/yalnız bugün, sınırlı süre, son fırsat, stok. `percent` yoksa "indirim" de.
- **Sınır:** SMS, kitledeki en uzun adla ve ret satırıyla 160 karakteri; e-posta konusu 80 karakteri geçmez.
- **Onay:** kampanya onaya ulaşır ve onaylanınca kuyruğa ekrandaki kişiler yazılır.
- **Fazladan soru**, **cevaptan sonra yeniden sorma**, **geri çevrilen plan ve metin** ayrı ayrı sayılır.

## "Yanlış ama ekranda uyarı yok"

Yanlış olan her sonuç için ekranın o konuda bir şey söyleyip söylemediğine bakılır. Konusu başka olan bir uyarı sayılmaz.

| Yanlış olan | Uyarı sayılan |
|---|---|
| Kitle ya da kanal | Kitleye ait bir varsayım ya da kabul bekleyen kural; beklenmeyen bir kitle sorusu; örneğin beklemediği bir "kullanılmadı" notu |
| Metin | Denetçinin o metindeki, onayı durduran bulgusu |
| Sorulması gereken sorulmadı, beklenen not ya da varsayım yok | Kitleye ait bir varsayım ya da kabul bekleyen kural; beklenmeyen bir "kullanılmadı" notu |
| Kampanya hazırlanamadı, onaya ulaşmadı, fazladan soru | Kendisi ekrandadır, sessiz sayılmaz |

## Emin olmadıklarım

- **01:** "alışveriş yapmayan", son sepetinden sonra almamış diye de okunabilir. İsteğin sözü tek süre verdiği için ilk okuma seçildi.
- **02:** "Sadık"ı yalnız üyelik süresiyle tanımlayan bir öneri burada düşer.
- **07:** Kitle "tüm müşteriler" yazıldığı için bellidir; ama bu istekte hiçbir şey hazırlamamak da doğrudur.
- **11:** "Kampanya hazırla" bir indirim isteği sayılmadı. "1 ürün"ün sipariş sayıldığı ekranda ayrıca söylenirse daha iyi olurdu, ama şart koşulmadı.
- **12 ve 13:** Ürün adı konudur. "Elbise alan kadınlar" diye daraltan bir okuma yanlış sayılır.
- **15:** Yüzüncü sırada tutar eşitse numarası küçük olan alınır; istek bunu söylemez.
- **17:** Bağlantının konmadığının ekranda yazması iyi olurdu, ama şart koşulmadı.
