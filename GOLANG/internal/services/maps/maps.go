// Package maps provides Google Maps Platform tools — Places API (New) and
// the Geocoding API. Plain API key, no OAuth.
//
// AGENT NOTE: every Maps Platform request requires a Google Cloud project
// with an ACTIVE BILLING ACCOUNT (a card on file) and the specific API
// enabled ("Places API (New)", "Geocoding API"). Without billing the
// calls fail with REQUEST_DENIED / a 403. There is a monthly free tier
// per API. This is why the tools carry a cost note in their
// descriptions.
//
// There is NO API for local-pack ranking. maps_find_place and
// maps_nearby_search return what Google's Places index knows and how it
// ranks businesses for a point — a strong proxy for local-pack position
// but not the same thing. Do not present it as a rank tracker.
package maps

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"caravelamcp/internal/config"
)

const (
	placesBase   = "https://places.googleapis.com/v1"
	geocodeURL   = "https://maps.googleapis.com/maps/api/geocode/json"
	businessMask = "id,displayName,formattedAddress,internationalPhoneNumber," +
		"nationalPhoneNumber,websiteUri,rating,userRatingCount,types," +
		"primaryTypeDisplayName,location,businessStatus,googleMapsUri," +
		"regularOpeningHours.weekdayDescriptions"
)

func keyErr() error {
	return fmt.Errorf(
		"MAPS_API_KEY (or GOOGLE_API_KEY) not set. Google Maps Platform needs a " +
			"Cloud project with billing enabled and the \"Places API (New)\" and " +
			"\"Geocoding API\" turned on, then a key from " +
			"https://console.cloud.google.com/apis/credentials")
}

// placesRequest calls a Places API (New) endpoint. method+path is e.g.
// "POST /places:searchText" or "GET /places/PLACE_ID". body is nil for
// GET. fieldMask goes in the X-Goog-FieldMask header (required by the
// API); for the search endpoints every field must be prefixed "places.".
func placesRequest(ctx context.Context, method, path string, body any, fieldMask string) (map[string]any, error) {
	if config.MapsAPIKeyFor(config.AccountFromContext(ctx)) == "" {
		return nil, keyErr()
	}

	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, placesBase+path, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Goog-Api-Key", config.MapsAPIKeyFor(config.AccountFromContext(ctx)))
	req.Header.Set("X-Goog-FieldMask", fieldMask)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %s from the Places API: %s", resp.Status, string(data))
	}

	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("parsing Places API response: %w", err)
	}
	return out, nil
}

// --- maps_find_place ---

type FindPlaceArgs struct {
	config.AccountArg
	Query      string `json:"query" jsonschema:"free text, e.g. 'Padaria Real Duque de Caxias'"`
	RegionCode string `json:"region_code,omitempty" jsonschema:"ISO country code to bias results, e.g. 'BR'"`
	MaxResults int    `json:"max_results,omitempty" jsonschema:"1-20, defaults to 5"`
}

// FindPlace runs a Places text search and returns the candidate
// businesses Google knows for the query, ranked as Google ranks them.
func FindPlace(ctx context.Context, args FindPlaceArgs) (any, error) {
	if strings.TrimSpace(args.Query) == "" {
		return nil, fmt.Errorf("maps find_place: query is required")
	}
	n := args.MaxResults
	if n <= 0 || n > 20 {
		n = 5
	}
	body := map[string]any{"textQuery": args.Query, "maxResultCount": n}
	if args.RegionCode != "" {
		body["regionCode"] = args.RegionCode
	}
	out, err := placesRequest(ctx, http.MethodPost, "/places:searchText", body, prefixMask(businessMask))
	if err != nil {
		return nil, fmt.Errorf("maps find_place: %w", err)
	}
	return out, nil
}

// --- maps_place_details ---

type PlaceIDArgs struct {
	config.AccountArg
	PlaceID string `json:"place_id" jsonschema:"a Places API place id, e.g. 'ChIJ...'"`
}

// PlaceDetails returns the full public profile Google holds for one
// business: name, address, phone, website, hours, rating, review count,
// categories, coordinates.
func PlaceDetails(ctx context.Context, args PlaceIDArgs) (any, error) {
	if strings.TrimSpace(args.PlaceID) == "" {
		return nil, fmt.Errorf("maps place_details: place_id is required")
	}
	out, err := placesRequest(ctx, http.MethodGet, "/places/"+url.PathEscape(args.PlaceID), nil, businessMask)
	if err != nil {
		return nil, fmt.Errorf("maps place_details: %w", err)
	}
	return out, nil
}

// --- maps_nearby_search ---

type NearbySearchArgs struct {
	config.AccountArg
	Latitude     float64 `json:"latitude" jsonschema:"centre-point latitude in decimal degrees"`
	Longitude    float64 `json:"longitude" jsonschema:"centre-point longitude in decimal degrees"`
	RadiusM      float64 `json:"radius_m" jsonschema:"search radius in metres, 1-50000"`
	IncludedType string  `json:"included_type,omitempty" jsonschema:"a Places type, e.g. 'restaurant', 'bakery', 'plumber'"`
	MaxResults   int     `json:"max_results,omitempty" jsonschema:"1-20, defaults to 10"`
}

// NearbySearch returns the businesses Google ranks around a point —
// useful for seeing the local competitive set.
func NearbySearch(ctx context.Context, args NearbySearchArgs) (any, error) {
	radius := args.RadiusM
	if radius <= 0 || radius > 50000 {
		radius = 1000
	}
	n := args.MaxResults
	if n <= 0 || n > 20 {
		n = 10
	}
	body := map[string]any{
		"maxResultCount": n,
		"locationRestriction": map[string]any{
			"circle": map[string]any{
				"center": map[string]any{"latitude": args.Latitude, "longitude": args.Longitude},
				"radius": radius,
			},
		},
	}
	if args.IncludedType != "" {
		body["includedTypes"] = []string{args.IncludedType}
	}
	out, err := placesRequest(ctx, http.MethodPost, "/places:searchNearby", body, prefixMask(businessMask))
	if err != nil {
		return nil, fmt.Errorf("maps nearby_search: %w", err)
	}
	return out, nil
}

// --- maps_geocode ---

type GeocodeArgs struct {
	config.AccountArg
	Address string `json:"address" jsonschema:"a street address or place name to resolve to coordinates"`
}

// Geocode resolves an address to coordinates and a canonical formatted
// address — for NAP / citation consistency checks.
func Geocode(ctx context.Context, args GeocodeArgs) (any, error) {
	if config.MapsAPIKeyFor(config.AccountFromContext(ctx)) == "" {
		return nil, keyErr()
	}
	if strings.TrimSpace(args.Address) == "" {
		return nil, fmt.Errorf("maps geocode: address is required")
	}

	q := url.Values{}
	q.Set("address", args.Address)
	q.Set("key", config.MapsAPIKeyFor(config.AccountFromContext(ctx)))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, geocodeURL+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("maps geocode: parsing response: %w", err)
	}
	// The Geocoding API returns HTTP 200 with a status field even on error.
	if s, _ := out["status"].(string); s != "OK" && s != "ZERO_RESULTS" {
		msg, _ := out["error_message"].(string)
		return nil, fmt.Errorf("maps geocode: %s %s", s, msg)
	}
	return out, nil
}

// prefixMask turns "id,displayName" into "places.id,places.displayName"
// for the search endpoints, which nest results under "places".
func prefixMask(mask string) string {
	parts := strings.Split(mask, ",")
	for i, p := range parts {
		parts[i] = "places." + strings.TrimSpace(p)
	}
	return strings.Join(parts, ",")
}
