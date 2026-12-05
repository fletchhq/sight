// Package kitchensink is a Sight panel that puts every field kind, filter,
// lens, relation, action, dashboard widget, custom page, and ui component on
// screen at once, over a seeded SQLite database.
package kitchensink

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/fletch/nock/diff"
	"github.com/fletchhq/sight"
)

const schema = `
CREATE TABLE users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  email TEXT NOT NULL UNIQUE,
  role TEXT NOT NULL DEFAULT 'member',
  active BOOLEAN NOT NULL DEFAULT true,
  joined_on TIMESTAMP
);
CREATE TABLE categories (slug TEXT PRIMARY KEY, name TEXT NOT NULL);
CREATE TABLE tags (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE,
  deleted_at TIMESTAMP
);
CREATE TABLE products (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  sku TEXT NOT NULL UNIQUE,
  category TEXT NOT NULL REFERENCES categories(slug),
  price_cents INTEGER NOT NULL DEFAULT 0,
  stock INTEGER NOT NULL DEFAULT 0 CHECK (stock >= 0),
  status TEXT NOT NULL DEFAULT 'draft'
);
CREATE TABLE orders (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  number TEXT NOT NULL UNIQUE,
  user_id INTEGER NOT NULL REFERENCES users(id),
  product_id INTEGER NOT NULL REFERENCES products(id),
  status TEXT NOT NULL,
  total_cents INTEGER NOT NULL,
  placed_at TIMESTAMP NOT NULL
);
CREATE TABLE sink_items (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  email TEXT NOT NULL DEFAULT '',
  website TEXT NOT NULL DEFAULT '',
  summary TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  settings TEXT,
  labels TEXT,
  quantity INTEGER NOT NULL DEFAULT 0,
  ratio REAL NOT NULL DEFAULT 0,
  price_cents INTEGER NOT NULL DEFAULT 0,
  featured BOOLEAN NOT NULL DEFAULT false,
  active BOOLEAN NOT NULL DEFAULT true,
  color TEXT NOT NULL DEFAULT 'blue',
  status TEXT NOT NULL DEFAULT 'draft',
  kind TEXT NOT NULL DEFAULT 'physical',
  size TEXT NOT NULL DEFAULT '',
  channels TEXT NOT NULL DEFAULT '[]',
  keywords TEXT NOT NULL DEFAULT '[]',
  due_on TIMESTAMP,
  starts_at TIMESTAMP,
  attachment TEXT NOT NULL DEFAULT '',
  cover TEXT NOT NULL DEFAULT '',
  gallery TEXT NOT NULL DEFAULT '[]',
  change_note TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL REFERENCES categories(slug),
  owner_id INTEGER REFERENCES users(id),
  secret TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMP NOT NULL
);
CREATE TABLE sink_item_tags (
  item_id INTEGER NOT NULL REFERENCES sink_items(id) ON DELETE CASCADE,
  tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
  PRIMARY KEY (item_id, tag_id)
);
CREATE TABLE sink_notes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  item_id INTEGER NOT NULL REFERENCES sink_items(id) ON DELETE CASCADE,
  body TEXT NOT NULL,
  pinned BOOLEAN NOT NULL DEFAULT false,
  created_at TIMESTAMP NOT NULL
);
CREATE TABLE articles (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  title TEXT NOT NULL,
  teaser TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  body_html TEXT NOT NULL DEFAULT '',
  legal TEXT NOT NULL DEFAULT '',
  updated_at TIMESTAMP NOT NULL
);
CREATE TABLE fletch_audit_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  occurred_at TIMESTAMP NOT NULL,
  actor TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL,
  resource TEXT NOT NULL DEFAULT '',
  outcome TEXT NOT NULL CHECK (outcome IN ('success', 'failure', 'denied')),
  request_id TEXT NOT NULL DEFAULT '',
  ip TEXT NOT NULL DEFAULT '',
  metadata TEXT NOT NULL DEFAULT '{}'
)`

// Migrate creates the kitchen sink's tables and Sight's state tables on a
// SQLite database.
func Migrate(ctx context.Context, db *sql.DB) error {
	var next diff.Schema
	for _, td := range sight.Tables {
		next.Tables = append(next.Tables, td.Spec())
	}
	state, err := diff.Generate(&diff.Schema{}, &next, diff.Options{Dialect: diff.SQLite})
	if err != nil {
		return err
	}
	var ddl strings.Builder
	for _, ln := range strings.Split(state.Up, "\n") {
		if s := strings.TrimSpace(ln); s != "" && !strings.HasPrefix(s, "--") {
			ddl.WriteString(ln + "\n")
		}
	}
	for _, stmt := range strings.Split(schema+";"+ddl.String(), ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("kitchensink: migrate: %w", err)
		}
	}
	return nil
}

// Seed fills the tables with a small, realistic data set: five users,
// four categories, six tags, five products, forty orders over the last
// thirty days, and exactly three kitchen sink items, so the last row of
// that table sits near the bottom of a short scroll box.
func Seed(ctx context.Context, db nock.DB, now time.Time) error {
	now = now.UTC().Truncate(time.Second)
	day := func(n int) time.Time { return now.AddDate(0, 0, n) }
	exec := func(q nock.Query) error {
		_, err := nock.Exec(ctx, db, q)
		return err
	}
	for i, u := range []struct{ name, email, role string }{
		{"Ada Lovelace", "ada@example.com", "admin"},
		{"Grace Hopper", "grace@example.com", "editor"},
		{"Alan Turing", "alan@example.com", "member"},
		{"Katherine Johnson", "katherine@example.com", "member"},
		{"Edsger Dijkstra", "edsger@example.com", "viewer"},
	} {
		if err := exec(nock.Insert(Users).Values(UserName.Set(u.name), UserEmail.Set(u.email), UserRole.Set(u.role),
			UserActive.Set(i != 4), UserJoined.Set(day(-400+i*60)))); err != nil {
			return err
		}
	}
	for _, c := range [][2]string{{"hardware", "Hardware"}, {"software", "Software"}, {"services", "Services"}, {"supplies", "Supplies"}} {
		if err := exec(nock.Insert(Categories).Values(CategorySlug.Set(c[0]), CategoryName.Set(c[1]))); err != nil {
			return err
		}
	}
	for _, name := range []string{"new", "sale", "eco", "bulk", "fragile", "imported"} {
		if err := exec(nock.Insert(Tags).Values(TagName.Set(name))); err != nil {
			return err
		}
	}
	for _, p := range []struct {
		name, sku, cat, status string
		price, stock           int64
	}{
		{"Mechanical keyboard", "KB-100", "hardware", "active", 12900, 42},
		{"USB-C dock", "DK-220", "hardware", "active", 18900, 7},
		{"Team license", "SW-TEAM", "software", "active", 49900, 0},
		{"Onboarding session", "SV-ONB", "services", "draft", 25000, 0},
		{"Label tape", "SP-TAPE", "supplies", "archived", 1299, 380},
	} {
		if err := exec(nock.Insert(Products).Values(ProductName.Set(p.name), ProductSKU.Set(p.sku), ProductCategory.Set(p.cat),
			ProductPrice.Set(p.price), ProductStock.Set(p.stock), ProductStatus.Set(p.status))); err != nil {
			return err
		}
	}
	statuses := []string{"paid", "shipped", "shipped", "refunded", "pending"}
	prices := []int64{12900, 18900, 49900, 25000, 1299}
	for i := range 40 {
		product := int64(i%5 + 1)
		if err := exec(nock.Insert(Orders).Values(OrderNumber.Set(fmt.Sprintf("SO-%04d", 1001+i)), OrderUser.Set(int64(i%5+1)),
			OrderProduct.Set(product), OrderStatus.Set(statuses[i%len(statuses)]), OrderTotal.Set(prices[product-1]*int64(1+i%3)),
			OrderPlacedAt.Set(now.Add(-time.Duration(i*17)*time.Hour)))); err != nil {
			return err
		}
	}
	owner := int64(1)
	for _, it := range []SinkItem{
		{Name: "Everything enabled", Email: "ops@example.com", Website: "https://example.com", Summary: "Every field has a value.",
			Body: "A **Markdown** body.\n\nWith two paragraphs.", Settings: []byte(`{"retries": 3, "regions": ["us", "eu"]}`),
			Labels: []byte(`{"env": "prod", "team": "platform"}`), Quantity: 12, Ratio: 0.75, PriceCents: 129900, Featured: true, Active: true,
			Color: "green", Status: "published", Kind: "physical", Size: "m", Channels: []byte(`["web","email"]`), Keywords: []byte(`["alpha","beta"]`),
			DueOn: ptr(day(14)), StartsAt: ptr(day(-2).Add(9 * time.Hour)), Category: "hardware", OwnerID: &owner, Secret: "s3cr3t",
			Attachment: SeedAttachment, Cover: SeedCover, Gallery: seedGallery()},
		{Name: "Mostly empty", Category: "software", Quantity: 0, Color: "blue", Status: "draft", Kind: "digital", Size: "download",
			Channels: []byte(`[]`), Keywords: []byte(`[]`), Gallery: []byte(`[]`), Active: true},
		{Name: "Archived sample", Email: "old@example.com", Summary: "Kept for the archive lens.", Quantity: 3, Ratio: 1.5, PriceCents: 999,
			Color: "red", Status: "archived", Kind: "service", Size: "hour", Channels: []byte(`["phone"]`), Keywords: []byte(`["legacy"]`), Gallery: []byte(`[]`),
			DueOn: ptr(day(-30)), Category: "services"},
	} {
		if err := exec(nock.Insert(SinkItems).Values(it.assignments(now)...)); err != nil {
			return err
		}
	}
	for _, pair := range [][2]int64{{1, 1}, {1, 2}, {1, 3}, {3, 6}} {
		if err := exec(nock.Insert(SinkItemTags).Values(SinkTagItem.Set(pair[0]), SinkTagTag.Set(pair[1]))); err != nil {
			return err
		}
	}
	if err := seedArticles(exec, now); err != nil {
		return err
	}
	for i, n := range []struct {
		item int64
		body string
		pin  bool
	}{{1, "Checked every field by hand.", true}, {1, "Uploads go to memory storage.", false}, {3, "Archived after review.", false}} {
		if err := exec(nock.Insert(SinkNotes).Values(NoteItem.Set(n.item), NoteBody.Set(n.body), NotePinned.Set(n.pin),
			NoteCreated.Set(now.Add(-time.Duration(i+1)*time.Hour)))); err != nil {
			return err
		}
	}
	return nil
}

func ptr[T any](v T) *T { return &v }
