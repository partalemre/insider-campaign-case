package mockllm

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// secondLine is the line of the system prompt that asks for a second version.
const secondLine = "\nTask: second\n"

// The sentences of the mock's texts said another way. The promise stands
// between them and is not touched.
var otherWords = strings.NewReplacer(
	"sepetindeki ürünler seni bekliyor.", "sepetin hâlâ dolu.", "Sepetine eklediğin ürünler seni bekliyor.", "Sepetin hâlâ dolu.",
	"sepetindeki ürünler sizi bekliyor.", "sepetiniz hâlâ dolu.", "sepetinizdeki ürünler sizi bekliyor.", "sepetiniz hâlâ dolu.", "Sepetinize eklediğiniz ürünler sizi bekliyor.", "Sepetiniz hâlâ dolu.",
	"Alışverişini tamamlarsan", "Şimdi tamamla,", "Alışverişinizi tamamlarsanız", "Şimdi tamamlayın,",
	"Alışverişini tamamlamak için sepetine göz at.", "Kaldığın yerden devam et.", "Alışverişinizi tamamlamak için sepetinize göz atın.", "Kaldığınız yerden devam edin.",
	"mağazamızda seni bekleyen yenilikler var.", "mağazamıza yeni ürünler geldi.", "Mağazamızda seni bekleyen yenilikler var.", "Mağazamıza yeni ürünler geldi.",
	"mağazamızda sizi bekleyen yenilikler var.", "mağazamıza yeni ürünler geldi.", "Mağazamızda sizi bekleyen yenilikler var.", "Mağazamıza yeni ürünler geldi.",
	"seni bekliyor.", "senin için hazır.", "sizi bekliyor.", "sizin için hazır.",
	"Sepetindeki ürünler için", "Sepetin için", "Sepetinizdeki ürünler için", "Sepetiniz için",
	"İyi alışverişler!", "Görüşmek üzere!")

// second answers with another version of the text that stands before the
// last question. An SMS that no longer fits says less.
func second(channel string, req request) any {
	text := emailText{}
	if len(req.Messages) > 1 {
		json.Unmarshal([]byte(req.Messages[1].Content), &text)
	}
	was := text.Body
	text.Subject, text.Body = otherWords.Replace(text.Subject), otherWords.Replace(text.Body)
	if text.Body == was {
		// None of its own sentences: at least another greeting.
		text.Body = strings.NewReplacer("Merhaba", "Selam", "Selam", "Merhaba").Replace(text.Body)
	}
	if channel == "sms" {
		if utf8.RuneCountInString(text.Body) > smsRoom {
			text.Body = shortened(text.Body)
		}
		return smsText{Body: text.Body}
	}
	return text
}
