package domain

import (
	"strings"
	"testing"
)

func TestDeliveryStepsRespectStructureAndPreserveRepeatedChecks(t *testing.T) {
	note := "Private notes\r\n- [ ] Draft\r\n  1. [ ] Verify index\r\n  2) [X] Old step\r\n~~~go\n[ ] example\n~~~\n" +
		"[x] Finished\n  * [ ] Ignore child\n[ ] Publish\n\t[ ] Verify index\n\t[ ] Ship"
	steps, structured := DeliverySteps(note)
	if !structured || len(steps) != 3 || steps[0].Line != 3 || steps[1].Line != 11 || steps[2].Repeated ||
		!steps[0].Repeated || !steps[1].Repeated || steps[0].Parents[0] != "Draft" || steps[1].Parents[0] != "Publish" || steps[2].Title != "Ship" {
		t.Fatalf("steps: %+v", steps)
	}
}

func TestDeliveryStepsSkipIndentedExamplesButKeepRealChildren(t *testing.T) {
	for _, note := range []string{
		"- [ ] Story\r\n    ```text\r\n    [ ] Example\r\n    ```\r\n  - [ ] Real leaf",
		"- [ ] Story\n\t~~~text\n\t[ ] Example\n\t~~~~\n\t[ ] Real leaf",
		"- [ ] Story\n    ````\n    ```\n    ~~~~\n    ```` text\n    [ ] Example\n    ````\n    [ ] Real leaf",
		"- [ ] Story\n```\n    ```\n    [ ] Example\n```\n  [ ] Real leaf",
	} {
		steps, _ := DeliverySteps(note)
		if len(steps) != 1 || steps[0].Title != "Real leaf" || steps[0].Line != strings.Count(note, "\n")+1 ||
			len(steps[0].Parents) != 1 || steps[0].Parents[0] != "Story" {
			t.Fatalf("unexpected steps for %q: %+v", note, steps)
		}
	}
}

func TestDeliveryStepsDistinguishPlainNotesAndCompletedLists(t *testing.T) {
	for _, s := range []string{"Discussion only", "\x60\x60\x60txt\n[ ] Ignore this\n\x60\x60\x60", "~~~\n[ ] Still fenced"} {
		if steps, checked := DeliverySteps(s); checked || len(steps) != 0 {
			t.Fatalf("not a checklist: %+v", steps)
		}
	}
	if steps, structured := DeliverySteps("[x] Checked\n[X] Done"); !structured || len(steps) != 0 {
		t.Fatal("completed item suggested")
	}
	steps, _ := DeliverySteps("[ ] " + strings.Repeat("a", 201))
	if len(steps) != 1 || !steps[0].Shortened || len(steps[0].Title) != 200 {
		t.Fatal("long title not marked")
	}
}
