package tests

import (
	"context"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
)

// visitCard shows what a block reads off the request and the site identity.
type visitCard struct{}

func (visitCard) Kind() string               { return "VisitCard" }
func (visitCard) Form(*admin.S) []admin.Node { return nil }
func (visitCard) Resolve(rc *cms.ResolveContext, _ cms.Input) (map[string]any, error) {
	// What a helper made for JSON routes too reads: a plain context.
	ctx := context.WithValue(rc, visitKey{}, true)
	locales, inPage := cms.LocalesOf(ctx)
	images, err := cms.From(ctx).MediaImages(ctx, []int64{7, 99})
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"locale":     locales.Locale,
		"fallback":   locales.Fallback,
		"inPage":     inPage,
		"images":     len(images),
		"imageSrc":   images[7].Src,
		"kind":       rc.Query("kind"),
		"hasRequest": rc.Request() != nil,
		"identity":   rc.Identity(),
		"currency":   rc.Setting("shop.currency"),
		"banner":     rc.Setting("shop.banner"),
		"apiKey":     rc.Setting("shop.api_key"),
		"siteName":   rc.Setting("site.name"),
	}, nil
}

type visitKey struct{}

func visitCardClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Blocks = append(c.Blocks, visitCard{}) }, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "landing")
	settings := map[string]string{
		"seo.identity.type":                `"local_business"`,
		"seo.identity.subtype":             `"Restaurant"`,
		"seo.identity.name":                `"Acme Bistro"`,
		"seo.identity.legal_name":          `"Acme LLC"`,
		"seo.identity.address.street":      `{"en":"1 Main St","uk":"вул. Головна, 1"}`,
		"seo.identity.address.locality":    `{"en":"Kyiv","uk":"Київ"}`,
		"seo.identity.address.country":     `"ua"`,
		"seo.identity.address.postal_code": `"01001"`,
		"seo.identity.geo.latitude":        `"50.45"`,
		"seo.identity.geo.longitude":       `30.52`,
		"seo.identity.opening_hours":       `[{"days":["Saturday","Monday"],"opens":"09:00","closes":"18:00"},{"days":["Sunday"],"opens":"9am","closes":"18:00"}]`,
	}
	exec(t, client, func() error {
		ctx := client.Context()
		for key, value := range settings {
			if _, err := db.Table("tbtop_settings").WhereEq("key", key).Delete(ctx); err != nil {
				return err
			}
			if err := db.Table("tbtop_settings").Insert(ctx, db.Values{"key": key, "value": value}); err != nil {
				return err
			}
		}
		if err := db.Table("tbtop_media").Insert(ctx, db.Values{
			"id": 7, "name": "cat", "disk": "public", "path": "media/cat.jpg", "mime": "image/jpeg", "size": 10,
		}); err != nil {
			return err
		}
		_, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(ctx, db.Values{
			"content": `[{"id":"visit","kind":"VisitCard","active":true,"data":{}}]`,
		})

		return err
	})
	staleContent(t, client)

	return client
}

func visitCardProps(t *testing.T, client *laraveltest.Client, uri string) map[string]any {
	t.Helper()
	render := inertiaProps(t, client, uri)["render"].(map[string]any)
	block, ok := render["elements"].(map[string]any)["visit"].(map[string]any)
	if !ok {
		t.Fatalf("%s renders no VisitCard: %v", uri, render)
	}

	return block["props"].(map[string]any)
}

// A block reads the request's query (?kind=, ?page=) through the resolve
// context, without asserting its context to *web.Request.
func TestABlockReadsTheRequestQuery(t *testing.T) {
	client := visitCardClient(t)

	props := visitCardProps(t, client, "/about-us?kind=news&page=2")
	if props["kind"] != "news" || props["hasRequest"] != true {
		t.Fatalf("kind = %v, hasRequest = %v; want news and true", props["kind"], props["hasRequest"])
	}
	if props := visitCardProps(t, client, "/about-us"); props["kind"] != "" {
		t.Fatalf("kind without a query = %q, want empty", props["kind"])
	}
}

// A context made from the resolve context (a helper shared with JSON routes
// takes a plain context.Context) still knows the page's locales and reads
// media with the page's loads; outside a page it knows no locales.
func TestAContextMadeFromTheResolveContextKeepsThePage(t *testing.T) {
	client := visitCardClient(t)

	props := visitCardProps(t, client, "/uk/pro-nas")
	if props["inPage"] != true || props["locale"] != "uk" || props["fallback"] != "en" {
		t.Fatalf("locales = %v/%v in page %v; want uk/en", props["locale"], props["fallback"], props["inPage"])
	}
	if props["images"] != float64(1) || props["imageSrc"] != "/storage/media/cat.jpg" {
		t.Fatalf("images = %v %v; want the one library item", props["images"], props["imageSrc"])
	}
	if _, ok := cms.LocalesOf(client.Context()); ok {
		t.Fatal("a context outside a page knows locales")
	}
}

// A block reads the site identity as the JSON-LD claims it: translated
// address, a country code only when valid, coordinates and the valid opening
// hours with their days in week order.
func TestABlockReadsTheSiteIdentityInThePageLocale(t *testing.T) {
	client := visitCardClient(t)

	identity := visitCardProps(t, client, "/uk/pro-nas")["identity"].(map[string]any)
	if identity["kind"] != "local_business" || identity["schemaType"] != "Restaurant" || identity["name"] != "Acme Bistro" || identity["legalName"] != "Acme LLC" {
		t.Fatalf("identity = %v", identity)
	}
	address := identity["address"].(map[string]any)
	if address["street"] != "вул. Головна, 1" || address["locality"] != "Київ" || address["country"] != "UA" || address["postalCode"] != "01001" {
		t.Fatalf("address = %v", address)
	}
	geo := identity["geo"].(map[string]any)
	if geo["latitude"] != 50.45 || geo["longitude"] != 30.52 {
		t.Fatalf("geo = %v", geo)
	}
	hours := identity["openingHours"].([]any)
	if len(hours) != 1 {
		t.Fatalf("opening hours = %v, want the one valid row", hours)
	}
	row := hours[0].(map[string]any)
	if days := row["days"].([]any); len(days) != 2 || days[0] != "Monday" || days[1] != "Saturday" || row["opens"] != "09:00" {
		t.Fatalf("hours row = %v", row)
	}
}

// A block reads a setting for the request: a host group's default until it is
// saved, a translatable one in the page's locale, never a sealed secret.
func TestABlockReadsASettingForTheRequest(t *testing.T) {
	client := visitCardClient(t)
	if props := visitCardProps(t, client, "/about-us"); props["currency"] != "EUR" || props["banner"] != nil {
		t.Fatalf("unsaved: currency = %v, banner = %v; want the default EUR and nil", props["currency"], props["banner"])
	}

	setSetting(t, client, "shop.currency", `"UAH"`)
	setSetting(t, client, "shop.banner", `{"en":"Free shipping","uk":"Безкоштовна доставка"}`)
	setSetting(t, client, "shop.api_key", `"sealed"`)
	setSetting(t, client, "site.name", `"Acme"`)
	staleContent(t, client)

	props := visitCardProps(t, client, "/about-us")
	if props["currency"] != "UAH" || props["banner"] != "Free shipping" || props["apiKey"] != nil || props["siteName"] != "Acme" {
		t.Fatalf("saved: currency = %v, banner = %v, apiKey = %v, siteName = %v", props["currency"], props["banner"], props["apiKey"], props["siteName"])
	}
	if props := visitCardProps(t, client, "/uk/pro-nas"); props["banner"] != "Безкоштовна доставка" {
		t.Errorf("uk banner = %v", props["banner"])
	}
}
