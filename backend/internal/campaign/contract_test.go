package campaign_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"campaign/internal/campaign"
)

// contract/api.json is the one example of the API that this test and the
// frontend's test both read. Each piece must decode into the Go type with no
// unknown key, and encode back to exactly the same JSON. A field renamed,
// added or dropped on one side only fails here or in the frontend's test.
func TestTheGoTypesMatchTheContract(t *testing.T) {
	file, err := os.ReadFile("../../../contract/api.json")
	if err != nil {
		t.Fatal(err)
	}
	var contract map[string]json.RawMessage
	if err := json.Unmarshal(file, &contract); err != nil {
		t.Fatal(err)
	}
	type newCampaign struct {
		Brief string `json:"brief"`
	}
	type created struct {
		ID int64 `json:"id"`
	}
	for key, value := range map[string]any{
		"campaign_statuses": &[]string{},
		"app":               &campaign.AppInfo{},
		"new_campaign":      &newCampaign{},
		"created":           &created{},
		"approval":          &campaign.Approval{},
		"seen":              &campaign.Seen{},
		"rebrief":           &campaign.Rebrief{},
		"draft":             &campaign.Draft{},
		"preview":           &campaign.Preview{},
		"failure":           &campaign.Failure{},
		"list":              &[]campaign.Summary{},
		"people":            &campaign.People{},
		"verdicts":          &[]campaign.Verdict{},
		"person_texts":      &campaign.PersonTexts{},
		"proof":             &campaign.Proof{},
		"campaign":          &campaign.View{},
		"proposal":          &campaign.View{},
		"said":              &campaign.Said{},
		"edit":              &campaign.Edit{},
		"accept":            &campaign.Edit{},
		"wish":              &campaign.Wish{},
		"ask_second":        &campaign.AskSecond{},
	} {
		decoder := json.NewDecoder(bytes.NewReader(contract[key]))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(value); err != nil {
			t.Errorf("%s: the contract does not fit the Go type: %v", key, err)
			continue
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var want, got any
		json.Unmarshal(contract[key], &want)
		json.Unmarshal(encoded, &got)
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%s: the Go type does not give back the contract\n got: %s\nwant: %s", key, encoded, contract[key])
		}
		delete(contract, key)
	}
	for key := range contract {
		t.Errorf("%s is in the contract but this test does not check it", key)
	}

	var statuses []string
	json.Unmarshal(file, &struct {
		Statuses *[]string `json:"campaign_statuses"`
	}{&statuses})
	if !reflect.DeepEqual(statuses, campaign.Statuses) {
		t.Errorf("campaign statuses: Go has %v, the contract has %v", campaign.Statuses, statuses)
	}
}
