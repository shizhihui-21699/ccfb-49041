# 染方助手（Dye Recipe Assistant）

针织染厂打样间的三原色配方助手：把客户色样的测色光谱与面料底色交给模型生成红/黄/蓝配方，
**但模型的每一个配方都必须先过本厂自己的确定性内核**——多光源同色异谱闸口、
实测上染率曲线折回用量、进厂批号色差折算、多轮复样上下文。车间全程离线，
模型先用本机假应答服务顶着，协议按 OpenAI 兼容设计，将来可无缝换成本地真实模型
（Ollama / llama.cpp / vLLM）。

- 语言：Go 1.22+，**零第三方依赖**（只用标准库），`go build` 单二进制即可在内网机器运行
- 颜色科学：CIE 1931 2° 观察者、360–700nm@10nm 35 点光谱、D65 / TL84 / A 三光源、
  CIE Lab、**CIEDE2000**（对 Sharma 标准向量与 go-colorful/Lindbloom 锚点双重核对）、
  Kubelka–Munk K/S 加和、Lawson–Hanson NNLS
- 测试：`go test ./...` 全部通过（颜色公式锚点、插值、NNLS 回收、折算不变量、
  闸口拦截、应用闭环、HTTP 集成、模型协议、假服务协议往返）

---

## 一、我替你拿的主意：哪些做扎实，哪些先不做

你说"哪几项顾不全你拿主意"。我的原则是：**凡是能把错配方放进车间的环节，
一律用可测试的确定性代码兜住，不相信模型输出；模型只负责"提议"，内核负责"裁决与折算"。**

### 本次做到可运行、有测试守护（P0）

| 你的难点 | 落地方式 | 位置 |
|---|---|---|
| 模型给配方 | OpenAI 兼容协议 + 本地假应答服务（确定性物理启发式脑）；可换任意本地模型 | `internal/model`、`cmd/mockllm`、`internal/mockgen` |
| 同色异谱核对 | 同一配方正算光谱，在 **D65（日光）、TL84（日光灯）、A 2856K（橱窗暖光）** 下分别算 Lab/ΔE00；任一超阈即拦截；另算工程化 **MI**（主光源修剪后次光源色差） | `internal/color`、`internal/recipe/gate.go` |
| 日光灯+橱窗灯都要对 | 三光源同时闸口（默认 ΔE00≤1.5、MI≤1.0，阈值可配）；报告给出每个光源的目标/配方 Lab 与超标中文原因、偏差波段 | 同上 + 网页报告 |
| 上染率随浴比/温度非线性 | 每支染料一张实测 `浴比×温度→上染率` 网格，**双线性插值**；按标定锚点求 η=U(LR,T)/U₀，`实际称量 w = w0/(η·s)` | `internal/curve`、`internal/catalog`、`internal/recipe/recipe.go` |
| 复样要带上一轮改动 | 每轮保存模型原始建议、折算称量单、闸口报告、复样实测光谱与人工改动；下一轮提示词同时含**机器可读 JSON 历史**和**中文历史摘要**（每轮 amounts/改动/ΔE/MI/实测） | `internal/session`、`internal/app/service.go`、`internal/model/client.go` |
| 批号之间色差折算 | 批号**力份 s** 做称量除法；批号**光谱色相偏差 tint(λ)** 乘进 K/S 配色系数（模型与正算共用）；任务里逐染料选批号 | `catalog.Batch`、`recipe.Plan` |
| 车间不通外网 | 纯标准库；假模型是本机进程/本机 HTTP；服务与网页都在本地；无任何外部 CDN/字体/接口；会话存本地 JSON | 全仓库 |
| 可用的操作台 | 内置单文件中文网页（建任务、选色样/工况/批号、生成、看配方单与光谱图、录复样、发起修订、看历史），Go 二进制内嵌 | `internal/api/web/index.html` |

### 刻意简化 / 留了接口、投产前要补的（P1，见第九节）

1. **种子光谱与曲线是符合典型活性三原色物理形状的合成数据**，用于打通和验证；
   上线前必须用本厂染料实测校准（方法见第八节清单）。代码与数据格式已按真实数据设计，
   改 `data/seed.json` 或换加载路径即可，不用改代码。
2. **假模型不是真 LLM**：首轮是"只看 D65 Lab 的粗线性反解"（故意偏弱，用来演示闸口价值），
   复样轮是 K/S 全光谱 NNLS 修正。接真实本地模型后，配方质量由模型决定，
   但**折算与闸口一道都不会少**。
3. **测色仪直连/文件解析未做**：目前接受 35 点反射率 JSON/网页粘贴；
   已提供任意波长→标准网格的重采样工具 `color.ResampleReflectance`（带测试），
   下一步加 Datacolor/X-Rite 导出文件导入器即可。
4. **TL84 SPD 是工程近似表**（4000K 底谱+汞线/荧光粉峰，代码里标了 `Approx`）；
   D65 用标准表、A 用 Planck 2856K 解析式。正式判定建议替换成对色灯箱各通道实测 SPD。
5. **MI 是工程化指标**（主光源 Lab 最小修剪后的次光源 ΔE00），不是完整 CMCC 全套；
   对"会不会同色异谱超标"这个车间问题足够，阈值按本厂客户标准标定。
6. 未做账号权限、多用户、MES/ERP 对接、染色升温工艺曲线下发、条码/电子秤集成；
   会话是单机 JSON 文件存储（带原子写），适合打样间单岗使用。

**一个关键设计取舍**：闸口判定的是**内核折算后配方的正算光谱**，不是模型自报的颜色；
模型即使返回"我觉得很准"也无效。连续 3 轮不过闸口，任务自动标记 `escalated`
（需人工/加染料），系统不会把过不了多光源的配方当合格单放出——演示场景 B 专门验证了这条。

---

## 二、架构与数据流

```
                        车间内网（无外网）
 ┌──────────────────────────────────────────────────────────────────────┐
 │  浏览器操作台 (内嵌单文件 HTML/JS, :8080)                            │
 │        │  REST/JSON                                                 │
 │        ▼                                                            │
 │  cmd/server  ── internal/api (路由/内嵌网页)                          │
 │        │                                                            │
 │        ▼                                                            │
 │  internal/app (编排：建任务→组上下文→调模型→折算→闸口→存轮次)        │
 │   ┌──────────────┬───────────────┬────────────────────────────┐    │
 │   ▼              ▼               ▼                            ▼    │
 │ internal/model  internal/recipe  internal/session      internal/catalog
 │  · OpenAI 兼容   · Plan 用量折回  · Session/Round/Trial   · 染料/批号
 │  · 提示词+历史   · Gate 多光源+MI  · JSON 持久化           · 上染率网格
 │   │              ▲               ▲                            │    │
 │   │ HTTP         │ 正算光谱      │ 轮次/实测                    │    │
 │   ▼              │               │                            │    │
 │ cmd/mockllm ── internal/mockgen（假应答脑：Lab粗估 / 光谱NNLS修正）  │
 │  (:8099, /v1/chat/completions)                                     │
 │                                                                      │
 │  颜色内核 internal/color：光谱→XYZ→Lab→CIEDE2000；KM；三光源          │
 │  匹配内核 internal/match：NNLS / 光谱反解 / 残差修正                   │
 │  曲线 internal/curve：二维双线性插值                                  │
 └──────────────────────────────────────────────────────────────────────┘
        将来：把 -model 换成 http://127.0.0.1:11434/v1 (Ollama)
              或 llama.cpp / vLLM 的 OpenAI 兼容地址，其余不变
```

一轮打样的数据流：

1. 操作工在网页选客户色样（或粘贴测色光谱）、面料底色、浴比/温度/投布量、各染料当前批号、阈值。
2. `POST /api/sessions` 建任务；`POST /api/sessions/{id}/generate` 发起一轮。
3. `app` 把目标光谱、底色、三染料 K/S 系数（**已乘所选批号 tint**）、上染率网格、
   批号力份、阈值和**历史轮次**渲染成提示词（结构化 JSON + 中文摘要）。
4. 模型（假服务或真实本地模型）返回 `components[{dye_id, amount}] + rationale + changes`。
   `amount` 语义固定为**标准工况（1:10、60℃、标准批）等效用量 w0，单位 %owf**。
5. `recipe.Plan` 逐染料折回：`η=U(LR,T)/U(10,60)`（曲线插值），
   `w = w0/(η·s_batch)`，克数 `= w% × 投布kg × 10`；并用 K/S 加和正算预测光谱。
6. `recipe.Evaluate` 在 D65/TL84/A 下算 ΔE00、MI、光谱 RMSE/波段偏差，出通过/拦截与中文原因。
7. 轮次（提案原文、称量单、报告、发送的提示词）落盘；实物复样后 `POST .../trial`
   录入实测光谱（演示可用预测光谱做数字孪生），下一轮自动带入。

---

## 三、目录结构

```
workspace/
├── go.mod                      # module dyeassist，仅标准库
├── Makefile                    # fmt/vet/test/build/seed/demo/mock/server
├── README.md
├── data/seed.json              # 由 cmd/genseed 导出的厂级目录（可编辑/替换为实测数据）
├── cmd/
│   ├── server/main.go         # 助手 HTTP 服务 + 内嵌网页（:8080）
│   ├── mockllm/main.go        # 本地假应答模型服务（:8099，OpenAI 兼容）
│   ├── demo/main.go           # 端到端双场景演示（进程内假脑，冒烟用）
│   └── genseed/main.go       # 内置种子 -> data/seed.json
└── internal/
    ├── color/                  # 光谱/光源/CMF、XYZ/Lab、CIEDE2000、KM、闸口指标、重采样
    ├── curve/                  # 规则二维网格双线性插值
    ├── catalog/                # 染料/批号/上染曲线/底色/色样 类型 + JSON 加载 + 确定性种子
    ├── match/                  # NNLS（Lawson-Hanson）、光谱用量反解、残差修正
    ├── recipe/                 # Proposal/Plan 折算称量单、Gate 多光源/MI 报告
    ├── session/                # 任务/轮次/复样模型 + 线程安全 JSON 存储
    ├── model/                  # 协议类型、提示词与历史渲染、OpenAI 兼容客户端、JSON 解析
    ├── mockgen/                # 假模型脑（首轮 Lab 粗估；复样光谱 NNLS）
    ├── app/                    # 用例编排 Service
    └── api/                    # HTTP 路由 + internal/api/web/index.html 操作台
```

---

## 四、快速开始

要求 Go 1.22+（开发机为 Go 1.27）。无需联网下载依赖。

### 方式 A：一条命令看端到端演示（推荐先看）

```bash
go run ./cmd/demo
```

跑两个场景并打印完整折算单与闸口报告：

- **场景 A 枣红**：首轮弱模型粗配方被三光源闸口拦下（D65 ΔE≈28）→ 写入模拟复样 →
  第 2 轮带历史做全光谱修正 → **D65/TL84/A ΔE≈0.02/0.02/0.08，全部通过**；
  同时打印第 2 轮送给模型的"复样历史"上下文。常规色场景不收敛时退出码为 1（可做 CI 冒烟）。
- **场景 B 灰紫高同色异谱风险样**：光谱不在三原色能力空间，连续 3 轮 ΔE 7~9、MI 2.4~5.8
  超标 → 任务标记 `escalated`，提示加染料/放宽标准/人工比对，**不放行**。

### 方式 B：起完整服务 + 假模型，用网页操作台

```bash
make seed          # 生成 data/seed.json（也可跳过，server 找不到文件会用内置种子）
make mock          # 终端 1：假应答模型 http://127.0.0.1:8099
make server        # 终端 2：助手 http://localhost:8080
```

浏览器打开 <http://localhost:8080>：选"枣红"色样 → 设浴比 1:12、55℃、120kg、
选三个当前进厂批 → "创建任务并生成首轮配方" → 看闸口拦截 →
点"用预测光谱模拟复样" → （可填本轮指令）"带历史发起复样修订" → 看二轮通过与称量单。

不想开两个进程时，用进程内假脑（单进程、单二进制也能跑全套）：

```bash
make server-inproc
# 或：go run ./cmd/server -model inprocess
```

### 方式 C：测试与构建

```bash
make test          # go test -count=1 ./...
make vet fmt
make build         # 产物在 bin/：dyeassist-server / dyeassist-mockllm / dyeassist-demo / genseed
```

### HTTP API 速览

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/health` | 服务与模型模式 |
| GET | `/api/catalog` | 染料/批号/曲线/色样目录 |
| GET | `/api/sessions` | 任务列表 |
| POST | `/api/sessions` | 建任务（`target_id` 或 35 点 `target_reflectance`） |
| GET | `/api/sessions/{id}` | 任务详情（含全部轮次/报告/实测/提示词） |
| POST | `/api/sessions/{id}/generate` | 一轮模型提议+折算+闸口（body 可带 `note`） |
| POST | `/api/sessions/{id}/trial` | 录入复样实测光谱（`reflectance` 35 点；`simulated:true` 用本轮预测） |

curl 示例：

```bash
curl -s localhost:8080/api/sessions | head
curl -s -X POST localhost:8080/api/sessions -H 'Content-Type: application/json' -d '{
  "color_name":"枣红","target_id":"t-wine","liquor_ratio":12,"temp_c":55,"fabric_mass_kg":120}'
curl -s -X POST localhost:8080/api/sessions/<ID>/generate -H 'Content-Type: application/json' -d '{}'
```

---

## 五、核心计算规则（车间可据此核对代码）

### 1. 颜色链路

- 光谱网格 λ = 360,370,…,700 nm（35 点）。反射率 R(λ) 经 CIE 1931 2° 配色函数与光源 SPD
  积分得 XYZ（各光源用自身白场归一，完美反射体在任何光源下都是 Lab(100,0,0)，有测试守护）。
- Lab 用标准非线性 f(t)；色差用 **CIEDE2000（kL=kC=kH=1）**。
- 内置光源：`D65` 标准 10nm SPD 表；`A` 为 2856K Planck 黑体谱（橱窗钨丝暖光）；
  `TL84` 为工程近似（日光灯/商场荧光）。网页与报告按 `D65 → TL84 → A` 顺序核对，
  第一个为主光源。

### 2. Kubelka–Munk 与配方正算

```
K/S(λ) = (1-R)² / (2R)          （反射率 → KM 函数量）
R(λ)   = 1 + KS - √(KS² + 2KS)  （反函数）
(K/S)_pred(λ) = (K/S)_底布(λ) + Σ_i w0_i · a_i(λ) · tint_{batch,i}(λ)
```

`a_i(λ)` 是染料 i 在**标准批、标定工况（1:10、60℃）**下每 1 %owf 称量对应的 ΔK/S
（由本厂标准染色实测反推）。混色在 K/S 空间对用量线性，因此光谱反解用非负最小二乘
（自实现 Lawson–Hanson 活跃集 NNLS，35×3 规模），假模型复样轮与风险样分析都用它。

### 3. 用量折回（你强调的非线性曲线）

每支染料一张实测网格 `U[LR][T]`（种子为 浴比 6/10/15/20 × 温度 40/60/80/95）。
任意工况双线性插值，网格外端点钳制：

```
η_i(LR,T) = U_i(LR,T) / U_i(10,60)          # 相对标定锚点的上染率比
s_i       = 所选批号力份（标准批=1.00，进厂批如实测 0.97/1.03…）
w_i(实际称量 %owf) = w0_i(模型等效量) / (η_i · s_i)
g_i(克) = w_i % × 投布kg × 10                # 例：w=1.25%、120kg → 1500g
```

数值例子（演示场景 A，红染料 R2411，LR12/T55）：插值 U=82.9%，标定 U₀=88%，
η=0.942，批号 s=0.97，模型 w0=1.144 → 实际 w=1.144/(0.942×0.97)=1.252 %owf，
120kg 布称 **1502 g**。测试 `TestCorrectionChainInvariant` 证明：
**无论工况/批号怎么折，w0 正算光谱与目标一致到 RMSE<1e-9**——折算只改"称多少"，不改颜色。

批号的**光谱色相偏差** `tint(λ)`（如蓝批 B2410 在 575nm 略强、635nm 略弱）
不做标量折算，而是乘进 `a_i(λ)`，让模型匹配与闸口正算都看到该批号的真实谱形。

### 4. 闸口与同色异谱判定

- 对折算后配方的预测光谱，在每个光源算 `ΔE00(客户样Lab, 配方Lab)`，
  要求 `ΔE ≤ MaxDeltaE`（默认 1.5，车间可按客户标准调 1.0/2.0）。
- MI：把配方三用量在主光源（D65）下做阻尼高斯-牛顿 Lab 最小修剪（仅诊断，不改下发配方），
  再算修剪后在 TL84/A 下的 ΔE00，要求 `MI ≤ MaxMI`（默认 1.0）。
  场景 B 中 D65 可修剪到残差≈0，但 TL84/A 的 MI 仍有 5.8/2.4——
  这正是"灯下对不上"的量化证据。
- 另输出光谱 RMSE、最大偏差波长、7 个色段（紫/蓝/青/绿/黄/橙/红）平均偏差与方向，
  自动生成中文拦截原因，既给操作工看，也进入下一轮模型上下文。
- 裁决是硬门：`Report.Pass` 为假时任务不能标记通过；连续 3 轮不过 → `escalated`。

### 5. 复样上下文协议

`POST .../generate` 组装的 `model.Request` 中 `history[]` 每轮包含：
模型建议等效量、模型声明的 `changes(from→to,reason)`、系统折算实际称量、
闸口各光源 ΔE 与 MI、复样实测各光源 ΔE 与 35 点光谱、人工 `trial.changes`、备注。
提示词同时给出机器可读 JSON（假服务解析它；真实模型也能消费）和
`【复样历史摘要】` 中文段落（保证小模型也能读到"上一轮改了什么"）。
每轮完整提示词随会话存盘，网页可展开审计。

---

## 六、接入车间本地真实模型

假服务只是占位。任何提供 OpenAI 兼容 `/v1/chat/completions` 的本地推理服务都可直接替换：

```bash
# Ollama（先 ollama pull 一个本地模型，如 qwen2.5:7b）
go run ./cmd/server -model http://127.0.0.1:11434/v1 -model-name qwen2.5:7b

# llama.cpp server / vLLM / LM Studio 同理，-model 填其 OpenAI 基址
go run ./cmd/server -model http://127.0.0.1:8080/v1 -model-name local-model
```

约定不变：系统提示要求模型**只输出** `{components,rationale,changes}` JSON；
客户端容忍 ```json 围栏和前后解释（`model.ParseProposal` 有测试）；
模型给的 `amount` 仍是标准工况等效 w0，折算与闸口照旧。建议优先选支持 JSON 稳定输出、
上下文 ≥8k 的模型；35 点×3 染料光谱 + 历史的提示词约 3–6k token。
若真实模型首轮质量不如假脑的 NNLS，也可以把 `internal/mockgen` 的光谱匹配作为
"模型提议的兜底/校验"保留在服务侧——架构上 `model.Proposer` 接口可以任意组合
（例如"LLM 出比例 + NNLS 校总量"），这是后续增强点。

---

## 七、离线部署到打样间机器

1. 在有 Go 的机器上 `make build`（或 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/server`
   交叉编译；车间若是 Windows 用 `GOOS=windows`）。产物 `bin/dyeassist-server`
   内嵌网页与内置种子目录，**单文件即可运行**：
   `./dyeassist-server -addr :8080 -model inprocess -store /data/sessions.json`
   （用进程内假脑先顶着）；要独立假模型就再部署 `dyeassist-mockllm` 并加 `-model http://127.0.0.1:8099`。
2. 把实测校准后的 `seed.json` 放在工作目录 `data/seed.json`（或用 `-data` 指定）；
   不存在时自动回退内置种子并打日志。
3. 用 systemd/launchd/Windows 服务或开机脚本常驻；打样间电脑浏览器访问 `http://本机IP:8080`。
4. `var/sessions.json`（或 `-store` 路径）是全部任务与审计记录，原子写（tmp+rename），
   定期备份该文件与 `data/seed.json` 即可。
5. 全程不访问外网；如需把模型换成 GPU 机器上的本地服务，`-model` 填内网地址即可，
   注意不要把端口暴露到车间网外。

---

## 八、投产前实测校准清单（把合成种子换成本厂数据）

代码不校验数据的"物理真实性"，以下数据必须由工艺/测色员实测填入 `data/seed.json`：

1. **染料 K/S 系数 `ks_coeff`（每支染料 35 点）**：在标定工况（1:10、60℃、本厂标准工艺
   助剂）下，用标准批染 3–5 个浓度（如 0.2/0.5/1.0/2.0 %owf），测色仪测反射率，
   由 `a_i(λ) = [KS(浓度c) − KS(底布)] / c`（多点可线性拟合）得到；三原色各一套。
   若浓度- K/S 线性不好，可把系数升级为浓度相关曲线（内核已按线性设计，扩展点明确）。
2. **上染率网格 `uptake.matrix`**：按本厂实际浴比档位（如 8/10/15/20）与温度点
   （如 40/60/80/95）做残液吸光度法或萃取法测上染率，填矩阵；`ref_liquor_ratio/ref_temp_c`
   设为系数标定工况，保证 η=1 锚点一致。
3. **批号数据 `batches`**：每批进厂做力份比对（标准染色同浓度比 K/S/得色）填 `strength`；
   有条件测批号光谱偏差填 `tint`（相对标准批同浓度 ΔK/S 谱的比值，归一到力份之外的形状差）。
4. **光源 SPD**：用对色灯箱的 D65/TL84/A 通道实测 SPD（或测色软件导出）替换
   `internal/color/spectrum.go` 中的近似表并去掉 `Approx` 标记；观察员角度按本厂仪器
   （通常 10° 或 2°）核对 CMF 表。
5. **阈值标定**：用本厂历史合格/争议样统计 ΔE00 与 MI 分布，定 `max_delta_e/max_mi`
   （默认 1.5/1.0 是保守起点，客户标准可能要求 1.0 或按光源分别设限——配置已支持统一阈值，
   后续可扩展为按光源阈值）。
6. **测色数据口径**：统一仪器、校准白板、孔径、UV 设臵（荧光染料需注意 UV 含量）、
   测光方式（d/8 含镜面/排除镜面），并把仪器输出波长重采样到 35 点网格
   （用 `color.ResampleReflectance`）。

---

## 九、已知限制与建议的后续路线

- **仪器/文件导入**：加 CSV/Excel/Datacolor `.qtx`/X-Rite 导出解析 + 重采样 + 网页粘贴校验向导。
- **模型层增强**：接真实本地 LLM 后，可加"LLM 提议 → NNLS 光谱校量 → 闸口"的混合策略、
  结构化输出约束（grammar/JSON mode）、多模型 A/B；把 `mockgen` 的匹配器做成 `Proposer` 装饰器。
- **配色能力扩展**：目前按三原色 + 任意目录染料设计（NNLS 支持 n 支），可加入
  荧光/白墨/黑灰、同色系多支、浓度非线性、透明度/织物结构（散射 S 不可忽略时用完整
  双常数 KM 而非 K/S 加和）、混纺底色。
- **复样闭环自动化**：支持导入复样测色后自动生成残差修正建议（`match.ResidualCorrection`
  已实现并有测试，可接到 API/网页一键"按残差修一轮"）。
- **工程化**：多用户与权限（打样员/主管审批放行）、操作审计、任务导出 PDF 配方单、
  电子秤/配料系统对接、与 ERP/MES 的工单和批号库存联动、PostgreSQL 替代 JSON 存储。
- **颜色科学深化**：完整 CMCC 同色异谱指数、按观察者变体（10°）、含 UV 荧光、
  按光源分别阈值与 ΔECMC/ΔE2000 可切换。

---

## 十、验证记录（本次构建实跑）

- `go vet ./...` 无告警；`gofmt -l` 无输出；`go build ./...` 通过。
- `go test -count=1 ./...`：`color / curve / match / recipe / session(经app) / model /
  mockllm / api / app` 全部 `ok`。
- `go run ./cmd/demo`：场景 A 第 2 轮通过（ΔE00 D65=0.018、TL84=0.022、A=0.076）；
  场景 B 三轮拦截并 `escalated`；进程退出码 0。
- 跨进程 HTTP 联调（mockllm :18099 + server :18080 + curl）：建任务→首轮
  （模型历史=0）→模拟复样→二轮（模型历史=1，changes 正确）→通过，
  会话与完整提示词持久化到 JSON；内嵌网页 200 且无外部引用；内联 JS 通过 `node --check`。

*本项目为可运行的架构骨架与确定性内核；种子数据为合成演示数据，投产请按第八节校准。*
