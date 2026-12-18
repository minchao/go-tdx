// Command busroute lists some city bus routes of Taipei.
//
// Set TDX_CLIENT_ID and TDX_CLIENT_SECRET to your TDX API key before running:
//
//	go run ./examples/busroute
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"

	"golang.org/x/oauth2"

	"github.com/minchao/go-tdx"
	bus "github.com/minchao/go-tdx/basic/bus/v2"
)

func main() {
	// The context is kept for refreshing tokens, so it must be long-lived.
	httpClient := tdx.NewHTTPClient(context.Background(), os.Getenv("TDX_CLIENT_ID"), os.Getenv("TDX_CLIENT_SECRET"))

	client, err := bus.NewClientWithResponses(tdx.ServerBasic, bus.WithHTTPClient(httpClient))
	if err != nil {
		log.Fatal(err)
	}

	// The server does not apply a default $top: set one to page large lists.
	top := 10
	resp, err := client.CityBusApiRoute2035WithResponse(context.Background(),
		bus.CityBusApiRoute2035ParamsCityTaipei,
		&bus.CityBusApiRoute2035Params{Format: bus.CityBusApiRoute2035ParamsFormatJSON, Top: &top},
	)
	var tokenErr *oauth2.RetrieveError
	if errors.As(err, &tokenErr) {
		log.Fatalf("cannot get an access token, check the API key: %s", tokenErr.ErrorDescription)
	}
	if err != nil {
		log.Fatal(err)
	}
	// Error statuses such as 401 or 429 are not returned as err.
	if err := tdx.CheckResponse(resp.HTTPResponse, resp.Body); err != nil {
		log.Fatal(err)
	}

	for _, r := range *resp.JSON200 {
		fmt.Println(r.RouteUID, r.RouteName.ZhTw)
	}
}
