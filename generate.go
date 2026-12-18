package tdx

// Run via "make generate", which sets OAPI_CODEGEN_VERSION.
//go:generate -command oapi-codegen go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@${OAPI_CODEGEN_VERSION}
//go:generate oapi-codegen -config basic/bus/v2/cfg.yaml spec/basic/bus.v2.json
//go:generate oapi-codegen -config basic/bus/v3/cfg.yaml spec/basic/bus.v3.json
//go:generate oapi-codegen -config basic/rail/v2/cfg.yaml spec/basic/rail.v2.json
//go:generate oapi-codegen -config basic/rail/v3/cfg.yaml spec/basic/rail.v3.json
//go:generate oapi-codegen -config basic/air/v2/cfg.yaml spec/basic/air.v2.json
//go:generate oapi-codegen -config basic/ship/v3/cfg.yaml spec/basic/ship.v3.json
//go:generate oapi-codegen -config basic/bike/v2/cfg.yaml spec/basic/bike.v2.json
//go:generate oapi-codegen -config basic/tourism/v2/cfg.yaml spec/basic/tourism.v2.json
//go:generate oapi-codegen -config basic/common/v2/cfg.yaml spec/basic/common.v2.json
//go:generate oapi-codegen -config advanced/bus/v2/cfg.yaml spec/advanced/bus.v2.json
//go:generate oapi-codegen -config advanced/bike/v2/cfg.yaml spec/advanced/bike.v2.json
//go:generate oapi-codegen -config advanced/rail/v2/cfg.yaml spec/advanced/rail.v2.json
//go:generate oapi-codegen -config tourism/opendata/v2/cfg.yaml spec/tourism/opendata.v2.json
