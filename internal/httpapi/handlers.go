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
)

type handlers struct {
	store *catalog.Store
}

func money(bani int64, c catalog.Currency) Money {
	return Money{Amount: catalog.Convert(bani, c), Currency: string(c)}
}

// index serves GET /.
//
// @Summary List all catalog products with prices in RON.
// @Description Returns every product in the catalog, ordered by ID, with a count. Each product shows its price in RON after any discount, rounded down to whole bani before conversion. The in_stock field is true only when stock is greater than zero. The route takes no parameters and always returns status 200.
// @Produce json
// @Success 200 {object} IndexResponse "Always returns the product count and the product list, as an empty list when the catalog is empty."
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
// @Summary Returns one product with prices in the requested currency.
// @Description Looks up a product by its numeric id and returns its details, unit price and total for the requested quantity, converted to RON, EUR or HUF. Currency codes are accepted in any letter case and surrounding spaces are trimmed. Amounts are rounded to 2 decimals for RON and EUR and to whole units for HUF. The id is checked first, then currency, then qty, and the product lookup runs last. list_price and discount_percent only appear when the product is on promotion.
// @Produce json
// @Param id path int true "Product id from the path. Must be a positive integer." minimum(1)
// @Param currency query string false "Currency for the returned amounts. Case-insensitive. Omitting it or sending an empty value gives RON." Enums(RON, EUR, HUF) default(RON)
// @Param qty query int false "Quantity used for the total and the availability check. Defaults to 1 when omitted or empty." minimum(1) maximum(10) default(1)
// @Success 200 {object} ProductResponse "The product exists and all parameters are valid. The body includes unit_price, total, stock and available, which is true when stock is at least qty."
// @Failure 400 {object} ErrorResponse "invalid_id: The id in the path is not an integer or is less than 1. invalid_currency: The currency value is not RON, EUR or HUF after trimming and uppercasing. invalid_qty: The qty value is not an integer between 1 and 10."
// @Failure 404 {object} ErrorResponse "product_not_found: No product has the given id."
// @Failure 500 {object} ErrorResponse "internal: The lookup fails with an error other than not found."
// @x-error-codes {"400": ["invalid_id", "invalid_currency", "invalid_qty"], "404": ["product_not_found"], "500": ["internal"]}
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
			writeError(w, http.StatusBadRequest, "invalid_currency", "currency must be one of RON, EUR, HUF")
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

	p, err := h.store.Get(id)
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, "product_not_found", fmt.Sprintf("product %d does not exist", id))
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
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
// @Summary Reports that the service is up.
// @Description Takes no parameters and always returns HTTP 200 with a JSON body containing the status field set to 'ok'. The handler does not check the store or any other dependency, so the response does not confirm that the catalog is reachable. The Content-Type header is set to 'application/json; charset=utf-8'.
// @Produce json
// @Success 200 {object} HealthResponse "Always, because the handler writes status 200 with body {'status':'ok'} regardless of the request."
// @Failure 500 {object} ErrorResponse "internal: An unexpected error or panic in the service."
// @x-error-codes {"500": ["internal"]}
// @Router /healthz [get]
func (h *handlers) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
}
