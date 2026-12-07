package clarify_test

import (
	"errors"
	"reflect"
	"testing"

	"clarify"
)

func TestCityRuleLiteralOnly(t *testing.T) {
	valid := []string{"北京", "上海", "广州"}
	invalid := []string{"深圳", "Beijing", " 北京", "北京 ", " 上海 ", "beijing", "北京\t", ""}
	rule := clarify.Enum(clarify.HotelCities...)
	for _, raw := range valid {
		if !rule(raw) {
			t.Errorf("city rule rejects valid literal %q", raw)
		}
	}
	for _, raw := range invalid {
		if rule(raw) {
			t.Errorf("city rule accepts invalid literal %q", raw)
		}
	}
}

func TestNightsRule(t *testing.T) {
	rule := clarify.IntRange(1, 14)
	valid := []string{"1", "2", "7", "13", "14"}
	invalid := []string{
		"0", "00", "03", "014", // 前导零 / 单独 0 超范围
		"+3", "-1", " 3", "3 ", "3\n", // 符号与空白
		"14.0", "1.0", "1e2", "0x10", // 非纯数字
		"15", "100", "99999999999999999999999", // 超范围 / 溢出
		"１", "１４", // 全角数字
		"", "abc",
	}
	for _, raw := range valid {
		if !rule(raw) {
			t.Errorf("nights rule rejects valid %q", raw)
		}
	}
	for _, raw := range invalid {
		if rule(raw) {
			t.Errorf("nights rule accepts invalid %q", raw)
		}
	}
}

func TestGuestsRule(t *testing.T) {
	rule := clarify.IntRange(1, 4)
	valid := []string{"1", "2", "3", "4"}
	invalid := []string{"0", "5", "01", "04", "+2", "-2", " 2", "2 ", "2.0", "２", ""}
	for _, raw := range valid {
		if !rule(raw) {
			t.Errorf("guests rule rejects valid %q", raw)
		}
	}
	for _, raw := range invalid {
		if rule(raw) {
			t.Errorf("guests rule accepts invalid %q", raw)
		}
	}
}

func TestBoolRuleLiteralOnly(t *testing.T) {
	rule := clarify.BoolLiteral
	for _, raw := range []string{"true", "false"} {
		if !rule(raw) {
			t.Errorf("bool rule rejects %q", raw)
		}
	}
	for _, raw := range []string{"True", "False", "TRUE", "FALSE", "true ", " true", "1", "0", "yes", ""} {
		if rule(raw) {
			t.Errorf("bool rule accepts invalid %q", raw)
		}
	}
}

func TestContactRuleHalfWidthElevenDigits(t *testing.T) {
	rule := clarify.DigitsExactly(11)
	if !rule("13800138000") {
		t.Error("contact rule rejects canonical 11-digit number")
	}
	invalid := []string{
		"1380013800",   // 十位
		"138001380001", // 十二位
		"13800 138000", // 中间夹空格（数字字符 11 个但含空格）
		"138 00138000", // 中间夹空格
		" 13800138000", // 前导空格
		"13800138000 ", // 尾随空格
		"１３８００１３８０００",  // 全角十一位
		"1380013800a",  // 含字母
		"",
	}
	for _, raw := range invalid {
		if rule(raw) {
			t.Errorf("contact rule accepts invalid %q", raw)
		}
	}
}

func TestConfigValidationAndDefaults(t *testing.T) {
	sc := newScriptedExtractor()

	// 零值 -> 默认预算（3 / 8），可正常构造并 Start。
	eng, err := clarify.New(clarify.HotelSlots(), sc, clarify.Config{})
	if err != nil {
		t.Fatalf("zero config should default, got error: %v", err)
	}
	sr, err := eng.Start()
	if err != nil {
		t.Fatalf("Start on default-config engine: %v", err)
	}
	wantAsk(t, sr, clarify.SlotCity, 1)

	// 显式 1 合法。
	if _, err := clarify.NewHotel(sc, clarify.WithMaxAsksPerSlot(1), clarify.WithMaxTurns(1)); err != nil {
		t.Errorf("limits of 1 should be valid: %v", err)
	}

	// 上限小于 1（负数）构造返回参数错误。
	if _, err := clarify.New(clarify.HotelSlots(), sc, clarify.Config{MaxAsksPerSlot: -1, MaxTurns: 8}); !errors.Is(err, clarify.ErrInvalidConfig) {
		t.Errorf("negative MaxAsksPerSlot error = %v, want ErrInvalidConfig", err)
	}
	if _, err := clarify.New(clarify.HotelSlots(), sc, clarify.Config{MaxAsksPerSlot: 3, MaxTurns: -2}); !errors.Is(err, clarify.ErrInvalidConfig) {
		t.Errorf("negative MaxTurns error = %v, want ErrInvalidConfig", err)
	}

	// 非法任务定义。
	if _, err := clarify.New(clarify.HotelSlots(), nil, clarify.Config{}); !errors.Is(err, clarify.ErrInvalidConfig) {
		t.Errorf("nil extractor error = %v, want ErrInvalidConfig", err)
	}
	badSlots := []clarify.Slot{{Name: "x", Valid: clarify.BoolLiteral}, {Name: "x", Valid: clarify.BoolLiteral}}
	if _, err := clarify.New(badSlots, sc, clarify.Config{}); !errors.Is(err, clarify.ErrInvalidConfig) {
		t.Errorf("duplicate slot error = %v, want ErrInvalidConfig", err)
	}
	noRule := []clarify.Slot{{Name: "x"}}
	if _, err := clarify.New(noRule, sc, clarify.Config{}); !errors.Is(err, clarify.ErrInvalidConfig) {
		t.Errorf("missing Valid error = %v, want ErrInvalidConfig", err)
	}
	emptyName := []clarify.Slot{{Name: "", Valid: clarify.BoolLiteral}}
	if _, err := clarify.New(emptyName, sc, clarify.Config{}); !errors.Is(err, clarify.ErrInvalidConfig) {
		t.Errorf("empty slot name error = %v, want ErrInvalidConfig", err)
	}
}

// 没有槽位的任务在 Start 时即满足“所有需要的槽位都有值”，返回 done。
func TestEmptyTaskStartReturnsDone(t *testing.T) {
	eng, err := clarify.New(nil, newScriptedExtractor(), clarify.Config{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := eng.Start()
	if err != nil {
		t.Fatal(err)
	}
	if r.Kind != clarify.KindDone {
		t.Fatalf("empty task Start = %+v, want done", r)
	}
	if r.Values == nil || len(r.Values) != 0 {
		t.Errorf("empty task done values = %#v, want empty non-nil map", r.Values)
	}
}

func TestStartTwiceReturnsAlreadyStarted(t *testing.T) {
	sc := newScriptedExtractor()
	eng, err := clarify.NewHotel(sc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Start(); err != nil {
		t.Fatalf("first Start: %v", err)
	}
	_, err = eng.Start()
	if !errors.Is(err, clarify.ErrAlreadyStarted) {
		t.Fatalf("second Start error = %v, want ErrAlreadyStarted", err)
	}
}

func TestTurnBeforeStartReturnsNotStartedAndDoesNotCallExtractor(t *testing.T) {
	sc := newScriptedExtractor()
	eng, err := clarify.NewHotel(sc)
	if err != nil {
		t.Fatal(err)
	}
	_, err = eng.Turn("hello")
	if !errors.Is(err, clarify.ErrNotStarted) {
		t.Fatalf("Turn before Start error = %v, want ErrNotStarted", err)
	}
	if sc.callCount() != 0 {
		t.Errorf("extractor called %d times before Start; want 0", sc.callCount())
	}
}

func TestTurnAfterDoneReturnsAlreadyEnded(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{
		clarify.SlotCity:    "北京",
		clarify.SlotNights:  "2",
		clarify.SlotGuests:  "2",
		clarify.SlotContact: "13800138000",
	}))
	eng := startHotel(t, sc)
	r := mustTurn(t, eng, "r1")
	if r.Kind != clarify.KindDone {
		t.Fatalf("want done, got %+v", r)
	}
	if _, err := eng.Turn("r2"); !errors.Is(err, clarify.ErrAlreadyEnded) {
		t.Fatalf("Turn after done error = %v, want ErrAlreadyEnded", err)
	}
}

// 任务定义里没有的槽位名直接忽略：不存储、不出现在 Invalid、不影响 done。
func TestUnknownSlotNamesIgnored(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{
		"mystery":           "whatever",
		"unknown_slot":      "999",
		clarify.SlotCity:    "北京",
		clarify.SlotNights:  "2",
		clarify.SlotGuests:  "2",
		clarify.SlotContact: "13800138000",
	}))
	eng := startHotel(t, sc)
	r := mustTurn(t, eng, "r1")
	if r.Kind != clarify.KindDone {
		t.Fatalf("r = %+v, want done", r)
	}
	want := map[string]string{
		clarify.SlotCity:    "北京",
		clarify.SlotNights:  "2",
		clarify.SlotGuests:  "2",
		clarify.SlotContact: "13800138000",
	}
	if !reflect.DeepEqual(r.Values, want) {
		t.Errorf("values = %#v, want only defined required slots %#v", r.Values, want)
	}
	if len(r.Invalid) != 0 {
		t.Errorf("unknown slots must not be invalid, got %v", r.Invalid)
	}
}

// 同一轮里某已填槽位给出无效新原文时保留旧值；若其余必需槽位已齐，
// 仍判 done，但 Invalid 带上该槽位。
func TestInvalidReanswerKeepsOldValueAndDoneCarriesInvalid(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("r1", extOf(map[string]string{
		clarify.SlotCity:   "北京",
		clarify.SlotNights: "2",
		clarify.SlotGuests: "2",
	}))
	sc.set("r2", extOf(map[string]string{
		clarify.SlotCity:    "深圳", // 无效，保留北京
		clarify.SlotContact: "13800138000",
	}))
	eng := startHotel(t, sc)

	r1 := mustTurn(t, eng, "r1")
	wantAsk(t, r1, clarify.SlotContact, 1)

	r2 := mustTurn(t, eng, "r2")
	if r2.Kind != clarify.KindDone {
		t.Fatalf("r2 = %+v, want done (old city value retained)", r2)
	}
	if r2.Values[clarify.SlotCity] != "北京" {
		t.Errorf("city = %q, want retained 北京", r2.Values[clarify.SlotCity])
	}
	wantInvalid(t, r2, []string{"city"})
}

// 通用引擎验证条件槽位的声明顺序与“变得需要”后的追问计数：
//
//	slots: a(enum x/y, 始终需要) -> b(一位数字, 仅 a=="y" 时需要)
//	       -> c(enum z, 始终需要)
func TestGenericEngineConditionalToggle(t *testing.T) {
	slots := []clarify.Slot{
		{Name: "a", Valid: clarify.Enum("x", "y")},
		{
			Name:  "b",
			Valid: clarify.DigitsExactly(1),
			Required: func(v map[string]string) bool {
				return v["a"] == "y"
			},
		},
		{Name: "c", Valid: clarify.Enum("z")},
	}
	sc := newScriptedExtractor()
	// t1: a=x；b 此刻不需要，即使给的是通不过规则的 "!!" 也必须被忽略、
	// 不进无效列表；c 未给 -> 追问 c 第 1 次。
	sc.set("t1", extOf(map[string]string{"a": "x", "b": "!!"}))
	// t2: a 改口为 y -> b 变得需要；c 仍缺 -> 按声明顺序先问 b 第 1 次。
	sc.set("t2", extOf(map[string]string{"a": "y"}))
	// t3: b=7 存入；c 仍缺 -> 追问 c 第 2 次（计数未被 b 的流转覆盖）。
	sc.set("t3", extOf(map[string]string{"b": "7"}))
	// t4: c=z -> 全部满足 -> done，b 的值在。
	sc.set("t4", extOf(map[string]string{"c": "z"}))

	eng, err := clarify.New(slots, sc, clarify.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sr, err := eng.Start()
	if err != nil {
		t.Fatal(err)
	}
	wantAsk(t, sr, "a", 1)

	r1 := mustTurn(t, eng, "t1")
	wantAsk(t, r1, "c", 1)
	wantInvalid(t, r1, []string{})

	r2 := mustTurn(t, eng, "t2")
	wantAsk(t, r2, "b", 1)
	wantInvalid(t, r2, []string{})

	r3 := mustTurn(t, eng, "t3")
	wantAsk(t, r3, "c", 2)

	r4 := mustTurn(t, eng, "t4")
	if r4.Kind != clarify.KindDone {
		t.Fatalf("t4 = %+v, want done", r4)
	}
	want := map[string]string{"a": "y", "b": "7", "c": "z"}
	if !reflect.DeepEqual(r4.Values, want) {
		t.Errorf("generic done values = %#v, want %#v", r4.Values, want)
	}
}
