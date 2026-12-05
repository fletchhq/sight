package kitchensink

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/sight"
)

var (
	Users      = nock.T("users")
	UserID     = nock.NewCol[int64]("users", "id")
	UserName   = nock.NewCol[string]("users", "name")
	UserEmail  = nock.NewCol[string]("users", "email")
	UserRole   = nock.NewCol[string]("users", "role")
	UserActive = nock.NewCol[bool]("users", "active")
	UserJoined = nock.NewCol[time.Time]("users", "joined_on")

	Categories   = nock.T("categories")
	CategorySlug = nock.NewCol[string]("categories", "slug")
	CategoryName = nock.NewCol[string]("categories", "name")

	Tags       = nock.T("tags")
	TagID      = nock.NewCol[int64]("tags", "id")
	TagName    = nock.NewCol[string]("tags", "name")
	TagDeleted = nock.NewCol[time.Time]("tags", "deleted_at")

	Products        = nock.T("products")
	ProductID       = nock.NewCol[int64]("products", "id")
	ProductName     = nock.NewCol[string]("products", "name")
	ProductSKU      = nock.NewCol[string]("products", "sku")
	ProductCategory = nock.NewCol[string]("products", "category")
	ProductPrice    = nock.NewCol[int64]("products", "price_cents")
	ProductStock    = nock.NewCol[int64]("products", "stock")
	ProductStatus   = nock.NewCol[string]("products", "status")

	Orders        = nock.T("orders")
	OrderID       = nock.NewCol[int64]("orders", "id")
	OrderNumber   = nock.NewCol[string]("orders", "number")
	OrderUser     = nock.NewCol[int64]("orders", "user_id")
	OrderProduct  = nock.NewCol[int64]("orders", "product_id")
	OrderStatus   = nock.NewCol[string]("orders", "status")
	OrderTotal    = nock.NewCol[int64]("orders", "total_cents")
	OrderPlacedAt = nock.NewCol[time.Time]("orders", "placed_at")

	SinkItems      = nock.T("sink_items")
	SinkID         = nock.NewCol[int64]("sink_items", "id")
	SinkName       = nock.NewCol[string]("sink_items", "name")
	SinkEmail      = nock.NewCol[string]("sink_items", "email")
	SinkWebsite    = nock.NewCol[string]("sink_items", "website")
	SinkSummary    = nock.NewCol[string]("sink_items", "summary")
	SinkBody       = nock.NewCol[string]("sink_items", "body")
	SinkSettings   = nock.NewCol[[]byte]("sink_items", "settings")
	SinkLabels     = nock.NewCol[[]byte]("sink_items", "labels")
	SinkQuantity   = nock.NewCol[int64]("sink_items", "quantity")
	SinkRatio      = nock.NewCol[float64]("sink_items", "ratio")
	SinkPrice      = nock.NewCol[int64]("sink_items", "price_cents")
	SinkFeatured   = nock.NewCol[bool]("sink_items", "featured")
	SinkActive     = nock.NewCol[bool]("sink_items", "active")
	SinkColor      = nock.NewCol[string]("sink_items", "color")
	SinkStatus     = nock.NewCol[string]("sink_items", "status")
	SinkKind       = nock.NewCol[string]("sink_items", "kind")
	SinkSize       = nock.NewCol[string]("sink_items", "size")
	SinkChannels   = nock.NewCol[[]byte]("sink_items", "channels")
	SinkKeywords   = nock.NewCol[[]byte]("sink_items", "keywords")
	SinkDueOn      = nock.NewCol[time.Time]("sink_items", "due_on")
	SinkStartsAt   = nock.NewCol[time.Time]("sink_items", "starts_at")
	SinkAttachment = nock.NewCol[string]("sink_items", "attachment")
	SinkCover      = nock.NewCol[string]("sink_items", "cover")
	SinkGallery    = nock.NewCol[[]byte]("sink_items", "gallery")
	SinkChangeNote = nock.NewCol[string]("sink_items", "change_note")
	SinkCategory   = nock.NewCol[string]("sink_items", "category")
	SinkOwner      = nock.NewCol[int64]("sink_items", "owner_id")
	SinkSecret     = nock.NewCol[string]("sink_items", "secret")
	SinkUpdatedAt  = nock.NewCol[time.Time]("sink_items", "updated_at")

	SinkItemTags = nock.T("sink_item_tags")
	SinkTagItem  = nock.NewCol[int64]("sink_item_tags", "item_id")
	SinkTagTag   = nock.NewCol[int64]("sink_item_tags", "tag_id")

	SinkNotes   = nock.T("sink_notes")
	NoteID      = nock.NewCol[int64]("sink_notes", "id")
	NoteItem    = nock.NewCol[int64]("sink_notes", "item_id")
	NoteBody    = nock.NewCol[string]("sink_notes", "body")
	NotePinned  = nock.NewCol[bool]("sink_notes", "pinned")
	NoteCreated = nock.NewCol[time.Time]("sink_notes", "created_at")
)

// User is a row of users.
type User struct {
	ID       int64      `db:"id"`
	Name     string     `db:"name"`
	Email    string     `db:"email"`
	Role     string     `db:"role"`
	Active   bool       `db:"active"`
	JoinedOn *time.Time `db:"joined_on"`
}

// Category is a row of categories.
type Category struct {
	Slug string `db:"slug"`
	Name string `db:"name"`
}

// Tag is a row of tags; deleting one moves it to the trash.
type Tag struct {
	ID        int64      `db:"id"`
	Name      string     `db:"name"`
	DeletedAt *time.Time `db:"deleted_at"`
}

// Product is a row of products.
type Product struct {
	ID         int64  `db:"id"`
	Name       string `db:"name"`
	SKU        string `db:"sku"`
	Category   string `db:"category"`
	PriceCents int64  `db:"price_cents"`
	Stock      int64  `db:"stock"`
	Status     string `db:"status"`
}

// Order is a row of orders.
type Order struct {
	ID         int64     `db:"id"`
	Number     string    `db:"number"`
	UserID     int64     `db:"user_id"`
	ProductID  int64     `db:"product_id"`
	Status     string    `db:"status"`
	TotalCents int64     `db:"total_cents"`
	PlacedAt   time.Time `db:"placed_at"`
}

// SinkItem is a row of sink_items: one column for every field kind.
type SinkItem struct {
	ID         int64      `db:"id"`
	Name       string     `db:"name"`
	Email      string     `db:"email"`
	Website    string     `db:"website"`
	Summary    string     `db:"summary"`
	Body       string     `db:"body"`
	Settings   []byte     `db:"settings"`
	Labels     []byte     `db:"labels"`
	Quantity   int64      `db:"quantity"`
	Ratio      float64    `db:"ratio"`
	PriceCents int64      `db:"price_cents"`
	Featured   bool       `db:"featured"`
	Active     bool       `db:"active"`
	Color      string     `db:"color"`
	Status     string     `db:"status"`
	Kind       string     `db:"kind"`
	Size       string     `db:"size"`
	Channels   []byte     `db:"channels"`
	Keywords   []byte     `db:"keywords"`
	DueOn      *time.Time `db:"due_on"`
	StartsAt   *time.Time `db:"starts_at"`
	Attachment string     `db:"attachment"`
	Cover      string     `db:"cover"`
	Gallery    []byte     `db:"gallery"`
	ChangeNote string     `db:"change_note"`
	Category   string     `db:"category"`
	OwnerID    *int64     `db:"owner_id"`
	Secret     string     `db:"secret"`
	UpdatedAt  time.Time  `db:"updated_at"`
}

func (it *SinkItem) assignments(now time.Time) []nock.Assignment {
	as := []nock.Assignment{
		SinkName.Set(it.Name), SinkEmail.Set(it.Email), SinkWebsite.Set(it.Website), SinkSummary.Set(it.Summary), SinkBody.Set(it.Body),
		SinkQuantity.Set(it.Quantity), SinkRatio.Set(it.Ratio), SinkPrice.Set(it.PriceCents), SinkFeatured.Set(it.Featured),
		SinkActive.Set(it.Active), SinkColor.Set(it.Color), SinkStatus.Set(it.Status), SinkKind.Set(it.Kind), SinkSize.Set(it.Size),
		SinkChannels.Set(it.Channels), SinkKeywords.Set(it.Keywords), SinkCategory.Set(it.Category), SinkSecret.Set(it.Secret),
		SinkAttachment.Set(it.Attachment), SinkCover.Set(it.Cover), SinkGallery.Set(it.Gallery), SinkUpdatedAt.Set(now),
	}
	if it.Settings != nil {
		as = append(as, SinkSettings.Set(it.Settings))
	}
	if it.Labels != nil {
		as = append(as, SinkLabels.Set(it.Labels))
	}
	if it.DueOn != nil {
		as = append(as, SinkDueOn.Set(*it.DueOn))
	}
	if it.StartsAt != nil {
		as = append(as, SinkStartsAt.Set(*it.StartsAt))
	}
	if it.OwnerID != nil {
		as = append(as, SinkOwner.Set(*it.OwnerID))
	}
	return as
}

func list(raw []byte) []string {
	var out []string
	_ = json.Unmarshal(raw, &out)
	return out
}

func nullBytes(b []byte) *[]byte {
	if b == nil {
		return nil
	}
	return &b
}

// The choices of select, status, and multi-select fields, shared with their
// filters and action inputs.
var (
	roles = []sight.Option{sight.Opt("admin", "Admin"), sight.Opt("editor", "Editor"), sight.Opt("member", "Member"), sight.Opt("viewer", "Viewer")}

	colors = []sight.Option{
		sight.Opt("blue", "Blue").Tone(sight.Info), sight.Opt("green", "Green").Tone(sight.Success),
		sight.Opt("amber", "Amber").Tone(sight.Warning), sight.Opt("red", "Red").Tone(sight.Danger),
		sight.Opt("gray", "Gray (retired)").Disabled(),
	}
	sinkStatus = []sight.Option{
		sight.Opt("draft", "Draft").Tone(sight.Neutral), sight.Opt("review", "In review").Tone(sight.Info),
		sight.Opt("published", "Published").Tone(sight.Success), sight.Opt("archived", "Archived").Tone(sight.Warning),
	}
	kinds    = []sight.Option{sight.Opt("physical", "Physical"), sight.Opt("digital", "Digital"), sight.Opt("service", "Service")}
	sizes    = map[string][]sight.Option{"physical": {sight.Opt("s", "Small"), sight.Opt("m", "Medium"), sight.Opt("l", "Large")}, "digital": {sight.Opt("download", "Download"), sight.Opt("stream", "Stream")}, "service": {sight.Opt("hour", "Per hour"), sight.Opt("day", "Per day")}}
	channels = []sight.Option{sight.Opt("web", "Web"), sight.Opt("email", "Email"), sight.Opt("phone", "Phone"), sight.Opt("sms", "SMS")}

	productStatus = []sight.Option{sight.Opt("draft", "Draft"), sight.Opt("active", "Active").Tone(sight.Success), sight.Opt("archived", "Archived").Tone(sight.Warning)}
	orderStatus   = []sight.Option{
		sight.Opt("pending", "Pending").Tone(sight.Neutral), sight.Opt("paid", "Paid").Tone(sight.Info),
		sight.Opt("shipped", "Shipped").Tone(sight.Success), sight.Opt("refunded", "Refunded").Tone(sight.Danger),
	}
)

// UserResource is CRUD over users, with their orders as a relation tab.
func UserResource() *sight.Resource[User, int64] {
	return sight.NewResource("users", sight.NockRepo[User](Users, UserID, sight.Unscoped()), sight.Labels("User", "Users"),
		sight.Icon("users"), sight.InGroup("People"), sight.Kind("user"), sight.DefaultSort("name", false), sight.GlobalSearch(5)).
		Key(func(u *User) int64 { return u.ID }).
		Title(func(u *User) string { return u.Name }).
		Subtitle(func(u *User) string { return u.Email }).
		Fields(
			sight.Text("name", sight.Get(func(u *User) string { return u.Name })).Col(UserName).Required().MaxLen(80).Sortable().Searchable(),
			sight.Text("email", sight.Get(func(u *User) string { return u.Email })).Col(UserEmail).Required().Email().Unique().Sortable().Searchable(),
			sight.Select("role", sight.Get(func(u *User) string { return u.Role }), roles...).Col(UserRole).Required().Sortable(),
			sight.Toggle("active", sight.Get(func(u *User) bool { return u.Active })).Col(UserActive),
			sight.Date("joined_on", sight.GetNull(func(u *User) *time.Time { return u.JoinedOn })).Col(UserJoined).Label("Joined").Nullable().Sortable(),
		).
		Filters(sight.FilterIn(UserRole, "Role", roles...), sight.FilterBool(UserActive, "Active"))
}

// CategoryResource is CRUD over categories, keyed by slug.
func CategoryResource() *sight.Resource[Category, string] {
	return sight.NewResource("categories", sight.NockRepo[Category](Categories, CategorySlug, sight.Unscoped()), sight.Labels("Category", "Categories"),
		sight.Icon("folder"), sight.InGroup("Catalog"), sight.Kind("category"), sight.DefaultSort("name", false)).
		Key(func(c *Category) string { return c.Slug }).
		Title(func(c *Category) string { return c.Name }).
		Fields(
			sight.Text("slug", sight.Get(func(c *Category) string { return c.Slug })).Col(CategorySlug).Required().CreateOnly().Pattern(`^[a-z0-9-]+$`).Sortable(),
			sight.Text("name", sight.Get(func(c *Category) string { return c.Name })).Col(CategoryName).Required().Sortable().Searchable(),
		)
}

// TagResource is CRUD over tags with soft deletes: Delete moves a tag to
// the trash, and the Trashed filter, Restore, and Force delete appear.
func TagResource() *sight.Resource[Tag, int64] {
	return sight.NewResource("tags", sight.NockRepo[Tag](Tags, TagID, sight.SoftDelete(TagDeleted), sight.Unscoped()), sight.Labels("Tag", "Tags"),
		sight.Icon("tag"), sight.InGroup("Catalog"), sight.Kind("tag"), sight.DefaultSort("name", false), sight.WithSoftDeletes()).
		Key(func(t *Tag) int64 { return t.ID }).
		Title(func(t *Tag) string { return t.Name }).
		Fields(sight.Text("name", sight.Get(func(t *Tag) string { return t.Name })).Col(TagName).Required().Unique().Sortable().Searchable())
}

// ProductResource is CRUD over products; its category is a BelongsTo.
func ProductResource(cats *sight.Resource[Category, string]) *sight.Resource[Product, int64] {
	return sight.NewResource("products", sight.NockRepo[Product](Products, ProductID, sight.Unscoped()), sight.Labels("Product", "Products"),
		sight.Icon("package"), sight.InGroup("Catalog"), sight.Kind("product"), sight.DefaultSort("name", false), sight.GlobalSearch(5)).
		Key(func(p *Product) int64 { return p.ID }).
		Title(func(p *Product) string { return p.Name }).
		Subtitle(func(p *Product) string { return p.SKU }).
		Fields(
			sight.Text("name", sight.Get(func(p *Product) string { return p.Name })).Col(ProductName).Required().Sortable().Searchable(),
			sight.Text("sku", sight.Get(func(p *Product) string { return p.SKU })).Col(ProductSKU).Label("SKU").Required().Unique().Pattern(`^[A-Z0-9-]+$`).Searchable(),
			sight.BelongsTo("category", sight.Get(func(p *Product) string { return p.Category }), cats).Col(ProductCategory).Required(),
			sight.Money("price_cents", sight.Get(func(p *Product) int64 { return p.PriceCents }), "USD").Col(ProductPrice).Label("Price").Min(0).Sortable(),
			sight.Number("stock", sight.Get(func(p *Product) int64 { return p.Stock })).Col(ProductStock).Min(0).Sortable(),
			sight.Status("status", sight.Get(func(p *Product) string { return p.Status }), productStatus...).Col(ProductStatus).Required().Editable(),
		).
		Filters(sight.FilterBelongsTo(ProductCategory, "Category", cats), sight.FilterIn(ProductStatus, "Status", productStatus...))
}

// OrderResource is CRUD over orders, with a nav badge of pending orders.
func OrderResource(users *sight.Resource[User, int64], products *sight.Resource[Product, int64]) *sight.Resource[Order, int64] {
	return sight.NewResource("orders", sight.NockRepo[Order](Orders, OrderID, sight.Unscoped()), sight.Labels("Order", "Orders"),
		sight.Icon("receipt"), sight.InGroup("People"), sight.Kind("order"), sight.DefaultSort("placed_at", true), sight.PerPage(10, 10, 25, 50),
		sight.NavBadge(func(ctx context.Context) (sight.BadgeValue, error) {
			n, err := nock.Count(ctx, sight.Exec(ctx), nock.Select().From(Orders).Where(OrderStatus.Eq("pending")))
			if err != nil || n == 0 {
				return sight.BadgeValue{}, err
			}
			return sight.BadgeValue{Text: strconv.FormatInt(n, 10), Tone: sight.Warning}, nil
		})).
		Key(func(o *Order) int64 { return o.ID }).
		Title(func(o *Order) string { return o.Number }).
		Fields(
			sight.Text("number", sight.Get(func(o *Order) string { return o.Number })).Col(OrderNumber).Required().Sortable().Searchable(),
			sight.BelongsTo("user_id", sight.Get(func(o *Order) int64 { return o.UserID }), users).Col(OrderUser).Label("Customer").Required(),
			sight.BelongsTo("product_id", sight.Get(func(o *Order) int64 { return o.ProductID }), products).Col(OrderProduct).Label("Product").Required(),
			sight.Status("status", sight.Get(func(o *Order) string { return o.Status }), orderStatus...).Col(OrderStatus).Required().Editable(),
			sight.Money("total_cents", sight.Get(func(o *Order) int64 { return o.TotalCents }), "USD").Col(OrderTotal).Label("Total").Min(0).Sortable(),
			sight.DateTime("placed_at", sight.Get(func(o *Order) time.Time { return o.PlacedAt })).Col(OrderPlacedAt).Label("Placed").Required().Sortable(),
		).
		Filters(
			sight.FilterIn(OrderStatus, "Status", orderStatus...),
			sight.FilterBelongsTo(OrderUser, "Customer", users),
			sight.FilterNumberRange(OrderTotal, "Total (cents)"),
			sight.FilterDateRangeOn(OrderPlacedAt, "Placed"),
		).
		Lenses(
			sight.Lens("pending", "Pending", sight.FilterPreset("status", "pending")),
			sight.Lens("large", "Over $250", sight.Where(OrderTotal.Gt(25000)), sight.SortBy("-total_cents")),
		)
}

// SinkResource is the kitchen sink: every field kind, filter kind, lens
// kind, both relation managers, row and bulk actions, index cards, and a
// record page. It has exactly three seeded rows.
func SinkResource(cats *sight.Resource[Category, string], users *sight.Resource[User, int64], tags *sight.Resource[Tag, int64], notes *sight.Resource[Note, int64]) *sight.Resource[SinkItem, int64] {
	repo := sight.NockRepo[SinkItem](SinkItems, SinkID, sight.Unscoped(), sight.Version(SinkUpdatedAt))
	files := sight.Upload{Prefix: "sink/files", MaxBytes: 5 << 20, Accept: []string{"application/pdf", "text/plain"}}
	return sight.NewResource("kitchen_sink", repo, sight.Labels("Kitchen sink item", "Kitchen Sink"),
		sight.Icon("box"), sight.InGroup("Kitchen Sink"), sight.NavOrder(1), sight.Kind("sink"), sight.DefaultSort("name", false), sight.GlobalSearch(5)).
		Key(func(it *SinkItem) int64 { return it.ID }).
		Title(func(it *SinkItem) string { return it.Name }).
		Subtitle(func(it *SinkItem) string { return it.Email }).
		Sections(
			sight.Section[SinkItem]("Basics",
				sight.Text("name", sight.Get(func(it *SinkItem) string { return it.Name })).Col(SinkName).Required().MinLen(3).MaxLen(80).
					Placeholder("A short name").Help("Text: required, 3 to 80 characters. Read-only once archived. Span(2): both columns.").Sortable().Searchable().Span(2).
					ReadOnlyWhen(func(_ context.Context, it *SinkItem) bool { return it.Status == "archived" }),
				sight.Text("email", sight.Get(func(it *SinkItem) string { return it.Email })).Col(SinkEmail).Email().Searchable().HideFromIndex(),
				sight.Text("website", sight.Get(func(it *SinkItem) string { return it.Website })).Col(SinkWebsite).URL().
					Link(func(it *SinkItem) string { return it.Website }).HideFromIndex(),
				sight.Status("status", sight.Get(func(it *SinkItem) string { return it.Status }), sinkStatus...).Col(SinkStatus).Required().Editable().Sortable(),
				sight.Select("color", sight.Get(func(it *SinkItem) string { return it.Color }), colors...).Col(SinkColor).Required().HideFromIndex(),
				sight.BelongsTo("category", sight.Get(func(it *SinkItem) string { return it.Category }), cats).Col(SinkCategory).Required().
					Help("BelongsTo with a string key: type to search, click away or press Escape to close."),
				sight.BelongsTo("owner_id", sight.GetNull(func(it *SinkItem) *int64 { return it.OwnerID }), users).Col(SinkOwner).Label("Owner").Nullable().
					Help("BelongsTo with an int64 key, nullable.").HideFromIndex(),
				sight.Select("kind", sight.Get(func(it *SinkItem) string { return it.Kind }), kinds...).Col(SinkKind).Required().HideFromIndex(),
				sight.Select("size", sight.Get(func(it *SinkItem) string { return it.Size })).Col(SinkSize).
					DependsOn("kind").
					OptionsFunc(func(_ context.Context, vals sight.Values) ([]sight.Option, error) {
						kind, _ := sight.ValueOf[string](vals, "kind")
						return sizes[kind], nil
					}).
					DefaultFunc(func(_ context.Context, vals sight.Values) string {
						kind, _ := sight.ValueOf[string](vals, "kind")
						if opts := sizes[kind]; len(opts) > 0 {
							return opts[0].Value
						}
						return ""
					}).Help("Options depend on Kind.").HideFromIndex(),
				sight.Text("secret", sight.Get(func(it *SinkItem) string { return it.Secret })).Col(SinkSecret).
					Can("sink:see-secret").CanEdit("sink:edit-secret").Sensitive().Help("Can + CanEdit + Sensitive: left out of exports and search.").HideFromIndex(),
			).Help("Two columns by default; BelongsTo shows the value with Change and Clear."),
			sight.Section[SinkItem]("Stock and price",
				sight.Number("quantity", sight.Get(func(it *SinkItem) int64 { return it.Quantity })).Col(SinkQuantity).Min(0).Max(10000).Suffix("units").Sortable().
					Action(restock()).Help("Field.Action: Restock… sits beside the value on the detail page and the edit form."),
				sight.Number("ratio", sight.Get(func(it *SinkItem) float64 { return it.Ratio })).Col(SinkRatio).Step("0.01").Min(0).HideFromIndex(),
				sight.Money("price_cents", sight.Get(func(it *SinkItem) int64 { return it.PriceCents }), "USD").Col(SinkPrice).Label("Price").Min(0).Sortable().AuditValues(),
				sight.Date("due_on", sight.GetNull(func(it *SinkItem) *time.Time { return it.DueOn })).Col(SinkDueOn).Label("Due").Nullable().Sortable().
					DependsOn("active").
					VisibleWhen(func(_ context.Context, vals sight.Values) bool {
						on, _ := sight.ValueOf[bool](vals, "active")
						return on
					}),
				sight.DateTime("starts_at", sight.GetNull(func(it *SinkItem) *time.Time { return it.StartsAt })).Col(SinkStartsAt).Label("Starts").Nullable().HideFromIndex(),
				sight.Boolean("featured", sight.Get(func(it *SinkItem) bool { return it.Featured })).Col(SinkFeatured).HideFromIndex().
					Help("Boolean: a checkbox on the card."),
				sight.Toggle("active", sight.Get(func(it *SinkItem) bool { return it.Active })).Col(SinkActive).HideFromIndex(),
			),
			sight.Section[SinkItem]("Content",
				sight.Textarea("summary", sight.Get(func(it *SinkItem) string { return it.Summary })).Col(SinkSummary).Rows(3).HideFromIndex(),
				sight.Markdown("body", sight.Get(func(it *SinkItem) string { return it.Body })).Col(SinkBody).HideFromIndex(),
				sight.MultiSelect("channels", sight.Get(func(it *SinkItem) []string { return list(it.Channels) }), channels...).ColJSON(SinkChannels).HideFromIndex(),
				sight.Tags("keywords", sight.Get(func(it *SinkItem) []string { return list(it.Keywords) })).ColJSON(SinkKeywords).
					Placeholder("Type and press Enter").HideFromIndex(),
				sight.JSON("settings", sight.GetNull(func(it *SinkItem) *[]byte { return nullBytes(it.Settings) })).Col(SinkSettings).Nullable().HideFromIndex(),
				sight.KeyValue("labels", sight.GetNull(func(it *SinkItem) *[]byte { return nullBytes(it.Labels) })).Col(SinkLabels).Nullable().HideFromIndex(),
				sight.Text[SinkItem]("change_note", nil).Col(SinkChangeNote).Label("Change note").
					Help("WriteOnly: an input with no getter, written to its column and never read back.").WriteOnly(),
			).Columns(1),
			sight.Section[SinkItem]("Files",
				sight.File("attachment", sight.Get(func(it *SinkItem) string { return it.Attachment }), files).Col(SinkAttachment).HideFromIndex().
					Help("File: Remove brings the drop zone back."),
				sight.Image("cover", sight.Get(func(it *SinkItem) string { return it.Cover }), sight.Upload{Prefix: "sink/covers", MaxBytes: 2 << 20}).Col(SinkCover).HideFromIndex().
					Help("Image: the drop zone or the image, never both."),
				sight.Images("gallery", sight.Get(func(it *SinkItem) []string { return list(it.Gallery) }),
					sight.Upload{Prefix: "sink/gallery", MaxBytes: 2 << 20, MaxFiles: 6}).ColJSON(SinkGallery).HideFromIndex().
					Help("Images: thumbnails inside one drop zone, up to six."),
			).Help("Uploads go to memory storage."),
			sight.Section[SinkItem]("Record",
				sight.Badge("health", func(it *SinkItem) (string, sight.Tone) {
					switch {
					case !it.Active:
						return "Inactive", sight.Neutral
					case it.Quantity == 0:
						return "Empty", sight.Danger
					case it.Quantity < 5:
						return "Low", sight.Warning
					}
					return "Healthy", sight.Success
				}).Label("Health"),
				sight.DateTime("updated_at", sight.Get(func(it *SinkItem) time.Time { return it.UpdatedAt })).Label("Updated").OnlyOnDetail(),
				sight.Text("contact", sight.Get(func(it *SinkItem) string { return it.Email })).Label("Contact").ReadOnly().HideFromIndex(),
				sight.Text("site", sight.Get(func(it *SinkItem) string { return it.Website })).Label("Site").ReadOnly().HideWhenEmpty().HideFromIndex(),
				sight.File("spec", sight.Get(func(it *SinkItem) string { return it.Attachment }), files).
					Label("Spec sheet").ReadOnly().HideWhenEmpty().HideFromIndex(),
			).Aside(),
		).
		Filters(
			sight.FilterIn(SinkStatus, "Status", sinkStatus...),
			sight.FilterIn(SinkColor, "Color", colors[:4]...),
			sight.FilterBool(SinkActive, "Active"),
			sight.FilterBelongsTo(SinkCategory, "Category", cats),
			sight.FilterNumberRange(SinkQuantity, "Quantity"),
			sight.FilterDateRangeOn(SinkDueOn, "Due"),
			sight.FilterCustom("domain", "Email domain", sight.FilterInputText, func(_ context.Context, v sight.FilterValue) (nock.Expr, error) {
				d := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(strings.Join(v.Values, ""))), "@")
				return nock.Raw("lower(email) LIKE ?", "%@"+d), nil
			}),
		).
		Lenses(
			sight.Lens("featured", "Featured", sight.Where(SinkFeatured.Eq(true))),
			sight.Lens("published", "Published", sight.FilterPreset("status", "published")),
			sight.Lens("by-price", "By price", sight.SortBy("-price_cents"), sight.Columns("name", "price_cents", "status")),
		).
		Relations(
			sight.HasMany("notes", notes, NoteItem).Label("Notes").Inline(),
			sight.BelongsToMany("tags", tags, sight.Pivot[int64, int64]{Table: SinkItemTags, Parent: SinkTagItem, Related: SinkTagTag}).Label("Tags"),
		)
}

// Note is a row of sink_notes, a HasMany child of a kitchen sink item.
type Note struct {
	ID        int64     `db:"id"`
	ItemID    int64     `db:"item_id"`
	Body      string    `db:"body"`
	Pinned    bool      `db:"pinned"`
	CreatedAt time.Time `db:"created_at"`
}

// NoteResource is the notes of kitchen sink items. Its fields are set by
// noteFields once the item resource exists, since each names the other.
func NoteResource() *sight.Resource[Note, int64] {
	repo := sight.NockRepo[Note](SinkNotes, NoteID, sight.Unscoped(),
		sight.BeforeWrite(func(_ context.Context, _ any, id *int64, ch *sight.Changes) error {
			if id == nil {
				ch.Assign(NoteCreated.Set(time.Now().UTC()))
			}
			return nil
		}))
	return sight.NewResource("notes", repo, sight.Labels("Note", "Notes"), sight.Icon("file-text"), sight.InGroup("Kitchen Sink"),
		sight.Kind("note"), sight.DefaultSort("created_at", true), sight.Hidden()).
		Key(func(n *Note) int64 { return n.ID }).
		Title(func(n *Note) string { return n.Body })
}

func noteFields(notes *sight.Resource[Note, int64], items *sight.Resource[SinkItem, int64]) {
	notes.Fields(
		sight.BelongsTo("item_id", sight.Get(func(n *Note) int64 { return n.ItemID }), items).Col(NoteItem).Label("Item").Required(),
		sight.Textarea("body", sight.Get(func(n *Note) string { return n.Body })).Col(NoteBody).Required().MaxLen(500).Rows(3),
		sight.Toggle("pinned", sight.Get(func(n *Note) bool { return n.Pinned })).Col(NotePinned),
		sight.DateTime("created_at", sight.Get(func(n *Note) time.Time { return n.CreatedAt })).Label("Created").ExceptOnForms().Sortable(),
	)
}
