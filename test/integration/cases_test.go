// Package integration tests the generated clients against the TDX API.
//
// The same cases run in two ways:
//
//   - offline_test.go replays the responses recorded in testdata with
//     httptest. It needs no credentials and runs with "make test".
//   - integration_test.go calls the real API. It runs with
//     "make test-integration", and with TDX_RECORD=1 it also records the
//     responses into testdata.
//
// Each case checks that the request succeeds, that the response decodes and
// that its main data is not empty: a response that does not match the
// specification may decode without error and still lose its data. It also
// compares the response with the specification in spec/ (conformance_test.go)
// and logs, without failing, missing required fields and undeclared fields,
// so that new mismatches can be patched in spec/patch.go.
package integration

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minchao/go-tdx"
	advbike "github.com/minchao/go-tdx/advanced/bike/v2"
	advbus "github.com/minchao/go-tdx/advanced/bus/v2"
	advrail "github.com/minchao/go-tdx/advanced/rail/v2"
	air "github.com/minchao/go-tdx/basic/air/v2"
	bike "github.com/minchao/go-tdx/basic/bike/v2"
	bus "github.com/minchao/go-tdx/basic/bus/v2"
	busv3 "github.com/minchao/go-tdx/basic/bus/v3"
	common "github.com/minchao/go-tdx/basic/common/v2"
	rail "github.com/minchao/go-tdx/basic/rail/v2"
	railv3 "github.com/minchao/go-tdx/basic/rail/v3"
	ship "github.com/minchao/go-tdx/basic/ship/v3"
	tourism "github.com/minchao/go-tdx/basic/tourism/v2"
	opendata "github.com/minchao/go-tdx/tourism/opendata/v2"
)

// apiCase is one API call. The recorded response is testdata/{name}.json.
type apiCase struct {
	name   string
	server string // TDX server URL the client is created with
	path   string // request path below server, checked offline
	run    func(t *testing.T, ctx context.Context, server string, hc *http.Client)
}

// Taipei Main Station, for NearBy queries.
const nearTaipeiMainStation = "nearby(25.047675, 121.517055, 300)"

var cases = []apiCase{
	{
		name: "bus_v2_route", server: tdx.ServerBasic, path: "/v2/Bus/Route/City/Taipei",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(bus.NewClientWithResponses(server, bus.WithHTTPClient(hc)))
			resp, err := c.CityBusApiRoute2035WithResponse(ctx, bus.CityBusApiRoute2035ParamsCityTaipei,
				&bus.CityBusApiRoute2035Params{Format: bus.CityBusApiRoute2035ParamsFormatJSON, Top: ptr(3)})
			routes := *check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(routes) == 0 || routes[0].RouteUID == "" {
				t.Errorf("want routes with RouteUID, got %+v", routes)
			}
		},
	},
	{
		// Both the specification and the API accept only Tainan for the
		// City endpoints. Covers the Items patch in spec/patch.go.
		name: "bus_v3_route", server: tdx.ServerBasic, path: "/v3/Bus/Route/City/Tainan",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(busv3.NewClientWithResponses(server, busv3.WithHTTPClient(hc)))
			resp, err := c.CityBusApiRoute3003WithResponse(ctx, busv3.CityBusApiRoute3003ParamsCityTainan,
				&busv3.CityBusApiRoute3003Params{Format: busv3.CityBusApiRoute3003ParamsFormatJSON, Top: ptr(3)})
			w := check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(w.Routes) == 0 || w.Routes[0].RouteUID == "" {
				t.Errorf("want routes with RouteUID, got %+v", w.Routes)
			}
		},
	},
	{
		name: "rail_v2_thsr_station", server: tdx.ServerBasic, path: "/v2/Rail/THSR/Station",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(rail.NewClientWithResponses(server, rail.WithHTTPClient(hc)))
			resp, err := c.THSRApiStation2120WithResponse(ctx, &rail.THSRApiStation2120Params{Format: rail.THSRApiStation2120ParamsFormatJSON})
			stations := *check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(stations) == 0 || stations[0].StationID == "" {
				t.Errorf("want stations with StationID, got %+v", stations)
			}
		},
	},
	{
		name: "rail_v3_tra_station", server: tdx.ServerBasic, path: "/v3/Rail/TRA/Station",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(railv3.NewClientWithResponses(server, railv3.WithHTTPClient(hc)))
			resp, err := c.StationApiControllerGet3201WithResponse(ctx,
				&railv3.StationApiControllerGet3201Params{Format: railv3.StationApiControllerGet3201ParamsFormatJSON, Top: ptr(3)})
			w := check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(w.Stations) == 0 || w.Stations[0].StationID == "" {
				t.Errorf("want stations with StationID, got %+v", w.Stations)
			}
		},
	},
	{
		// The times are not RFC 3339: covers fix 6.
		name: "air_v2_fids", server: tdx.ServerBasic, path: "/v2/Air/FIDS/Airport/TPE",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(air.NewClientWithResponses(server, air.WithHTTPClient(hc)))
			resp, err := c.AirApiFIDS20151WithResponse(ctx, "TPE",
				&air.AirApiFIDS20151Params{Format: air.AirApiFIDS20151ParamsFormatJSON, Top: ptr(1)})
			fids := *check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(fids) == 0 || fids[0].FIDSDeparture == nil || len(*fids[0].FIDSDeparture) == 0 {
				t.Fatalf("want departures, got %+v", fids)
			}
			if _, err := tdx.ParseTime((*fids[0].FIDSDeparture)[0].FlightDate); err != nil {
				t.Error(err)
			}
		},
	},
	{
		// Covers the Items patch in spec/patch.go.
		name: "ship_v3_authority", server: tdx.ServerBasic, path: "/v3/Ship/Authority",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(ship.NewClientWithResponses(server, ship.WithHTTPClient(hc)))
			resp, err := c.ShipBasicAuthority3236WithResponse(ctx, &ship.ShipBasicAuthority3236Params{Format: ship.ShipBasicAuthority3236ParamsFormatJSON})
			w := check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if w.Authorities == nil || len(*w.Authorities) == 0 || (*w.Authorities)[0].AuthorityCode == "" {
				t.Errorf("want authorities with AuthorityCode, got %+v", w.Authorities)
			}
		},
	},
	{
		// The item type ShipLiveBoards becomes ShipLiveBoardses.
		name: "ship_v3_liveboard", server: tdx.ServerBasic, path: "/v3/Ship/ShipLiveBoard",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(ship.NewClientWithResponses(server, ship.WithHTTPClient(hc)))
			resp, err := c.ShipInternationalLiveBoard3270WithResponse(ctx,
				&ship.ShipInternationalLiveBoard3270Params{Format: ship.ShipInternationalLiveBoard3270ParamsFormatJSON, Top: ptr(3)})
			w := check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(w.ShipLiveBoardses) == 0 {
				t.Errorf("want live boards, got %+v", w)
			}
		},
	},
	{
		name: "bike_v2_station", server: tdx.ServerBasic, path: "/v2/Bike/Station/City/Taipei",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(bike.NewClientWithResponses(server, bike.WithHTTPClient(hc)))
			resp, err := c.BikeApiStation2180WithResponse(ctx, bike.BikeApiStation2180ParamsCityTaipei,
				&bike.BikeApiStation2180Params{Format: bike.BikeApiStation2180ParamsFormatJSON, Top: ptr(3)})
			stations := *check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(stations) == 0 || val(stations[0].StationUID) == "" {
				t.Errorf("want stations with StationUID, got %+v", stations)
			}
		},
	},
	{
		name: "tourism_v2_taiwantrip_eta", server: tdx.ServerBasic, path: "/v2/Tourism/Bus/EstimatedTimeOfArrival/TaiwanTrip",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(tourism.NewClientWithResponses(server, tourism.WithHTTPClient(hc)))
			resp, err := c.TaiwanTripBusApiEstimatedTimeOfArrival2262WithResponse(ctx,
				&tourism.TaiwanTripBusApiEstimatedTimeOfArrival2262Params{Format: tourism.TaiwanTripBusApiEstimatedTimeOfArrival2262ParamsFormatJSON, Top: ptr(3)})
			etas := *check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(etas) == 0 || val(etas[0].RouteUID) == "" {
				t.Errorf("want arrivals with RouteUID, got %+v", etas)
			}
		},
	},
	{
		name: "common_v2_authority", server: tdx.ServerBasic, path: "/v2/Basic/Authority",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(common.NewClientWithResponses(server, common.WithHTTPClient(hc)))
			resp, err := c.BasicApiAuthority2160WithResponse(ctx, &common.BasicApiAuthority2160Params{Format: common.BasicApiAuthority2160ParamsFormatJSON})
			authorities := *check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(authorities) == 0 || authorities[0].AuthorityCode == "" {
				t.Errorf("want authorities with AuthorityCode, got %+v", authorities)
			}
		},
	},
	{
		name: "advanced_bus_v2_stop_nearby", server: tdx.ServerAdvanced, path: "/v2/Bus/Stop/NearBy",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(advbus.NewClientWithResponses(server, advbus.WithHTTPClient(hc)))
			resp, err := c.BusApiStopNearBy2850WithResponse(ctx, &advbus.BusApiStopNearBy2850Params{
				SpatialFilter: nearTaipeiMainStation, Format: advbus.BusApiStopNearBy2850ParamsFormatJSON, Top: ptr(3),
			})
			stops := *check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(stops) == 0 || stops[0].StopUID == "" {
				t.Errorf("want stops with StopUID, got %+v", stops)
			}
		},
	},
	{
		name: "advanced_bike_v2_station_nearby", server: tdx.ServerAdvanced, path: "/v2/Bike/Station/NearBy",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(advbike.NewClientWithResponses(server, advbike.WithHTTPClient(hc)))
			resp, err := c.BikeApiStationAllCityNearBy2870WithResponse(ctx, &advbike.BikeApiStationAllCityNearBy2870Params{
				SpatialFilter: nearTaipeiMainStation, Format: advbike.BikeApiStationAllCityNearBy2870ParamsFormatJSON, Top: ptr(3),
			})
			stations := *check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(stations) == 0 || val(stations[0].StationUID) == "" {
				t.Errorf("want stations with StationUID, got %+v", stations)
			}
		},
	},
	{
		name: "advanced_rail_v2_metro_station_nearby", server: tdx.ServerAdvanced, path: "/v2/Rail/Metro/Station/NearBy",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(advrail.NewClientWithResponses(server, advrail.WithHTTPClient(hc)))
			resp, err := c.MetroApiStationNearBy2110WithResponse(ctx, &advrail.MetroApiStationNearBy2110Params{
				SpatialFilter: nearTaipeiMainStation, Format: advrail.JSON, Top: ptr(3),
			})
			stations := *check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(stations) == 0 || stations[0].StationUID == "" {
				t.Errorf("want stations with StationUID, got %+v", stations)
			}
		},
	},
	{
		// OData collections are wrapped in {"value": [...]}: covers fix 7.
		name: "tourism_opendata_v2_attraction", server: tdx.ServerTourism, path: "/service/odata/V2/Tourism/Attraction",
		run: func(t *testing.T, ctx context.Context, server string, hc *http.Client) {
			c := must(opendata.NewClientWithResponses(server, opendata.WithHTTPClient(hc)))
			resp, err := c.Tourism0101WithResponse(ctx, &opendata.Tourism0101Params{Top: ptr(3)})
			w := check(t, err, resp.HTTPResponse, resp.Body, resp.JSON200)
			if len(val(w.Value)) == 0 || val((*w.Value)[0].AttractionID) == "" {
				t.Errorf("want attractions with AttractionID, got %+v", w.Value)
			}
		},
	},
}

// recordHook is set by integration_test.go to save responses as fixtures.
var recordHook func(t *testing.T, body []byte)

// responses holds the body each case received, keyed by its *testing.T, for
// runCase to check against the specification.
var responses sync.Map

// runCase runs c and returns where its response does not match the
// specification. The mismatches are logged, not reported as failures: TDX
// often adds fields, and missing data is caught by the case itself.
//
// Each call may take minutes when it waits for the rate limit.
func runCase(t *testing.T, c apiCase, server string, hc *http.Client) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	defer responses.Delete(t)
	c.run(t, ctx, server, hc)
	b, ok := responses.Load(t)
	if !ok {
		return nil
	}
	body := b.([]byte)
	if recordHook != nil {
		recordHook(t, body)
	}
	issues, err := conformance(c.server, c.path, body)
	if err != nil {
		t.Error(err)
		return nil
	}
	for _, i := range issues {
		t.Log("specification mismatch:", i)
	}
	return issues
}

// logSummary logs the specification mismatches of all cases together.
func logSummary(t *testing.T, mismatches map[string][]string) {
	t.Helper()
	if len(mismatches) == 0 {
		t.Log("all responses match the specifications")
		return
	}
	names := make([]string, 0, len(mismatches))
	for name := range mismatches {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("responses that do not match the specifications:")
	for _, name := range names {
		b.WriteString("\n  " + name)
		for _, i := range mismatches[name] {
			b.WriteString("\n    - " + i)
		}
	}
	t.Log(b.String())
}

// check fails the test if the call failed or returned an error status, and
// keeps the body for runCase.
func check[T any](t *testing.T, err error, httpResp *http.Response, body []byte, json200 *T) *T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if err := tdx.CheckResponse(httpResp, body); err != nil {
		t.Fatal(err)
	}
	if httpResp.StatusCode != http.StatusOK || json200 == nil {
		t.Fatalf("status %d, JSON200 %v", httpResp.StatusCode, json200)
	}
	responses.Store(t, body)
	return json200
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ptr[T any](v T) *T { return &v }

// val returns the value p points to, or the zero value.
func val[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}
