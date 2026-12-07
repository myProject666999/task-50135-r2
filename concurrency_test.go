package clarify_test

import (
	"errors"
	"reflect"
	"sort"
	"sync"
	"testing"

	"clarify"
)

// runConcurrent calls fn n times concurrently behind a start barrier and
// returns the per-goroutine results.
func runConcurrent(n int, fn func(i int) (clarify.Reply, error)) ([]clarify.Reply, []error) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	replies := make([]clarify.Reply, n)
	errs := make([]error, n)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			replies[i], errs[i] = fn(i)
		}(i)
	}
	close(start)
	wg.Wait()
	return replies, errs
}

// 规格中的并发算例：MaxAsks=10、MaxTurns=4，Start 后已历两轮空话语
// （city 已问到第 3 次），此后两次空话语同时到达：一次 ask city 第 4 次，
// 另一次 abandoned turn_limit；绝不允许两次都得到追问。
func TestConcurrentEmptyTurns_Example(t *testing.T) {
	for iter := 0; iter < 30; iter++ {
		eng, err := clarify.NewHotel(
			fixedExtractor{ex: clarify.Extraction{}},
			clarify.WithMaxAsksPerSlot(10),
			clarify.WithMaxTurns(4),
		)
		if err != nil {
			t.Fatal(err)
		}
		sr, err := eng.Start()
		if err != nil || sr.AskNumber != 1 || sr.Slot != clarify.SlotCity {
			t.Fatalf("Start = %+v, %v", sr, err)
		}
		if r := mustTurn(t, eng, "empty-1"); r.AskNumber != 2 {
			t.Fatalf("empty turn 1 = %+v", r)
		}
		if r := mustTurn(t, eng, "empty-2"); r.AskNumber != 3 {
			t.Fatalf("empty turn 2 = %+v", r)
		}

		replies, errs := runConcurrent(2, func(int) (clarify.Reply, error) {
			return eng.Turn("empty-race")
		})

		var askNumbers []int
		askCount, abandonCount := 0, 0
		for i := 0; i < 2; i++ {
			if errs[i] != nil {
				t.Fatalf("iter %d concurrent turn %d error: %v", iter, i, errs[i])
			}
			switch replies[i].Kind {
			case clarify.KindAsk:
				askCount++
				if replies[i].Slot != clarify.SlotCity {
					t.Fatalf("iter %d ask slot = %q, want city", iter, replies[i].Slot)
				}
				askNumbers = append(askNumbers, replies[i].AskNumber)
			case clarify.KindAbandoned:
				abandonCount++
				if replies[i].Reason != clarify.ReasonTurnLimit {
					t.Fatalf("iter %d abandoned reason = %q, want turn_limit", iter, replies[i].Reason)
				}
			default:
				t.Fatalf("iter %d unexpected reply %+v", iter, replies[i])
			}
		}
		if askCount != 1 || abandonCount != 1 {
			t.Fatalf("iter %d: ask=%d abandon=%d, want exactly one of each", iter, askCount, abandonCount)
		}
		if !reflect.DeepEqual(askNumbers, []int{4}) {
			t.Fatalf("iter %d ask numbers = %v, want [4]", iter, askNumbers)
		}
	}
}

// 最后一个交错算例：只差 contact 时，一个并发 Turn 带取消标志，另一个带
// 合法 contact。两种合法落地顺序：
//   - 取消先落地 -> cancelled；contact 调用得到 ErrAlreadyEnded；
//   - contact 先落地 -> done；取消调用得到 ErrAlreadyEnded。
func TestConcurrentCancelVersusContact(t *testing.T) {
	for iter := 0; iter < 100; iter++ {
		sc := newScriptedExtractor()
		sc.set("setup", extOf(map[string]string{
			clarify.SlotCity:   "北京",
			clarify.SlotNights: "2",
			clarify.SlotGuests: "2",
		}))
		sc.set("cancel", cancelExt(nil))
		sc.set("contact", extOf(map[string]string{clarify.SlotContact: "13800138000"}))

		eng := startHotel(t, sc)
		rSetup := mustTurn(t, eng, "setup")
		wantAsk(t, rSetup, clarify.SlotContact, 1)

		type outcome struct {
			r   clarify.Reply
			err error
		}
		out := make([]outcome, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			out[0].r, out[0].err = eng.Turn("cancel")
		}()
		go func() {
			defer wg.Done()
			<-start
			out[1].r, out[1].err = eng.Turn("contact")
		}()
		close(start)
		wg.Wait()

		cancelWins := out[0].err == nil && out[0].r.Kind == clarify.KindCancelled &&
			errors.Is(out[1].err, clarify.ErrAlreadyEnded)
		contactWins := out[1].err == nil && out[1].r.Kind == clarify.KindDone &&
			out[1].r.Values[clarify.SlotContact] == "13800138000" &&
			errors.Is(out[0].err, clarify.ErrAlreadyEnded)

		if !cancelWins && !contactWins {
			t.Fatalf("iter %d: illegal interleaving\ncancel: r=%+v err=%v\ncontact: r=%+v err=%v",
				iter, out[0].r, out[0].err, out[1].r, out[1].err)
		}
		// 负者在状态检查处即返回，不会调用 Extractor：Start 不调用，
		// setup 一次，胜者一次，共 2 次。
		if got := sc.callCount(); got != 2 {
			t.Fatalf("iter %d: extractor calls = %d, want 2", iter, got)
		}
	}
}

// 32 个空话语并发到达、预算充足时，city 的追问序号必须恰好是
// 2..33 各一次：轮数不少记、追问计数不互相覆盖。
func TestConcurrentAskCountersAreLinearizable(t *testing.T) {
	eng := startHotel(t, fixedExtractor{ex: clarify.Extraction{}},
		clarify.WithMaxAsksPerSlot(200), clarify.WithMaxTurns(200))

	const n = 32
	replies, errs := runConcurrent(n, func(int) (clarify.Reply, error) {
		return eng.Turn("concurrent-empty")
	})

	numbers := make([]int, 0, n)
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("concurrent turn %d error: %v", i, errs[i])
		}
		if replies[i].Kind != clarify.KindAsk || replies[i].Slot != clarify.SlotCity {
			t.Fatalf("turn %d reply = %+v, want ask city", i, replies[i])
		}
		numbers = append(numbers, replies[i].AskNumber)
	}
	sort.Ints(numbers)
	want := make([]int, n)
	for i := range want {
		want[i] = i + 2 // Start 已占第 1 次
	}
	if !reflect.DeepEqual(numbers, want) {
		t.Fatalf("ask numbers = %v, want exactly %v (no lost/overwritten counts)", numbers, want)
	}
}

// 两个 Start 并发：恰好一个成功返回 ask city #1，另一个得到已开始错误。
func TestConcurrentStartOnlyOneWins(t *testing.T) {
	eng, err := clarify.NewHotel(fixedExtractor{})
	if err != nil {
		t.Fatal(err)
	}
	replies, errs := runConcurrent(2, func(int) (clarify.Reply, error) {
		return eng.Start()
	})

	success, already := 0, 0
	for i := 0; i < 2; i++ {
		switch {
		case errs[i] == nil:
			success++
			if replies[i].Kind != clarify.KindAsk || replies[i].Slot != clarify.SlotCity || replies[i].AskNumber != 1 {
				t.Errorf("successful Start reply = %+v, want ask city #1", replies[i])
			}
		case errors.Is(errs[i], clarify.ErrAlreadyStarted):
			already++
		default:
			t.Errorf("Start %d unexpected error: %v", i, errs[i])
		}
	}
	if success != 1 || already != 1 {
		t.Fatalf("concurrent Start: success=%d alreadyStarted=%d, want 1/1", success, already)
	}
}

// 并发压力：16 个 goroutine 混合发送“一次性给齐五项”和空话语，预算充足。
// 任意串行顺序下：第一个被处理的 fill 轮必然 done（恰好一个 done），
// 它之前的空轮只产生 city 追问，它之后的所有调用统一得到 ErrAlreadyEnded。
// 在 -race 下运行验证无数据竞争、计数不损坏。
func TestConcurrentStressWithTerminalTransition(t *testing.T) {
	sc := newScriptedExtractor()
	sc.set("fill", extOf(map[string]string{
		clarify.SlotCity:     "广州",
		clarify.SlotNights:   "7",
		clarify.SlotGuests:   "3",
		clarify.SlotExtraBed: "false",
		clarify.SlotContact:  "13900139000",
	}))
	sc.set("empty", extOf(map[string]string{}))

	for iter := 0; iter < 20; iter++ {
		eng := startHotel(t, sc,
			clarify.WithMaxAsksPerSlot(500), clarify.WithMaxTurns(500))
		replies, errs := runConcurrent(16, func(i int) (clarify.Reply, error) {
			if i%2 == 0 {
				return eng.Turn("fill")
			}
			return eng.Turn("empty")
		})

		done := 0
		for i := 0; i < 16; i++ {
			if errs[i] != nil {
				if !errors.Is(errs[i], clarify.ErrAlreadyEnded) {
					t.Fatalf("iter %d turn %d unexpected error: %v", iter, i, errs[i])
				}
				continue
			}
			switch replies[i].Kind {
			case clarify.KindDone:
				done++
				if len(replies[i].Values) != 5 {
					t.Errorf("iter %d done values count = %d, want 5", iter, len(replies[i].Values))
				}
				if replies[i].Values[clarify.SlotExtraBed] != "false" {
					t.Errorf("iter %d done extra_bed = %q, want false", iter, replies[i].Values[clarify.SlotExtraBed])
				}
			case clarify.KindAsk:
				if replies[i].Slot != clarify.SlotCity {
					t.Errorf("iter %d pre-fill ask slot = %q, want city", iter, replies[i].Slot)
				}
			default:
				t.Fatalf("iter %d unexpected reply kind %q: %+v", iter, replies[i].Kind, replies[i])
			}
		}
		if done != 1 {
			t.Fatalf("iter %d: done replies = %d, want exactly 1", iter, done)
		}
	}
}
