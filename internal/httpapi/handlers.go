package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"catalog/internal/catalog"
)

const (
	defaultQty = 1
	maxQty     = 10

	// lowStockLimit is the stock level below which the shop shows a warning.
	lowStockLimit = 5
)

type handlers struct {
	store *catalog.Store
}

func money(bani int64, c catalog.Currency) Money {
	return Money{Amount: catalog.Convert(bani, c), Currency: string(c)}
}

// index serves GET /.
//
// @Summary Returns a list of all products.
// @Description The GET / endpoint returns an HTTP 200 response containing the full product catalog. The body includes the total count and a list of product summaries, each with pricing in RON using integer arithmetic for discounts.
// @Produce json
// @Success 200 {object} IndexResponse "Success."
// @Failure 500 {object} ErrorResponse "internal: An unexpected error or panic in the service."
// @x-error-codes {"500": ["internal"]}
// @Router / [get]
func (h *handlers) index(w http.ResponseWriter, _ *http.Request) {
	products := h.store.List()
	resp := IndexResponse{
		Count:    len(products),
		Products: make([]ProductSummary, 0, len(products)),
	}
	for _, p := range products {
		resp.Products = append(resp.Products, ProductSummary{
			ID:       p.ID,
			Slug:     p.Slug,
			Name:     p.Name,
			Category: string(p.Category),
			Price:    money(p.UnitPrice(), catalog.RON),
			InStock:  p.Stock > 0,
			URL:      fmt.Sprintf("/products/%d", p.ID),
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// product serves GET /products/{id}.
//
// @Summary Get product details with optional currency, quantity, and outdated flag.
// @Description This endpoint retrieves a single product by its ID, returning pricing in RON or an optionally specified currency (RON, EUR, HUF, GBP). It calculates the total price based on a requested quantity, which defaults to 1 if omitted. The response includes product metadata, discounted unit prices when applicable, stock availability for the given quantity, and whether the product is outdated.
// @Produce json
// @Param id path int true "The positive integer ID of the product to retrieve." minimum(1)
// @Param currency query string false "The currency code for price conversion. Accepts any letter case and trims whitespace." Enums(RON, EUR, HUF, GBP) default(RON)
// @Param qty query int false "The quantity of the product to include in the total price calculation." minimum(1) maximum(10) default(1)
// @Param allow_outdated query bool false "Whether to return outdated products. If set to false and the product is outdated, a 410 Gone error is returned." default(true)
// @Success 200 {object} ProductResponse "The product is found and parameters are valid."
// @Failure 400 {object} ErrorResponse "invalid_id: The ID parameter is not an integer or less than 1. invalid_currency: The currency parameter is provided but not one of RON, EUR, HUF, or GBP. invalid_qty: The qty parameter is not an integer or outside the range [1, 10]. invalid_allow_outdated: The allow_outdated parameter is provided but not a valid boolean."
// @Failure 404 {object} ErrorResponse "product_not_found: No product exists with the given ID."
// @Failure 410 {object} ErrorResponse "product_outdated: The product is outdated and allow_outdated is false."
// @Failure 500 {object} ErrorResponse "internal: An unexpected error occurred while retrieving the product."
// @x-error-codes {"400": ["invalid_id", "invalid_currency", "invalid_qty", "invalid_allow_outdated"], "404": ["product_not_found"], "410": ["product_outdated"], "500": ["internal"]}
// @x-field-variants {"specs": {"catalog.ApparelSpecs": {"additionalProperties": false, "properties": {"color": {"type": "string"}, "material": {"type": "string"}, "sizes": {"items": {"type": "string"}, "type": "array"}}, "required": ["sizes", "color", "material"], "type": "object"}, "catalog.BookSpecs": {"additionalProperties": false, "properties": {"author": {"type": "string"}, "format": {"type": "string"}, "isbn": {"type": "string"}, "language": {"type": "string"}, "pages": {"type": "integer"}}, "required": ["author", "pages", "isbn", "language", "format"], "type": "object"}, "catalog.LaptopSpecs": {"additionalProperties": false, "properties": {"brand": {"type": "string"}, "cpu": {"type": "string"}, "ram_gb": {"type": "integer"}, "screen_inches": {"type": "number"}, "storage_gb": {"type": "integer"}, "warranty_months": {"type": "integer"}}, "required": ["brand", "cpu", "ram_gb", "storage_gb", "screen_inches", "warranty_months"], "type": "object"}}}
// @Router /products/{id} [get]
func (h *handlers) product(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "invalid_id", "id must be a positive integer")
		return
	}

	query := r.URL.Query()

	currency := catalog.RON
	if raw := query.Get("currency"); raw != "" {
		if currency, err = catalog.ParseCurrency(raw); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_currency", "currency must be one of RON, EUR, HUF, GBP")
			return
		}
	}

	qty := defaultQty
	if raw := query.Get("qty"); raw != "" {
		if qty, err = strconv.Atoi(raw); err != nil || qty < 1 || qty > maxQty {
			writeError(w, http.StatusBadRequest, "invalid_qty", fmt.Sprintf("qty must be an integer between 1 and %d", maxQty))
			return
		}
	}

	allowOutdated := true
	if raw := query.Get("allow_outdated"); raw != "" {
		if allowOutdated, err = strconv.ParseBool(raw); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_allow_outdated", "allow_outdated must be true or false")
			return
		}
	}

	p, err := h.store.Get(id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "product_not_found", fmt.Sprintf("product %d does not exist", id))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
		return
	}

	if p.Outdated && !allowOutdated {
		writeError(w, http.StatusGone, "product_outdated", fmt.Sprintf("product %d is outdated", id))
		return
	}

	unit := p.UnitPrice()
	resp := ProductResponse{
		ID:          p.ID,
		Slug:        p.Slug,
		Name:        p.Name,
		Description: p.Description,
		Category:    string(p.Category),
		UnitPrice:   money(unit, currency),
		Quantity:    qty,
		Total:       money(unit*int64(qty), currency),
		Stock:       p.Stock,
		Available:   p.Stock >= qty,
		LowStock:    p.Stock > 0 && p.Stock < lowStockLimit,
		Outdated:    p.Outdated,
		Rating:      p.Rating,
		Specs:       p.Specs,
	}
	if p.DiscountPercent > 0 {
		list := money(p.PriceMinor, currency)
		resp.ListPrice = &list
		resp.DiscountPercent = p.DiscountPercent
	}
	writeJSON(w, http.StatusOK, resp)
}

// healthz serves GET /healthz.
//
// @Summary Returns health status.
// @Description This endpoint returns a JSON response with the service status set to 'ok'. It does not accept any parameters. The response body contains a single field named 'status'.
// @Produce json
// @Success 200 {object} HealthResponse "Success."
// @Failure 500 {object} ErrorResponse "internal: An unexpected error or panic in the service."
// @x-error-codes {"500": ["internal"]}
// @Router /healthz [get]
func (h *handlers) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
}
