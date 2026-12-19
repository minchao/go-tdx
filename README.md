# go-tdx

[![tests](https://github.com/minchao/go-tdx/actions/workflows/tests.yml/badge.svg)](https://github.com/minchao/go-tdx/actions/workflows/tests.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/minchao/go-tdx.svg)](https://pkg.go.dev/github.com/minchao/go-tdx)

go-tdx 是 [TDX 運輸資料流通服務平臺](https://tdx.transportdata.tw/)（Transport Data eXchange）的非官方 Go 客戶端庫。

各服務的客戶端以 [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen) 從 TDX 提供的 OpenAPI 3 定義檔產生。

> go-tdx 的前身是 PTX 的客戶端庫 go-ptx。PTX 已於 2022/12/1 停止服務，go-tdx 從 `v0.20.0` 起重新開始，與 go-ptx 不相容。

## 支援的 API

| 套件 | 服務 | Server |
| --- | --- | --- |
| `basic/bus/v2`、`basic/bus/v3` | 公共運輸-公車 | `tdx.ServerBasic` |
| `basic/rail/v2`、`basic/rail/v3` | 公共運輸-軌道 | `tdx.ServerBasic` |
| `basic/air/v2` | 公共運輸-航空 | `tdx.ServerBasic` |
| `basic/ship/v3` | 公共運輸-航運 | `tdx.ServerBasic` |
| `basic/bike/v2` | 公共運輸-自行車 | `tdx.ServerBasic` |
| `basic/tourism/v2` | 觀光資訊（台灣好行） | `tdx.ServerBasic` |
| `basic/common/v2` | 共通資料-公共運輸 | `tdx.ServerBasic` |
| `advanced/bus/v2`、`advanced/bike/v2`、`advanced/rail/v2` | 進階服務（NearBy 等查詢） | `tdx.ServerAdvanced` |
| `tourism/opendata/v2` | 觀光資訊資料庫開放資料 V2（景點、餐廳、旅館、活動） | `tdx.ServerTourism` |

各 API 的說明請參考 [TDX Swagger](https://tdx.transportdata.tw/api-service/swagger)。

## 安裝

```console
go get github.com/minchao/go-tdx
```

## 使用

先到 [TDX 會員中心](https://tdx.transportdata.tw/) 申請 API 金鑰（Client Id 與 Client Secret）。

```go
// 傳入的 ctx 會用於之後每次更新 token，必須長期有效。
httpClient := tdx.NewHTTPClient(context.Background(), os.Getenv("TDX_CLIENT_ID"), os.Getenv("TDX_CLIENT_SECRET"))

client, err := bus.NewClientWithResponses(tdx.ServerBasic, bus.WithHTTPClient(httpClient))
if err != nil {
	log.Fatal(err)
}

top := 10
resp, err := client.CityBusApiRoute2035WithResponse(ctx,
	bus.CityBusApiRoute2035ParamsCityTaipei,
	&bus.CityBusApiRoute2035Params{Format: bus.CityBusApiRoute2035ParamsFormatJSON, Top: &top},
)
if err != nil {
	log.Fatal(err) // 連線失敗，或取得 token 失敗（*oauth2.RetrieveError）
}
if err := tdx.CheckResponse(resp.HTTPResponse, resp.Body); err != nil {
	log.Fatal(err) // API 回傳錯誤狀態，例如 400、401、429（*tdx.APIError）
}
for _, r := range *resp.JSON200 {
	fmt.Println(r.RouteUID, r.RouteName.ZhTw)
}
```

完整範例請參考 [examples](./examples)。

注意事項：

- 同一個程序共用一個 `*http.Client`。它會快取 access token，到期前自動更新；token 被拒絕（`401 invalid token`）時會重新取得一次。
- 錯誤有兩種：取得 token 失敗時，產生的方法會回傳 `error`；API 回傳的錯誤狀態不是 `error`，`JSON200` 會是 `nil`，請用 `tdx.CheckResponse` 檢查。
- 頻率限制：超過時 API 回傳 `429`，client 會依 `Retry-After` 等待後重試（預設最多 3 次，可用 `tdx.WithMaxRetries` 調整）。等待期間受呼叫時傳入的 `ctx` 控制；需要等待的時間超過 `ctx` 的 deadline 時，會立刻回傳該 `429`，不會等到逾時。
  - 想主動避開上限，可用 `tdx.WithRateLimit(5, time.Minute)` 限制送出的頻率。上限依[訂閱方案](https://tdx.transportdata.tw/pricing)而不同，所以沒有預設值；token 端點另有每個 Client ID 每分鐘 20 次的限制，不計入這裡；它只計算同一個 client 的請求，多個程序共用金鑰時仍可能收到 `429`。輪到送出的時間晚於 `ctx` 的 deadline 時，會立刻回傳 `*tdx.RateLimitError`（可用 `errors.As` 取得，`Wait` 是需要等待的時間），請求不會送出。
  - 重試用完仍是 `429` 時，可用 `(*tdx.APIError).RetryAfter()` 取得建議的等待時間。
- `basic/bus/v3` 的一般公車 `City` 端點（例如 `Route/City/{City}`）目前只接受 `Tainan`，其他城市會回傳 `400`，請改用 `basic/bus`（v2）。
- `$top` 沒有預設值：不指定時伺服器會回傳全部資料，資料量大的端點請用 `$top`、`$skip` 分頁。
- 時間欄位都是字串：TDX 的時間格式不一致（例如 `2026-12-19`、`2026-12-19T11:40`），請用 `tdx.ParseTime` 解析；沒有時區的值視為台北時間。
- 方法與型別名稱來自 TDX 定義檔的 `operationId` 與 schema 名稱。
- 測試時可用 `tdx.WithTokenURL` 把 token 端點指向 `httptest.Server`，和 API 一起模擬。

## 開發

需要：

- Go（版本見 `go.mod`）
- GNU Make
- [golangci-lint](https://golangci-lint.run/welcome/install/)（`make lint`）
- [zizmor](https://docs.zizmor.sh/installation/) 與 [shellcheck](https://github.com/koalaman/shellcheck#installing)（`make lint-actions`，修改 `.github/` 時執行）

oapi-codegen 與 actionlint 透過 `go run` 執行，不需要另外安裝；golangci-lint 與 zizmor 需自行安裝，使用最新版即可。只有 oapi-codegen 的版本會影響產生的程式碼，固定在 [Makefile](./Makefile) 開頭。

```console
make help              # 列出所有指令
make spec              # 下載 TDX 定義檔並修正已知問題，寫入 spec/
make generate          # 從 spec/ 產生客戶端（請勿直接執行 go generate）
make lint              # golangci-lint
make lint-actions      # actionlint、zizmor
make test              # 單元測試
make test-integration  # 整合測試，呼叫真實 API
```

產生的程式碼（`*.gen.go`）請勿手動修改。定義檔的修正方式見 [spec/fix.go](./spec/fix.go) 與 [spec/patch.go](./spec/patch.go)。

### 測試

[test/integration](./test/integration) 的每個案例會呼叫一個 API，檢查能否解碼、主要資料是否非空，並記錄回應與定義檔不一致之處。同一組案例有兩種執行方式：

- 離線：用 `testdata/` 裡錄下的真實回應回放，不需要憑證，`make test` 與每次 push、PR 都會執行。
- 真實 API：呼叫 TDX，沒有設定憑證時略過。GitHub Actions 每月執行一次，也可以手動觸發，需要在 repo 設定 `TDX_CLIENT_ID`、`TDX_CLIENT_SECRET` secrets。

```console
TDX_CLIENT_ID=your-id TDX_CLIENT_SECRET=your-secret make test-integration

# 同時把回應錄成離線測試的 fixture
TDX_RECORD=1 TDX_CLIENT_ID=your-id TDX_CLIENT_SECRET=your-secret make test-integration
```

錄製時陣列最多保留 3 筆，email 會換成 `user@example.com`。commit 前請確認 fixture 中沒有個人資料。

### 更新定義檔

GitHub Actions 每月執行 `make spec && make generate`，有異動時自動開 Pull request。合併前請檢查產生的程式碼是否有破壞性變更。

## 更新日誌

請參考 [GitHub Releases](https://github.com/minchao/go-tdx/releases)。

### 發布新版本

推送 `v*` tag 後，[GoReleaser](https://goreleaser.com/) 會依 Conventional Commits 整理上一個 tag 以來的 commit，建立 GitHub Release。版號依上次發布以來的 commit 決定：有 `!`（破壞性變更）或 `feat` 升 minor（1.0 之前），只有 `fix` 升 patch。

```console
git tag v0.21.0
git push origin v0.21.0
```

PR 以 squash merge 合併時，PR 標題會成為 `master` 上的 commit 訊息，所以 PR 標題也要符合 Conventional Commits。

## 問題與合併請求

歡迎透過 [Issues](https://github.com/minchao/go-tdx/issues/new/choose) 與 Pull requests。
