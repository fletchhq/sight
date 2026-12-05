package shop

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/sight"
)

var (
	Categories   = nock.T("categories")
	CategorySlug = nock.NewCol[string]("categories", "slug")
	CategoryName = nock.NewCol[string]("categories", "name")

	Products          = nock.T("products")
	ProductID         = nock.NewCol[int64]("products", "id")
	ProductName       = nock.NewCol[string]("products", "name")
	ProductSKU        = nock.NewCol[string]("products", "sku")
	ProductStatus     = nock.NewCol[string]("products", "status")
	ProductCategory   = nock.NewCol[string]("products", "category")
	ProductVendor     = nock.NewCol[string]("products", "vendor")
	ProductDesc       = nock.NewCol[string]("products", "description")
	ProductNotes      = nock.NewCol[string]("products", "notes")
	ProductSpecs      = nock.NewCol[[]byte]("products", "specs")
	ProductPrice      = nock.NewCol[int64]("products", "price_cents")
	ProductCost       = nock.NewCol[int64]("products", "cost_cents")
	ProductStock      = nock.NewCol[int64]("products", "stock")
	ProductImage      = nock.NewCol[string]("products", "image")
	ProductDatasheet  = nock.NewCol[string]("products", "datasheet")
	ProductActive     = nock.NewCol[bool]("products", "active")
	ProductTags       = nock.NewCol[[]byte]("products", "tags")
	ProductAttributes = nock.NewCol[[]byte]("products", "attributes")
	ProductLaunchOn   = nock.NewCol[time.Time]("products", "launch_on")
	ProductUpdatedAt  = nock.NewCol[time.Time]("products", "updated_at")

	ProductCategories = nock.T("product_categories")
	PCProduct         = nock.NewCol[int64]("product_categories", "product_id")
	PCCategory        = nock.NewCol[string]("product_categories", "category")
)

// Category is a row of categories.
type Category struct {
	Slug string `db:"slug"`
	Name string `db:"name"`
}

// Product is a row of products.
type Product struct {
	ID          int64      `db:"id"`
	Name        string     `db:"name"`
	SKU         string     `db:"sku"`
	Status      string     `db:"status"`
	Category    string     `db:"category"`
	Vendor      string     `db:"vendor"`
	Description string     `db:"description"`
	Notes       string     `db:"notes"`
	Specs       []byte     `db:"specs"`
	PriceCents  int64      `db:"price_cents"`
	CostCents   int64      `db:"cost_cents"`
	Stock       int64      `db:"stock"`
	Image       string     `db:"image"`
	Datasheet   string     `db:"datasheet"`
	Active      bool       `db:"active"`
	Tags        []byte     `db:"tags"`
	Attributes  []byte     `db:"attributes"`
	LaunchOn    *time.Time `db:"launch_on"`
	UpdatedAt   time.Time  `db:"updated_at"`
}

func (p *Product) tagList() []string {
	var out []string
	_ = json.Unmarshal(p.Tags, &out)
	return out
}

var productStatus = []sight.Option{
	sight.Opt("draft", "Draft").Tone(sight.Neutral),
	sight.Opt("active", "Active").Tone(sight.Success),
	sight.Opt("archived", "Archived").Tone(sight.Warning),
}

// vendorScope limits a subject with a vendor attribute to that vendor's
// products, on every read and write.
func vendorScope(ctx context.Context) (nock.Expr, error) {
	s, _ := rbac.SubjectFrom(ctx)
	if v, ok := s.Attrs["vendor"].(string); ok {
		return ProductVendor.Eq(v), nil
	}
	return nil, nil
}

// ProductResource is full CRUD over the products table, scoped by vendor,
// with optimistic locking on updated_at. Its category is picked from cats,
// its CoA lots are managed from lots, and its extra categories are linked
// through product_categories.
func ProductResource(cats *sight.Resource[Category, string], lots *sight.Resource[CoALot, int64]) *sight.Resource[Product, int64] {
	repo := sight.NockRepo[Product](Products, ProductID, sight.Scope(vendorScope), sight.Version(ProductUpdatedAt))
	return sight.NewResource("products", repo, sight.Labels("Product", "Products"), sight.Icon("package"),
		sight.InGroup("Catalog"), sight.Kind("product"), sight.DefaultSort("name", false), sight.RequireTxAudit()).
		Key(func(p *Product) int64 { return p.ID }).
		Title(func(p *Product) string { return p.Name }).
		Subtitle(func(p *Product) string { return p.SKU }).
		Fields(
			sight.Text("name", sight.Get(func(p *Product) string { return p.Name })).Col(ProductName).Required().MaxLen(80).Sortable().Searchable(),
			sight.Text("sku", sight.Get(func(p *Product) string { return p.SKU })).Col(ProductSKU).Label("SKU").Required().Pattern(`^[A-Z0-9-]+$`).Sortable().Searchable(),
			sight.Status("status", sight.Get(func(p *Product) string { return p.Status }), productStatus...).Col(ProductStatus).Required().Editable(),
			sight.BelongsTo("category", sight.Get(func(p *Product) string { return p.Category }), cats).Col(ProductCategory).Required(),
			sight.Text("vendor", sight.Get(func(p *Product) string { return p.Vendor })).Col(ProductVendor).Can("product:see-vendor").ExceptOnForms().Sortable(),
			sight.Image("image", sight.Get(func(p *Product) string { return p.Image }), sight.Upload{Prefix: "products", MaxBytes: 2 << 20}).Col(ProductImage),
			sight.Money("price_cents", sight.Get(func(p *Product) int64 { return p.PriceCents }), "USD").Col(ProductPrice).Label("Price").Min(0).Sortable().AuditValues(),
			sight.Money("cost_cents", sight.Get(func(p *Product) int64 { return p.CostCents }), "USD").Col(ProductCost).Label("Cost").Min(0).
				Can("product:see-cost").Sensitive().HideFromIndex(),
			sight.Number("stock", sight.Get(func(p *Product) int64 { return p.Stock })).Col(ProductStock).Min(0).Sortable(),
			sight.Toggle("active", sight.Get(func(p *Product) bool { return p.Active })).Col(ProductActive),
			sight.Date("launch_on", sight.GetNull(func(p *Product) *time.Time { return p.LaunchOn })).Col(ProductLaunchOn).Nullable().
				DependsOn("active").
				VisibleWhen(func(_ context.Context, vals sight.Values) bool {
					on, _ := sight.ValueOf[bool](vals, "active")
					return on
				}).HideFromIndex(),
			sight.Tags("tags", sight.Get(func(p *Product) []string { return p.tagList() })).ColJSON(ProductTags).HideFromIndex(),
			sight.KeyValue("attributes", sight.GetNull(func(p *Product) *[]byte {
				if p.Attributes == nil {
					return nil
				}
				return &p.Attributes
			})).Col(ProductAttributes).Nullable().HideFromIndex(),
			sight.Markdown("description", sight.Get(func(p *Product) string { return p.Description })).Col(ProductDesc).HideFromIndex(),
			sight.Textarea("notes", sight.Get(func(p *Product) string { return p.Notes })).Col(ProductNotes).Label("Internal notes").HideFromIndex(),
			sight.JSON("specs", sight.GetNull(func(p *Product) *[]byte {
				if p.Specs == nil {
					return nil
				}
				return &p.Specs
			})).Col(ProductSpecs).Label("Specifications").Nullable().HideFromIndex(),
			sight.File("datasheet", sight.Get(func(p *Product) string { return p.Datasheet }),
				sight.Upload{Prefix: "datasheets", MaxBytes: 5 << 20, Accept: []string{"application/pdf"}}).Col(ProductDatasheet).HideFromIndex(),
			sight.DateTime("updated_at", sight.Get(func(p *Product) time.Time { return p.UpdatedAt })).ExceptOnForms().Sortable(),
		).
		Filters(
			sight.FilterIn(ProductStatus, "Status", productStatus...),
			sight.FilterBelongsTo(ProductCategory, "Category", cats),
			sight.FilterBool(ProductActive, "Active"),
			sight.FilterNumberRange(ProductStock, "Stock"),
			sight.FilterDateRangeOn(ProductUpdatedAt, "Updated"),
		).
		Lenses(
			sight.Lens("low-stock", "Low stock", sight.Where(ProductStock.Lt(10)), sight.SortBy("stock")),
			sight.Lens("drafts", "Drafts", sight.FilterPreset("status", "draft")),
		).
		Relations(
			sight.HasMany("coa_lots", lots, LotProduct).Label("CoA lots").Inline(),
			sight.BelongsToMany("categories", cats, sight.Pivot[int64, string]{Table: ProductCategories, Parent: PCProduct, Related: PCCategory}).Label("Categories"),
		)
}

// StockInput is the dialog of the stock adjustment action.
type StockInput struct {
	Delta  int64
	Reason string
}

// adjustStock changes the stock of one product or of a selection by the same
// amount in one transaction. The stock CHECK constraint is the guard: a
// change that takes any row below zero rolls the whole run back.
func adjustStock() sight.ActionDef[Product, int64] {
	return sight.Action[Product, int64, StockInput]("adjust-stock", "Adjust stock").Both().
		Form(
			sight.InNumber("delta", func(in *StockInput) *int64 { return &in.Delta }).Label("Change by").Required().
				Help("Negative numbers take stock out.").AuditValue(),
			sight.InText("reason", func(in *StockInput) *string { return &in.Reason }).Required().MaxLen(120).AuditValue(),
		).
		Validate(func(_ context.Context, _ []*Product, in *StockInput) error {
			if in.Delta == 0 {
				return sight.FieldError("delta", "must not be zero")
			}
			return nil
		}).
		Transactional().
		Run(func(ctx context.Context, rows []*Product, in StockInput, _ sight.RunInfo) (sight.Result, error) {
			now := time.Now().UTC()
			for _, p := range rows {
				_, err := nock.Exec(ctx, sight.Exec(ctx), nock.Update(Products).
					Set(ProductStock.SetExpr(nock.Raw("stock + ?", in.Delta)), ProductUpdatedAt.Set(now)).Where(ProductID.Eq(p.ID)))
				if isCheckViolation(err) {
					return nil, sight.FieldError("delta", "would take the stock of "+p.Name+" below zero")
				}
				if err != nil {
					return nil, err
				}
			}
			if len(rows) == 1 {
				return sight.Toastf("Adjusted the stock of %s", rows[0].Name), nil
			}
			return sight.Toastf("Adjusted the stock of %d products", len(rows)), nil
		})
}

func isCheckViolation(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "check constraint")
}

// CategoryResource is full CRUD over categories, keyed by slug.
func CategoryResource() *sight.Resource[Category, string] {
	repo := sight.NockRepo[Category](Categories, CategorySlug)
	return sight.NewResource("categories", repo, sight.Labels("Category", "Categories"), sight.Icon("tag"),
		sight.InGroup("Catalog"), sight.Kind("category"), sight.DefaultSort("name", false)).
		Key(func(c *Category) string { return c.Slug }).
		Title(func(c *Category) string { return c.Name }).
		Fields(
			sight.Text("slug", sight.Get(func(c *Category) string { return c.Slug })).Col(CategorySlug).Required().CreateOnly().Pattern(`^[a-z0-9-]+$`).Sortable(),
			sight.Text("name", sight.Get(func(c *Category) string { return c.Name })).Col(CategoryName).Required().Sortable().Searchable(),
		)
}
