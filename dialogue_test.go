package clarify_test

import (
	"errors"
	"reflect"
	"testing"

	"clarify"
)

// startHotel creates a default-budget hotel session and performs Start,
// failing the test on any error.
func startHotel(t *testing.T, sc clarify.Extractor, opts ...clarify.Option) *clarify.Engine {
	t.Helper()
	eng, err := clarify.NewHotel(sc, opts...)
	if err != nil {
		t.Fatalf("NewHotel: unexpected error: %v", err)
	}
	r, err := eng.Start()
	if err != nil {
		t.Fatalf("Start: unexpected error: %v", err)
	}
	if r.Kind != clarify.KindAsk || r.Slot != clarify.SlotCity || r.AskNumber != 1 {
		t.Fatalf("Start reply = %+v, want ask city #1", r)
	}
	if len(r.Invalid) != 0 {
		t.Fatalf("Start invalid list = %v, want empty", r.Invalid)
	}
	return eng
}

func mustTurn(t *testing.T, eng *clarify.Engine, utterance string) clarify.Reply {
	t.Helper()
	r, err := eng.Turn(utterance)
	if err != nil {
		t.Fatalf("Turn(%q): unexpected error: %v", utterance, err)
	}
	return r
}

func wantAsk(t *testing.T, r clarify.Reply, slot string, number int) {
	t.Helper()
	if r.Kind != clarify.KindAsk {
		t.Fatalf("reply kind = %q (reply=%+v), want ask", r.Kind, r)
	}
	if r.Slot != slot {
		t.Errorf("ask slot = %q, want %q", r.Slot, slot)
	}
	if r.AskNumber != number {
		t.Errorf("ask number = %d, want %d", r.AskNumber, number)
	}
}

func wantInvalid(t *testing.T, r clarify.Reply, want []string) {
	t.Helper()
	if !reflect.DeepEqual(r.Invalid, want) {
		t.Errorf("invalid list = %#v, want %#v (declaration order)", r.Invalid, want)
	}
}

// 对话一：默认追问上限 3；city 第三次无效后 slot_exhausted:city。
func TestDialogue1_CitySlotExhausted(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{
		clarify.SlotNights: "3",
		clarify.SlotGuests: "3",
	}))
	sc.set("r2", extOf(map[string]string{}))
	sc.set("r3", extOf(map[string]string{clarify.SlotCity: "深圳"}))

	eng := startHotel(t, sc)

	r1 := mustTurn(t, eng, "r1")
	wantAsk(t, r1, clarify.SlotCity, 2)
	wantInvalid(t, r1, []string{})

	r2 := mustTurn(t, eng, "r2")
	wantAsk(t, r2, clarify.SlotCity, 3)
	wantInvalid(t, r2, []string{})

	r3 := mustTurn(t, eng, "r3")
	if r3.Kind != clarify.KindAbandoned || r3.Reason != "slot_exhausted:city" {
		t.Fatalf("r3 = %+v, want abandoned slot_exhausted:city", r3)
	}
	if r3.Slot != clarify.SlotCity {
		t.Errorf("abandoned Slot = %q, want city", r3.Slot)
	}
	wantInvalid(t, r3, []string{"city"})

	if _, err := eng.Turn("r4"); !errors.Is(err, clarify.ErrAlreadyEnded) {
		t.Fatalf("Turn after end error = %v, want ErrAlreadyEnded", err)
	}
}

// 对话一变体：轮数上限 3 时，第三轮的原因是 turn_limit（优先级高于耗尽）。
func TestDialogue1_TurnLimitWinsAtThree(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{
		clarify.SlotNights: "3",
		clarify.SlotGuests: "3",
	}))
	sc.set("r2", extOf(map[string]string{}))
	sc.set("r3", extOf(map[string]string{clarify.SlotCity: "深圳"}))

	eng := startHotel(t, sc, clarify.WithMaxTurns(3))

	wantAsk(t, mustTurn(t, eng, "r1"), clarify.SlotCity, 2)
	wantAsk(t, mustTurn(t, eng, "r2"), clarify.SlotCity, 3)

	r3 := mustTurn(t, eng, "r3")
	if r3.Kind != clarify.KindAbandoned || r3.Reason != clarify.ReasonTurnLimit {
		t.Fatalf("r3 = %+v, want abandoned turn_limit", r3)
	}
	wantInvalid(t, r3, []string{"city"})
}

// 对话二：nights 15 无效；guests 改回 2 使同轮 extra_bed 被忽略；
// done 取值里没有 extra_bed。
func TestDialogue2_HappyPathWithInvalidAndConditionalIgnore(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{
		clarify.SlotCity:   "上海",
		clarify.SlotGuests: "3",
	}))
	sc.set("r2", extOf(map[string]string{clarify.SlotNights: "15"}))
	sc.set("r3", extOf(map[string]string{
		clarify.SlotNights:   "2",
		clarify.SlotGuests:   "2",
		clarify.SlotExtraBed: "true", // guests=2 同轮先处理 -> 不需要 -> 忽略
	}))
	sc.set("r4", extOf(map[string]string{clarify.SlotContact: "13800138000"}))

	eng := startHotel(t, sc)

	r1 := mustTurn(t, eng, "r1")
	wantAsk(t, r1, clarify.SlotNights, 1)
	wantInvalid(t, r1, []string{})

	r2 := mustTurn(t, eng, "r2")
	wantAsk(t, r2, clarify.SlotNights, 2)
	wantInvalid(t, r2, []string{"nights"})

	r3 := mustTurn(t, eng, "r3")
	wantAsk(t, r3, clarify.SlotContact, 1)
	wantInvalid(t, r3, []string{})

	r4 := mustTurn(t, eng, "r4")
	if r4.Kind != clarify.KindDone {
		t.Fatalf("r4 = %+v, want done", r4)
	}
	want := map[string]string{
		clarify.SlotCity:    "上海",
		clarify.SlotNights:  "2",
		clarify.SlotGuests:  "2",
		clarify.SlotContact: "13800138000",
	}
	if !reflect.DeepEqual(r4.Values, want) {
		t.Errorf("done values = %#v, want %#v (extra_bed must be absent)", r4.Values, want)
	}
}

// 对话三：extra_bed 随 guests 降到 2 而失效并清零追问次数；guests 回到 3
// 后重新需要，追问从第 1 次重新开始。
func TestDialogue3_ExtraBedRequirementToggleResetsAsks(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{
		clarify.SlotCity:   "北京",
		clarify.SlotNights: "2",
		clarify.SlotGuests: "3",
	}))
	sc.set("r2", extOf(map[string]string{clarify.SlotGuests: "2"}))
	sc.set("r3", extOf(map[string]string{clarify.SlotGuests: "3"}))
	sc.set("r4", extOf(map[string]string{clarify.SlotExtraBed: "true"}))
	sc.set("r5", extOf(map[string]string{clarify.SlotContact: "13800138000"}))

	eng := startHotel(t, sc)

	wantAsk(t, mustTurn(t, eng, "r1"), clarify.SlotExtraBed, 1)
	wantAsk(t, mustTurn(t, eng, "r2"), clarify.SlotContact, 1)
	wantAsk(t, mustTurn(t, eng, "r3"), clarify.SlotExtraBed, 1) // 不是第 2 次
	wantAsk(t, mustTurn(t, eng, "r4"), clarify.SlotContact, 2)

	r5 := mustTurn(t, eng, "r5")
	if r5.Kind != clarify.KindDone {
		t.Fatalf("r5 = %+v, want done", r5)
	}
	want := map[string]string{
		clarify.SlotCity:     "北京",
		clarify.SlotNights:   "2",
		clarify.SlotGuests:   "3",
		clarify.SlotExtraBed: "true",
		clarify.SlotContact:  "13800138000",
	}
	if !reflect.DeepEqual(r5.Values, want) {
		t.Errorf("done values = %#v, want %#v", r5.Values, want)
	}
}

// 对话四：轮数上限 4，第四轮空话 -> turn_limit；第四轮给有效 contact -> done。
func TestDialogue4_TurnLimitFour(t *testing.T) {
	t.Run("empty fourth turn abandons turn_limit", func(t *testing.T) {
		sc := newScriptedExtractor()
		sc.set("r1", extOf(map[string]string{clarify.SlotCity: "北京"}))
		sc.set("r2", extOf(map[string]string{clarify.SlotNights: "3"}))
		sc.set("r3", extOf(map[string]string{clarify.SlotGuests: "2"}))
		sc.set("r4", extOf(map[string]string{}))

		eng := startHotel(t, sc, clarify.WithMaxTurns(4))

		wantAsk(t, mustTurn(t, eng, "r1"), clarify.SlotNights, 1)
		wantAsk(t, mustTurn(t, eng, "r2"), clarify.SlotGuests, 1)
		wantAsk(t, mustTurn(t, eng, "r3"), clarify.SlotContact, 1)

		r4 := mustTurn(t, eng, "r4")
		if r4.Kind != clarify.KindAbandoned || r4.Reason != clarify.ReasonTurnLimit {
			t.Fatalf("r4 = %+v, want abandoned turn_limit", r4)
		}
		wantInvalid(t, r4, []string{})
	})

	t.Run("valid contact on fourth turn still completes", func(t *testing.T) {
		sc := newScriptedExtractor()
		sc.set("r1", extOf(map[string]string{clarify.SlotCity: "北京"}))
		sc.set("r2", extOf(map[string]string{clarify.SlotNights: "3"}))
		sc.set("r3", extOf(map[string]string{clarify.SlotGuests: "2"}))
		sc.set("r4", extOf(map[string]string{clarify.SlotContact: "13800138000"}))

		eng := startHotel(t, sc, clarify.WithMaxTurns(4))

		mustTurn(t, eng, "r1")
		mustTurn(t, eng, "r2")
		mustTurn(t, eng, "r3")
		r4 := mustTurn(t, eng, "r4")
		if r4.Kind != clarify.KindDone {
			t.Fatalf("r4 = %+v, want done even on the last allowed turn", r4)
		}
		want := map[string]string{
			clarify.SlotCity:    "北京",
			clarify.SlotNights:  "3",
			clarify.SlotGuests:  "2",
			clarify.SlotContact: "13800138000",
		}
		if !reflect.DeepEqual(r4.Values, want) {
			t.Errorf("done values = %#v, want %#v", r4.Values, want)
		}
	})
}

// 对话五：取消标志立即 cancelled，同轮槽位不看，之后 Turn 返回已结束错误。
func TestDialogue5_Cancel(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", cancelExt(map[string]string{clarify.SlotNights: "3"}))

	eng := startHotel(t, sc)

	r1 := mustTurn(t, eng, "r1")
	if r1.Kind != clarify.KindCancelled {
		t.Fatalf("r1 = %+v, want cancelled", r1)
	}
	if len(r1.Invalid) != 0 {
		t.Errorf("cancelled invalid list = %v, want empty", r1.Invalid)
	}
	if r1.Values != nil {
		t.Errorf("cancelled reply must not carry values, got %#v", r1.Values)
	}

	if _, err := eng.Turn("r2"); !errors.Is(err, clarify.ErrAlreadyEnded) {
		t.Fatalf("Turn after cancel error = %v, want ErrAlreadyEnded", err)
	}
}

// 对话六：nights=03 与 guests=5 同轮无效，无效列表按声明顺序为
// [nights guests]；下一轮合法值后追问 contact 第 1 次且列表为空。
func TestDialogue6_InvalidListDeclarationOrder(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{
		clarify.SlotCity:   "广州",
		clarify.SlotNights: "03",
		clarify.SlotGuests: "5",
	}))
	sc.set("r2", extOf(map[string]string{
		clarify.SlotNights: "3",
		clarify.SlotGuests: "2",
	}))

	eng := startHotel(t, sc)

	r1 := mustTurn(t, eng, "r1")
	wantAsk(t, r1, clarify.SlotNights, 1)
	wantInvalid(t, r1, []string{"nights", "guests"})

	r2 := mustTurn(t, eng, "r2")
	wantAsk(t, r2, clarify.SlotContact, 1)
	wantInvalid(t, r2, []string{})
}

// 对话七：乱序给出五项时，第一轮 extra_bed 因 guests 缺失被忽略、contact
// 存入；最终 done 五项齐全，与第一轮一次性给出五项的取值完全一致。
func TestDialogue7_OutOfOrderAndSameResultAsAllAtOnce(t *testing.T) {
	allFive := map[string]string{
		clarify.SlotCity:     "北京",
		clarify.SlotNights:   "2",
		clarify.SlotGuests:   "3",
		clarify.SlotExtraBed: "true",
		clarify.SlotContact:  "13800138000",
	}

	t.Run("spread across three turns", func(t *testing.T) {
		sc := newScriptedExtractor()
		// 故意把 map 键按非声明顺序写入（Go map 迭代本就随机，引擎按声明顺序处理）。
		sc.set("r1", extOf(map[string]string{
			clarify.SlotExtraBed: "true",
			clarify.SlotContact:  "13800138000",
			clarify.SlotCity:     "北京",
		}))
		sc.set("r2", extOf(map[string]string{
			clarify.SlotNights: "2",
			clarify.SlotGuests: "3",
		}))
		sc.set("r3", extOf(map[string]string{clarify.SlotExtraBed: "true"}))

		eng := startHotel(t, sc)

		r1 := mustTurn(t, eng, "r1")
		wantAsk(t, r1, clarify.SlotNights, 1)
		wantInvalid(t, r1, []string{})

		r2 := mustTurn(t, eng, "r2")
		wantAsk(t, r2, clarify.SlotExtraBed, 1)
		wantInvalid(t, r2, []string{})

		r3 := mustTurn(t, eng, "r3")
		if r3.Kind != clarify.KindDone {
			t.Fatalf("r3 = %+v, want done", r3)
		}
		if !reflect.DeepEqual(r3.Values, allFive) {
			t.Errorf("spread done values = %#v, want %#v", r3.Values, allFive)
		}
	})

	t.Run("all five in first turn", func(t *testing.T) {
		sc := newScriptedExtractor()
		sc.set("r1", extOf(allFive))
		eng := startHotel(t, sc)
		r1 := mustTurn(t, eng, "r1")
		if r1.Kind != clarify.KindDone {
			t.Fatalf("r1 = %+v, want done", r1)
		}
		if !reflect.DeepEqual(r1.Values, allFive) {
			t.Errorf("one-shot done values = %#v, want %#v", r1.Values, allFive)
		}
	})

	// guests 从 3 改成 4 时 extra_bed 仍需要（>=3），已存的 true 保留，
	// 引擎继续追问 contact，而不会重新追问 extra_bed。
	t.Run("guests 3 to 4 keeps extra_bed value", func(t *testing.T) {
		sc := newScriptedExtractor()
		sc.set("r1", extOf(map[string]string{
			clarify.SlotCity:   "北京",
			clarify.SlotNights: "2",
			clarify.SlotGuests: "3",
		}))
		sc.set("r2", extOf(map[string]string{clarify.SlotExtraBed: "true"}))
		sc.set("r3", extOf(map[string]string{clarify.SlotGuests: "4"}))
		sc.set("r4", extOf(map[string]string{clarify.SlotContact: "13800138000"}))

		eng := startHotel(t, sc)

		wantAsk(t, mustTurn(t, eng, "r1"), clarify.SlotExtraBed, 1)
		wantAsk(t, mustTurn(t, eng, "r2"), clarify.SlotContact, 1)
		// r3 只改 guests；extra_bed 值保留，第一个仍缺的是 contact（第 2 次）。
		r3 := mustTurn(t, eng, "r3")
		wantAsk(t, r3, clarify.SlotContact, 2)
		wantInvalid(t, r3, []string{})

		r4 := mustTurn(t, eng, "r4")
		if r4.Kind != clarify.KindDone {
			t.Fatalf("r4 = %+v, want done", r4)
		}
		want := map[string]string{
			clarify.SlotCity:     "北京",
			clarify.SlotNights:   "2",
			clarify.SlotGuests:   "4",
			clarify.SlotExtraBed: "true", // 旧值保留
			clarify.SlotContact:  "13800138000",
		}
		if !reflect.DeepEqual(r4.Values, want) {
			t.Errorf("retention done values = %#v, want %#v", r4.Values, want)
		}
	})
}

// 对话八：contact 连续三次无效（十位、十二位、夹空格），第四次无效后
// slot_exhausted:contact；无效列表每轮都是 [contact]。
func TestDialogue8_ContactExhausted(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{
		clarify.SlotCity:    "上海",
		clarify.SlotNights:  "1",
		clarify.SlotGuests:  "1",
		clarify.SlotContact: "1380013800", // 十位
	}))
	sc.set("r2", extOf(map[string]string{clarify.SlotContact: "138001380001"})) // 十二位
	sc.set("r3", extOf(map[string]string{clarify.SlotContact: "13800 138000"})) // 中间夹空格
	sc.set("r4", extOf(map[string]string{clarify.SlotContact: "１３８００１３８０００"}))  // 全角十一位

	eng := startHotel(t, sc)

	r1 := mustTurn(t, eng, "r1")
	wantAsk(t, r1, clarify.SlotContact, 1)
	wantInvalid(t, r1, []string{"contact"})

	r2 := mustTurn(t, eng, "r2")
	wantAsk(t, r2, clarify.SlotContact, 2)
	wantInvalid(t, r2, []string{"contact"})

	r3 := mustTurn(t, eng, "r3")
	wantAsk(t, r3, clarify.SlotContact, 3)
	wantInvalid(t, r3, []string{"contact"})

	r4 := mustTurn(t, eng, "r4")
	if r4.Kind != clarify.KindAbandoned || r4.Reason != "slot_exhausted:contact" {
		t.Fatalf("r4 = %+v, want abandoned slot_exhausted:contact", r4)
	}
	if r4.Slot != clarify.SlotContact {
		t.Errorf("abandoned Slot = %q, want contact", r4.Slot)
	}
	wantInvalid(t, r4, []string{"contact"})
}

// 追问上限 1：Start 即 city 第 1 次，第一轮空话立刻 slot_exhausted:city。
func TestAskLimitOne_EmptyFirstTurnExhaustsCity(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{}))
	eng := startHotel(t, sc, clarify.WithMaxAsksPerSlot(1))

	r1 := mustTurn(t, eng, "r1")
	if r1.Kind != clarify.KindAbandoned || r1.Reason != "slot_exhausted:city" {
		t.Fatalf("r1 = %+v, want abandoned slot_exhausted:city", r1)
	}
	wantInvalid(t, r1, []string{})
}

// 追问上限与轮数上限都是 1：同样的空话优先得到 turn_limit。
func TestAskAndTurnLimitOne_TurnLimitHasPriority(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{}))
	eng := startHotel(t, sc, clarify.WithMaxAsksPerSlot(1), clarify.WithMaxTurns(1))

	r1 := mustTurn(t, eng, "r1")
	if r1.Kind != clarify.KindAbandoned || r1.Reason != clarify.ReasonTurnLimit {
		t.Fatalf("r1 = %+v, want abandoned turn_limit", r1)
	}
}

// Extractor 在 Start 之后第一次调用返回错误：Turn 原样返回该错误，
// 轮数/取值/追问次数不变；下一句空话得到 city 第 2 次追问。
func TestExtractorErrorLeavesStateUnchanged(t *testing.T) {
	errExtract := errors.New("extractor boom")
	sc := newScriptedExtractor()
	sc.fail("boom", errExtract)
	sc.set("empty", extOf(map[string]string{}))

	eng := startHotel(t, sc)

	_, err := eng.Turn("boom")
	if !errors.Is(err, errExtract) {
		t.Fatalf("Turn error = %v, want extractor error unchanged", err)
	}
	if err != errExtract {
		t.Fatalf("Turn returned wrapped/different error: %v", err)
	}
	if sc.callCount() != 1 {
		t.Fatalf("extractor calls after failed turn = %d", sc.callCount())
	}

	r := mustTurn(t, eng, "empty")
	wantAsk(t, r, clarify.SlotCity, 2)
}
