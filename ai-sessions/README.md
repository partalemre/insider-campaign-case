# AI oturum kayıtları

Bu klasörde uygulamayı yazan bütün AI oturumlarının ham kayıtları var. Yalnız anahtar, ad, e-posta, hesap kimliği, bilgisayardaki kişisel klasör adları, kişisel araçların listesi ve kendi genel ayar dosyam maskelendi (`[MASKED:…]`). Hiçbir satır silinmedi ya da özetlenmedi. Oturumların diske ayrı dosya olarak yazdığı ekran görüntüleri ve bir PDF eklenmedi; modele gösterilen görüntüler kayıtların içinde duruyor.

## Araçlar ve ne için kullanıldıkları

| Araç | Ne için | Kayıt |
|---|---|---|
| Claude Code | Uygulamanın tamamı: kod, testler, belgeler | `records/` (her oturum ayrı `.jsonl`, alt ajanlar kendi klasöründe) |
| Codex | Üç bağımsız inceleme: bitmemiş sürüm, sonra onay ve gönderim, en son teslimden önce bütün uygulama; kod yazmadı | `other-tools/codex-1.jsonl`, `codex-2.jsonl`, `codex-3.jsonl` (alt ajanları `codex-3-agent-*.jsonl`) |
| Antigravity (Gemini) | Üç ayrı inceleme: bitmemiş sürüm, sonra teslimden önceki hal, en son tarayıcıda bütün uygulama; kod yazmadı | `other-tools/antigravity-1.jsonl`, `antigravity-2.jsonl`, `antigravity-3.jsonl` (alt ajanları `antigravity-3-agent-*.jsonl`) |
| Claude Code, hazırlık oturumu | Aşağıda | Paylaşılmadı, nedeni aşağıda |

İncelemelerin bulguları ve her birine ne yapıldığı: `docs/review-findings.md`.

### Claude Code oturumları

| Kayıt | Oturum | Tarih | Ne yaptı |
|---|---|---|---|
| `0c156225` | yazılım mühendisliği | 29–30 Aralık | Kurulum, CI, örnek müşteriler, istekten gönderime uçtan uca ilk dilim, iki mock servis |
| `aef4024d` | İşe alım Case devamı | 30 Aralık | Beş adımlı ekran, kitle sayımı, metinlerin akışı ve denetimi, önerilen varsayımlar, 20 örnekle doğruluk ölçümü |
| `d1fcd9be` | Onay aşaması | 31 Aralık | Onay, donmuş liste, denetçi bulguları, kötü model testi, ileri saate gönderim |
| `34bcf70e` | Gönderim işçi ve sağlayıcı hataları | 31 Aralık | Worker, hız sınırı, arızalar, canlı ekran, durdurma, kanıt kartı |
| `0fa498c8` | Harita ve kişiler | 31 Aralık | Harita, nokta başına kişi bilgisi, belgelerin son hali |
| `aba70e2d` | Mesaj metni ekranı | 31 Aralık | "Ne değişsin?", A/B, görünüşün son geçişi, parçaların birleştirilmesi |

Son oturum kaydı, bu klasörü ekleyen commit'ten hemen önce alındı. O commit'te uygulama kodu değişmedi.

## Prompt'ları kim yazdı?

Kayıtlardaki uzun mesajların çoğunun taslağını ayrı bir Claude oturumu ("hazırlık oturumu") hazırladı; ne istediğimi orada konuştum, taslakları okuyup kendim gönderdim. 31 Aralık sabaha karşı eksik adımları tamamlama işini ona verdim: o andan sonra Claude oturumlarına mesajları doğrudan kendisi gönderdi, işleri aralarında böldü ve bulguların hangisinin düzeltileceğine karar verdi. Kayıtlarda bu mesajlar "Hazırlık oturumundan" diye başlar.

Hazırlık oturumu ayrıca kodu ayrı kopyalarda deneyip hata aradı, Codex ve Antigravity'yi başlattı, bana kodu anlattı. Uygulama kodunu yazmadı.

## Paylaşılmayan kayıtlar

- **Hazırlık oturumu:** Case'le ilgisi olmayan özel konuşmalarımı ve başka projelerimi de içeriyor. Bunlar maskelenince geriye okunabilir bir kayıt kalmıyor.
- **Demo:** Case'i önce baştan sona Claude Code'a yaptırıp ne bekleyeceğimi gördüm. Bu repo o koddan değil, sıfırdan yazıldı; demo aynı hazırlık oturumundan yönetildi.
- **Herkese açık çözümlerin incelemesi:** kayıtta başka adayların adları geçiyor. Kod alınmadı; alınan fikirler `DECISIONS.md`'de yazıyor.
- **Yarıda bırakılan bir Codex koşusu:** başlarken kişisel genel ayarlarım kayda girdiği için durduruldu ve temiz ayarla yeniden başlatıldı.
