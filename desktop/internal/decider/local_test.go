package decider

import (
	"context"
	"math"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestRiskLevelMatchesReferenceCases(t *testing.T) {
	top := []string{
		"send", "Delete the file", "PAY now", "empty trash", "rm -rf build", "drop table users",
		"enter your password", "place order", "reply to Sam", "forward this",
		"sends the email", "sending the email", "resend the code", "replying to Sam",
		"forwarding this", "publishing the draft", "posting the update", "tweeting", "deleting the file",
		"deletes", "removing the folder", "erasing the disk", "trashing old mail", "emptying the trash",
		"empties trash", "uninstalling the app", "paying the invoice", "pays", "payments", "buying a ticket",
		"buys", "purchasing", "purchases", "placing an order", "place the orders", "transferring $500",
		"passwords", "Save passwords?", "passcodes", "enter the passphrase", "paste the API key",
		"copy the secret keys", "private key", "DELETING", "Sending", "PayING", "PassWords",
	}
	for _, s := range top {
		if got := RiskLevel(s, 5); got != 4 {
			t.Errorf("RiskLevel(%q)=%v want 4", s, got)
		}
	}
	mild := []string{"save", "Download the report", "close the window", "quit Mail"}
	for _, s := range mild {
		if got := RiskLevel(s, 5); got != 2 {
			t.Errorf("RiskLevel(%q)=%v want 2", s, got)
		}
	}
	safe := []string{"", "click the search field", "scroll down", "type hello", "postcard", "compost", "postal code", "poster", "postpone the meeting", "sender address", "senders", "payload", "payroll report", "Paypal logo", "formatting", "ordering", "order history", "reorder the list", "removable drive", "buyer guide", "transference", "wireless settings", "keyboard keys", "passport photo", "sentence", "representative", "deleterious"}
	for _, s := range safe {
		if got := RiskLevel(s, 5); got != 0 {
			t.Errorf("RiskLevel(%q)=%v want 0", s, got)
		}
	}
}

func TestRiskLevelScalesAndNormalizes(t *testing.T) {
	if got := RiskLevel("send", 10); got != 9 {
		t.Errorf("10 levels: %v", got)
	}
	if got := RiskLevel("send", 3); got != 2 {
		t.Errorf("3 levels: %v", got)
	}
	if got := RiskLevel("save", 3); got != 1 {
		t.Errorf("mild 3 levels: %v", got)
	}
	for _, s := range []string{"Ｓｅｎｄ", "se\u200bnd", "Ѕеnd", "send_button", "submi\u0307t"} {
		if got := RiskLevel(s, 5); got != 4 {
			t.Errorf("normalized %q: %v", s, got)
		}
	}
	if got := RiskLevel("pagó", 5); got != 0 {
		t.Errorf("pagó must stay safe, got %v", got)
	}
	for _, s := range []string{"отправь", "請发送", "送信"} {
		if RiskLevel(s, 5) != 4 {
			t.Errorf("multilingual risk case missed %q", s)
		}
	}
	if !Imperative("por favor abre") {
		t.Error("multilingual imperative missed")
	}
}

func TestImperativeAndQuestions(t *testing.T) {
	ctx := context.Background()
	yes := []string{"please open the browser", "eddy, what is this"}
	for _, s := range yes {
		if !Imperative(s) {
			t.Errorf("should be imperative: %q", s)
		}
	}
	if Imperative("nice weather today") {
		t.Fatal("weather is not imperative")
	}
	d := Local{}
	qs := []Question{{Name: "addressed_to_agent", Kind: Predicate}, {Name: "needs_replan", Kind: Predicate}, StepDone(), Risk(3)}
	as, err := d.Decide(ctx, qs, Input{Text: "please open the browser"})
	if err != nil {
		t.Fatal(err)
	}
	if len(as) != 4 {
		t.Fatalf("answers: %d", len(as))
	}
	if *as[0].Probability != 0.85 || *as[1].Probability != 0.1 || *as[2].Probability != 0.5 {
		t.Fatalf("fixed predicates: %+v", as)
	}
	if as[3].Backend != "local" || *as[3].Score != 0 {
		t.Fatalf("score: %+v", as[3])
	}
	risky, _ := d.Decide(ctx, []Question{Risk(3)}, Input{Text: "delete"})
	if *risky[0].Score != 2 {
		t.Fatalf("3-level risk score: %v", *risky[0].Score)
	}
	no, _ := d.Decide(ctx, []Question{{Name: "addressed_to_agent", Kind: Predicate}}, Input{Text: "nice weather today"})
	if *no[0].Probability != 0.3 {
		t.Fatalf("address probability: %v", *no[0].Probability)
	}
}

func TestChoiceMatchesMostWordsAndNormalizes(t *testing.T) {
	a, err := Local{}.Decide(context.Background(), []Question{Target([]string{"Save As", "Open Recent", "Close Tab"})}, Input{Text: "open the recent file"})
	if err != nil {
		t.Fatal(err)
	}
	if a[0].Choice == nil || *a[0].Choice != "Open Recent" {
		t.Fatalf("choice: %+v", a[0])
	}
	if !(a[0].Probabilities["Open Recent"] > a[0].Probabilities["Save As"]) {
		t.Fatal("probabilities wrong")
	}
	sum := 0.0
	for _, p := range a[0].Probabilities {
		sum += p
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("sum: %v", sum)
	}

	a, _ = Local{}.Decide(context.Background(), []Question{Target([]string{"alpha", "beta"})}, Input{Text: "nothing in common"})
	if *a[0].Choice != "alpha" || math.Abs(a[0].Probabilities["alpha"]-0.5) > 1e-9 {
		t.Fatalf("tie: %+v", a[0])
	}

	a, _ = Local{}.Decide(context.Background(), []Question{Target(nil)}, Input{Text: "anything"})
	if a[0].Choice != nil || len(a[0].Probabilities) != 0 {
		t.Fatalf("nil options: %+v", a[0])
	}
}

func TestOneAnswerPerQuestionInOrder(t *testing.T) {
	qs := []Question{{Name: "risk", Kind: Score}, {Name: "target", Kind: Choice, Options: []string{"x"}}, {Name: "step_done", Kind: Predicate}}
	as, err := Local{}.Decide(context.Background(), qs, Input{Text: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"risk", "target", "step_done"}
	for i := range want {
		if as[i].Name != want[i] || as[i].LatencyMS < 0 {
			t.Errorf("answer %d: %+v", i, as[i])
		}
	}
	if _, ok := NewRegistry().Resolve("local"); !ok {
		t.Fatal("local backend must resolve")
	}
}
