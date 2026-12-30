---
name: verify
description: Start the Smart Campaign Composer and try the whole flow by hand, from the brief to "done", and compare the screen with the provider's ledger. Use after a change to the flow, before saying it works.
---

# Try the whole flow by hand

Every command here was run as written on 30 December 2026. If one stops
working, fix this file in the commit that broke it.

If port 8080 is taken (on the owner's machine it is), use 8090 as below, and
a project name of your own so that no other running copy is touched.

## 1. Start

```
APP_PORT=8090 docker compose -p cc-dev up --build --detach --wait
```

It returns when all five services are healthy. Then:

```
curl -s http://localhost:8090/readyz
curl -s http://localhost:8090/api/app
```

Expect `{"status":"ready"}` and `{"writer":"mock-llm"}`.

## 2. The flow, in a real browser

Open http://localhost:8090/ and:

1. The bar says who writes the texts: "Claude bağlı değil. Metinler hazır
   kalıplardan yazılıyor."
2. Click "Bu örneği isteğe yaz", then "Kitleyi ve mesajları hazırla".
3. The address becomes `#/kampanya/N`. The dark block goes through "Mesajlar
   yazılıyor" to "Onayını bekliyor"; the SMS and then the e-mail grow word by
   word. With the seed of the repository the sample brief gives 426 people,
   299 SMS and 278 e-mails.
4. Reload the page: the same campaign, the same numbers.
5. Click "Onayla ve gönder". The block ends on "Gönderim tamamlandı." with
   299 / 299 and 278 / 278.

## 3. The provider's own count

N is the number in the address of the campaign:

```
curl -s "http://localhost:8090/ledger.json?tag=N"
```

Expect `accepted` 577, `sms` 299, `email` 278, `keys` 577, `repeated_keys` 0:
the numbers of the screen, and no key twice. http://localhost:8090/ledger is
the same as a page.

## 4. Without the worker

```
docker compose -p cc-dev stop worker
```

Approve a new campaign: it stays on "Gönderiliyor" with everything "Sırada".

```
docker compose -p cc-dev start worker
```

Within seconds the campaign is done and the ledger has grown by 577.

## 5. The tests

```
make test
```

It runs in a Compose project of its own on a free port and leaves the app
started above alone. The last line starts with `PASSED:` or `FAILED:`.

## Not in this file

Stopping and removing the `cc-dev` project was not run, so it is not written
here. Removing its volumes deletes data: ask the owner first.
