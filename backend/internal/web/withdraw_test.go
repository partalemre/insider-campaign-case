package web_test

import (
	"context"
	"net/http"
	"testing"
)

// A customer takes a consent back, as a link in an e-mail or an answer to an
// SMS would. It is written down as a refusal; asking twice changes nothing;
// somebody or something that does not exist is not found.
func TestAConsentIsWithdrawnThroughTheAPI(t *testing.T) {
	handler, pool := api(t, true)
	status := func() (s string) {
		pool.QueryRow(context.Background(), "SELECT status FROM consents WHERE customer_id = 1 AND channel = 'sms'").Scan(&s)
		return s
	}
	if status() != "granted" {
		t.Fatalf("before: the consent is %q", status())
	}
	for range 2 {
		if answer := post(handler, "/api/people/1/consents/sms/withdraw", "", nil); answer.Code != http.StatusNoContent {
			t.Fatalf("withdrawing: %d %s, want 204", answer.Code, answer.Body)
		}
	}
	if status() != "refused" {
		t.Errorf("after: the consent is %q, want refused", status())
	}
	// Somebody who never said yes (the third witness) has said no now.
	if answer := post(handler, "/api/people/3/consents/email/withdraw", "", nil); answer.Code != http.StatusNoContent {
		t.Errorf("withdrawing a consent that was never given: %d", answer.Code)
	}
	var refused int
	pool.QueryRow(context.Background(), "SELECT count(*) FROM consents WHERE customer_id = 3 AND channel = 'email' AND status = 'refused'").Scan(&refused)
	if refused != 1 {
		t.Error("the refusal of somebody with no consent on record was not written down")
	}
	for _, path := range []string{"/api/people/999999/consents/sms/withdraw", "/api/people/1/consents/fax/withdraw", "/api/people/x/consents/sms/withdraw"} {
		if answer := post(handler, path, "", nil); answer.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, answer.Code)
		}
	}
}
