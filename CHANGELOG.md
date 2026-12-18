# Changelog
本專案所有的顯著修改都將記錄在此文件中。

文件依照 [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) 所描述的格式撰寫，
版本號碼格式依照 [Semantic Versioning](https://semver.org/spec/v2.0.0.html)。

go-tdx 的前身 go-ptx（`v0.1.0`–`v0.15.0`）的紀錄請見 git 歷史。

## [Unreleased]

### Added
- TDX 客戶端：以 oapi-codegen 從 TDX OpenAPI 3 定義檔產生公車、軌道、航空、航運、自行車、觀光、共通資料、進階服務與觀光資訊資料庫的客戶端。
- `tdx.NewHTTPClient`：OAuth2 client credentials 認證，token 被拒時重取，`429` 時依 `Retry-After` 重試。
- `tdx.CheckResponse`、`tdx.APIError`、`tdx.ParseTime`。
