---
name: verify
description: Start the Smart Campaign Composer and try the whole flow by hand, from the brief to "done", and compare the screen with the provider's ledger. Use after a change to the flow, before saying it works.
---

# Try the whole flow by hand

Every command here was run as written on 30 December 2026. The steps of
sections 2 and 4 were gone through again that day on the screen in five
steps, in a project of another name and on another port (`cc-work`, 8093),
because `cc-dev` was still running the older build. Steps 5 to 8 of section 2
and section 3 were gone through once more on 31 December 2026 (`cc-m1`,
8096), after the approval was rebuilt. If one stops working, fix this file
in the commit that broke it.

If port 8080 is taken (on the owner's machine it is), use 8090 as below, and
a project name of your own so that no other running copy is touched.

## 1. Start

```
LLM_MOCK=1 PROVIDER_FAULTS=off APP_PORT=8090 docker compose -p cc-dev up --build --detach --wait
```

`PROVIDER_FAULTS=off` because the mock provider otherwise fails now and
then by itself (an error, a 429, no answer), as `docker compose up` runs
it: every message is still sent once, but a key may come to the provider
again, and the numbers of section 3 are those of a provider that does not
fail. (Run on 31 December on port 8097 as the project `cc-send-verify`.)

`LLM_MOCK=1` because a `.env` with a key of the Claude API may lie in the
folder: without it every campaign you try here would cost money.

It returns when all five services are healthy. Then:

```
curl -s http://localhost:8090/readyz
curl -s http://localhost:8090/api/app
```

Expect `{"status":"ready"}` and `{"writer":"mock-llm"}`.

## 2. The flow, in a real browser

Open http://localhost:8090/ and:

1. Under the product's name it says who writes the texts: "Claude bağlı
   değil. Metinler hazır kalıplardan yazılıyor." The pane on the right says
   "5.000 müşterin var" over 5,000 dots.
2. Click the first sentence under "Bir örnekle başla", then "Hazırla". (The
   second, "En çok alışveriş yapan ilk 100 müşterimize…", shows 100 people,
   "Dönemi yazmadın, son 1 yılı aldım." with "Son 30 gün" and "Son 90 gün"
   to tap, and asks "İndirim ne kadar olsun?" with "%10", "%15", "%20". A
   brief that does not say who, such as "Hafta sonuna özel %20 indirim.",
   asks "Bu mesaj kime gitsin?"; a tap on "Herkese" gives 5.000 people on
   the same campaign.)
3. The address becomes `#/kampanya/N/kitle`. The plan comes a phrase at a
   time, in three seconds at most: a phrase is filled in, its row opens,
   the dots thin out; a click ends it at once. The heading ends on "Bu
   kişileri mi kastettin?". With the seed of the repository the sample brief leaves
   1.927, then 1.333, then 426 people, on the day of the installation only
   (see below).
4. Move the pointer over a dot, click one, or focus the dots and press an
   arrow key: its neighbourhood grows as under a lens, its name stands by
   it, and the strip under the dots says who the person is. The first dot
   is "Ece", with a tick on each of the three rules and "Seçildi".
   "Elenenleri göster" brings back all 5,000; the dot of "Oğuz" (the fourth
   after the 426 who fit) has a tick on the cart rule and a cross on "Son
   siparişini 12 gün önce verdi" and on "Şehri Ankara". "Bırak" or Escape
   lets a person go.
5. The campaign waits here, and a reload opens this step again. "Mesajlara
   geç" starts the texts: "Mesajlar yazılıyor", the SMS growing in a phone,
   then the e-mail in an inbox, then "Mesajları oku". Under each text
   stands the way out that code adds ("Ret için RET yaz 0000'a gönder.").
   The dots are in four groups: 193, 102, 85 and 46. A dot chosen here shows both texts with that
   person's name; for "Mert", the first blue dot, the SMS is faint and
   "Mert SMS almayacak: izin vermemiş." stands under it.
   "Metni düzenle" opens a text: type another one and "Önizle" shows it for
   "Adı kayıtlı biri" and "Adı kayıtlı olmayan biri", with what the check
   says of it. While it is not stored "Son kontrole geç" is closed
   ("Kaydetmediğin bir metin var…"); go to another step and come back, the
   text is still in the box. "Vazgeç" drops it.
6. "Son kontrole geç": 426 people, 295 SMS, 278 e-mails, 46 people who get
   nothing, and "4 kişiye SMS ayrıca gitmeyecek": they said yes and share
   a phone number with another customer. Under "Liste" stands since when
   the list of recipients is frozen, and beside the button "295 SMS ve 278
   e-posta gidecek". Reload the page: the same step, the same numbers.
7. Click "573 mesajı gönder". The step ends on "Gönderim bitti" with
   295 / 295 and 278 / 278, and the steps at the top all open again.
8. The same brief once more, up to the approval: the mock writes the same
   two texts, so the step says "Bu listeden 295 kişi aynı SMS'i, 278 kişi
   aynı e-postayı başka bir kampanyayla daha önce aldı; en son bugün."
   Nothing is chosen and the button is closed ("Önce seç…"). "Onlara
   gönderme" is closed too, with the reason: everybody had it. Choose "Yine
   de gönder" and send: "Gönderim bitti" again. (Tried with one consent
   withdrawn in the database between the list and the click: 294 / 294
   SMS, and "1 kişiye SMS gitmedi: iznini geri çekti." on the last step.)

## 3. The provider's own count

N is the number in the address of the campaign:

```
curl -s "http://localhost:8090/ledger.json?tag=N"
```

Expect `accepted` 573, `sms` 295, `email` 278, `keys` 573, `repeated_keys` 0:
the numbers of the screen, and no key twice. http://localhost:8090/ledger is
the same as a page.

426, 295, 278 and 573 are true only on the day the database was first
installed (the day its volume was created, by the calendar of Istanbul). The
seed writes every event a fixed number of days before that day, and "the
last 30 days" is counted from today, so on a later day other people match.
What must hold on any day: the ledger's numbers are the numbers the screen
showed at the approval, and `repeated_keys` is 0.

## 4. Without the worker

```
docker compose -p cc-dev stop worker
```

Take a new campaign to the approval and send it (for a brief that was sent
before, choose "Yine de gönder" first, step 8): the last step stays on
"Mesajlar gidiyor" with "0 / 295 gönderildi" and "Sırada: 295" (278 for the
e-mail), every dot is faint, and with the first dot chosen the strip says
"SMS: Sırada" and "E-posta: Sırada".

```
docker compose -p cc-dev start worker
```

Within seconds the step says "Gönderim bitti", the dots are filled and the
ledger has grown by the number of the campaign's messages (577 on the day
of the installation).

## 5. The tests

```
make test
```

It runs in a Compose project of its own on a free port and leaves the app
started above alone. The last line starts with `PASSED:` or `FAILED:`.

After a change to code that runs concurrently, also:

```
make race
```

The backend tests again, with the race detector on. It has its own Compose
project too, and ends with `PASSED: backend-race` or `FAILED:`.

## Not in this file

Stopping and removing the `cc-dev` project was not run, so it is not written
here. Removing its volumes deletes data: ask the owner first.
