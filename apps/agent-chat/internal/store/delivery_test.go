package store

import "testing"

func TestDeliveryReviewerFallback(t *testing.T) {
	raw := []byte(`{"departments":[{"id":"D1","lead":"supervisor"}],"jobs":[
 {"id":"T1","department":"D1","state":"review","worker":"engineer","version":4},
 {"id":"T2","department":"D1","state":"review","worker":"supervisor","reviewer":"director","version":2},
 {"id":"T3","department":"D1","state":"queued","version":2}]}`)
	for id, expected := range map[string]string{"T1": "supervisor", "T2": "director", "T3": ""} {
		job, err := lookupJob(raw, id)
		if err != nil || job.Reviewer != expected {
			t.Fatalf("%s reviewer %s want %s err %v", id, job.Reviewer, expected, err)
		}
	}
}
