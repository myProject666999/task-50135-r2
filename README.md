# clarify — 澄清追问对话引擎（Go 1.27，仅标准库）

一个内存态的槽位填充（slot-filling）澄清对话包：负责“缺哪个参数、问谁、
问几次、什么时候收手”。听懂用户话语不在包范围内，由调用方实现
`Extractor` 接口；测试使用脚本化替身，对每句话语返回固定抽取结果。

验收任务是**订酒店**，槽位按声明顺序为：

`city`（北京/上海/广州）→ `nights`（1–14 严格整数原文）→
`guests`（1–4 严格整数原文）→ `extra_bed`（`true`/`false`，仅当
`guests` 已有值且 ≥3 时需要）→ `contact`（恰好 11 位半角数字）。

## 运行

```bash
gofmt -l .          # 无输出即格式规范
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

## 快速使用

```go
package main

import (
	"fmt"

	"clarify"
)

// 调用方提供的话语理解：生产环境接 NLU，测试里用脚本替身。
type myExtractor struct{}

func (myExtractor) Extract(utterance string) (clarify.Extraction, error) {
	// 返回槽位名 -> 原文的映射与取消标志；未知槽位名会被引擎忽略。
	return clarify.Extraction{
		Values: map[string]string{"city": "北京", "nights": "3"},
	}, nil
}

func main() {
	eng, err := clarify.NewHotel(myExtractor{},
		clarify.WithMaxAsksPerSlot(3), // 每槽最多追问次数，默认 3（Start 第一问算第 1 次）
		clarify.WithMaxTurns(8),       // 最多 Turn 轮数，Start 不计，默认 8
	)
	if err != nil { // 上限 < 1 等参数错误
		panic(err)
	}

	reply, err := eng.Start() // ask / city / AskNumber=1
	_ = reply

	reply, err = eng.Turn("我要北京住三晚") // 每句用户话语调用一次
	if err != nil { // Extractor 报错时原样返回，轮数/取值/追问次数不变
		panic(err)
	}
	switch reply.Kind {
	case clarify.KindAsk:
		fmt.Printf("追问 %s 第 %d 次，本轮无效槽位 %v\n",
			reply.Slot, reply.AskNumber, reply.Invalid)
	case clarify.KindDone:
		fmt.Printf("完成：%v\n", reply.Values) // 最终原文取值
	case clarify.KindCancelled:
		fmt.Println("已取消，取值全部丢弃")
	case clarify.KindAbandoned:
		fmt.Printf("放弃：%s（无效 %v）\n", reply.Reason, reply.Invalid)
	}
}
```

也可以用 `clarify.New(slots, ext, cfg)` 定义任意有序槽位任务，每个槽位是
`clarify.Slot{Name, Valid, Required}`；内置字面量规则：
`clarify.Enum(...)`、`clarify.IntRange(min,max)`、`clarify.BoolLiteral`、
`clarify.DigitsExactly(n)`。

## 关键语义（与验收规格逐条对应）

- **字面判断**：不去空格、不转大小写、不做全角转换。`03`、`+3`、`00`、
  `14.0`、全角 `１`、带空格的 `3`、首字母大写的 `True`、全角/十位/十二位/
  夹空格的 contact 全部无效。
- **声明顺序处理**：Turn 按槽位声明顺序（而非 map 迭代顺序）处理抽取结果。
  同一轮里先存入 `guests=3` 再处理 `extra_bed=true` 才会被接受；
  `guests=2` 时同轮的 `extra_bed` 被当作“当前不需要”直接忽略，且不计入无效。
- **无效保留旧值**：原文无效时旧值不动，槽位名按声明顺序进入 `Reply.Invalid`。
  映射中任务定义不存在的槽位名直接忽略，不进无效列表。
- **条件槽位增减**：每轮处理完后，变得不需要的槽位删除已存值（无论此前是否
  存过）并把追问计数清零；再次变得需要时，下一次追问从**第 1 次**重新开始。
  `guests` 从 3 改成 4（仍 ≥3）时 `extra_bed` 的值保留、不会重新追问。
- **回复优先级**：① 所有当前需要的槽位都有值 → `done`（即使已是最后一轮）；
  ② 轮数达到上限 → `abandoned` / `turn_limit`；③ 第一个仍缺的槽位已追问
  满次数 → `abandoned` / `slot_exhausted:<槽位名>`；④ 否则该槽位追问计数
  加一，回复 `ask` 与新序号。Start 的第一问就是该槽位第 1 次。
- **取消**：抽取结果 `Cancel=true` 时立即 `cancelled`，已收集值全部丢弃，
  同轮携带的槽位不看；该 Reply 的 `Invalid` 必为空。
- **生命周期错误**：`Start` 仅一次，第二次返回 `ErrAlreadyStarted`；
  `Start` 前 `Turn` 返回 `ErrNotStarted`；`done/cancelled/abandoned` 后
  `Turn` 返回 `ErrAlreadyEnded`。这三类错误都不增加轮数。Extractor 返回的
  错误由 `Turn` 原样返回（不包装），会话状态不变、可继续。
- **Reply.Invalid**：每个成功路径的 Reply 都带本轮无效槽位名列表，按声明
  顺序，无无效时为空非 nil 切片；Start 与 cancelled 必为空。
- **并发**：`Engine` 内部互斥锁覆盖“抽取→状态迁移→回复决策”全过程，同一
  会话的并发 `Turn` 等价于某种先后顺序的串行执行；轮数与每槽追问计数不会
  少记或互相覆盖。`go test -race` 全绿。

## 验收对话与测试映射

| 验收场景 | 测试 |
| --- | --- |
| 对话一：city 深圳无效 → `slot_exhausted:city`；之后 Turn 已结束错误 | `TestDialogue1_CitySlotExhausted` |
| 对话一（轮数上限 3）：第三轮 → `turn_limit` | `TestDialogue1_TurnLimitWinsAtThree` |
| 对话二：nights 15 无效；guests=2 同轮忽略 extra_bed；done 无 extra_bed | `TestDialogue2_HappyPathWithInvalidAndConditionalIgnore` |
| 对话三：extra_bed 随 guests 2↔3 失效/恢复，追问序号重置为 1 | `TestDialogue3_ExtraBedRequirementToggleResetsAsks` |
| 对话四：上限 4，第四轮空 → `turn_limit`；第四轮给 contact → done | `TestDialogue4_TurnLimitFour` |
| 对话五：取消 → cancelled，之后 Turn 已结束错误 | `TestDialogue5_Cancel` |
| 对话六：`03`/`5` 无效列表按声明顺序 `[nights guests]` | `TestDialogue6_InvalidListDeclarationOrder` |
| 对话七：乱序给值、与一轮给齐五项结果相同；guests 3→4 保留 extra_bed | `TestDialogue7_OutOfOrderAndSameResultAsAllAtOnce` |
| 对话八：contact 十位/十二位/夹空格/全角 → `slot_exhausted:contact` | `TestDialogue8_ContactExhausted` |
| 追问上限 1：Start 后空话 → `slot_exhausted:city` | `TestAskLimitOne_EmptyFirstTurnExhaustsCity` |
| 追问上限与轮数上限均为 1：空话 → `turn_limit` | `TestAskAndTurnLimitOne_TurnLimitHasPriority` |
| Extractor 首次报错原样返回，随后空话得到 city 第 2 次 | `TestExtractorErrorLeavesStateUnchanged` |
| 并发算例：两轮空话后两个并发空轮 → ask city #4 + `turn_limit` | `TestConcurrentEmptyTurns_Example`（30 轮重复） |
| 交错：只差 contact 时取消 vs 合法 contact 的两种合法落地 | `TestConcurrentCancelVersusContact`（100 轮重复） |
| 32 并发空轮追问序号恰为 2..33；并发 Start 仅一个成功；并发压力 | `TestConcurrentAskCountersAreLinearizable`、`TestConcurrentStartOnlyOneWins`、`TestConcurrentStressWithTerminalTransition` |
| 字面量规则（全部无效样例）、配置/生命周期错误、未知槽位忽略、旧值保留、通用条件槽 | `rules_test.go` |

## 文件

- `clarify.go` —— `Kind`/`Reply`/`Extractor`/`Extraction`/`Config`/
  `Engine`/`New`/`Start`/`Turn` 与并发控制、回复优先级。
- `slot.go` —— `Slot` 定义与字面量取值规则（枚举、严格整数区间、布尔、定长数字）。
- `hotel.go` —— 订酒店任务定义 `HotelSlots` 与 `NewHotel` 选项构造。
- `*_test.go` —— 脚本化替身与全部验收对话、边界、并发测试。
