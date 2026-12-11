// Package commerce is the shop world. A purchase is an order plus its
// lines. A return is a refund of one line, and it refuses a quantity
// above what that line still has. Nothing in the shell was added for
// that rule: the line handle carries the quantity, and the verb reads it.
package commerce

import (
	"fmt"

	"github.com/catdevman/mockagen/pkg/story"
)

// world is the value init registers. Tests and LoadPopulation
// must see that same pointer, or a plot compiles against one
// verb list and runs another.
var world = newWorld()

// init publishes the world under the name plots write. A test
// that forgets the import gets an unknown world instead of an
// empty verb list.
func init() { story.Register(world) }

// product is what a catalog handle points at. The plot says
// "mug"; the line stores the id.
type product struct {
	id  string
	sku string
}

// customer is the handle an order's who argument resolves to.
type customer struct {
	id string
}

// order is the handle a line names. The id is what the line row
// stores; the customer id is copied so the line does not have
// to look the order up again.
type order struct {
	id       string
	customer string
}

// line is a pointer on purpose. refund adds to refunded, and a copy
// stored in the handle table would let a second refund see the original
// quantity twice.
type line struct {
	id       string
	order    string
	qty      int
	refunded int
}

// newWorld is the closed commerce vocabulary. A return is the
// refund verb. There is no separate purchase verb: a purchase
// is an order plus its lines.
func newWorld() *story.World {
	w := story.NewWorld(
		"commerce",
		[]string{"product", "customer", "order", "line", "refund"},
		[]string{"product"},
	)
	w.Verb(story.Verb{
		Name: "products",
		Params: []story.Param{
			{Name: "n", Kind: story.KindInt, Required: true},
			{Name: "bind", Kind: story.KindBindList, Required: true},
		},
		Call: products,
	})
	w.Verb(story.Verb{
		Name: "customer",
		Params: []story.Param{
			{Name: "bind", Kind: story.KindBind, Required: true},
		},
		Call: customers,
	})
	w.Verb(story.Verb{
		Name: "order",
		Params: []story.Param{
			{Name: "who", Kind: story.KindHandle, Required: true},
			{Name: "on", Kind: story.KindDate, Required: true},
			{Name: "bind", Kind: story.KindBind},
		},
		Call: orders,
	})
	w.Verb(story.Verb{
		Name: "line",
		Params: []story.Param{
			{Name: "order", Kind: story.KindHandle, Required: true},
			{Name: "sku", Kind: story.KindHandle, Required: true},
			{Name: "qty", Kind: story.KindInt, Required: true},
			{Name: "bind", Kind: story.KindBind, Required: true},
		},
		Call: lines,
	})
	w.Verb(story.Verb{
		Name: "refund",
		Params: []story.Param{
			{Name: "line", Kind: story.KindHandle, Required: true},
			{Name: "qty", Kind: story.KindInt, Required: true},
			{Name: "on", Kind: story.KindDate, Required: true},
		},
		Call: refunds,
	})
	return w
}

// products builds the catalog once. n and bind have to agree,
// or a plot compiled against a name would have nothing to buy.
func products(c *story.Cast, a story.Args) error {
	if len(c.Rows("product")) > 0 {
		return fmt.Errorf("%w: products already exist", story.ErrInvariant)
	}
	names := a.Names("bind")
	n := a.Int("n")
	if n != len(names) || n < 1 {
		return fmt.Errorf("%w: n is %d but bind has %d names", story.ErrInvariant, n, len(names))
	}
	for _, name := range names {
		id := newID(c)
		if err := c.Bind(name, &product{id: id, sku: name}); err != nil {
			return err
		}
		if err := c.Append("product", map[string]story.Cell{
			"id":  story.Text(id),
			"sku": story.Text(name),
		}); err != nil {
			return err
		}
	}
	return nil
}

// customers binds one handle and writes the row. The name is
// left unset so filler can supply it; the plot did not.
func customers(c *story.Cast, a story.Args) error {
	id := newID(c)
	if err := c.Bind(a.Name("bind"), &customer{id: id}); err != nil {
		return err
	}
	return c.Append("customer", map[string]story.Cell{
		"id": story.Text(id),
	})
}

// orders binds the order only when the plot asked. A later line
// needs that handle; a plot with no lines does not.
func orders(c *story.Cast, a story.Args) error {
	who, ok := a.Ref("who").(*customer)
	if !ok {
		return story.Fail(a.Name("who"), fmt.Errorf("%w: who is not a customer", story.ErrInvariant))
	}
	id := newID(c)
	if a.Has("bind") {
		if err := c.Bind(a.Name("bind"), &order{id: id, customer: who.id}); err != nil {
			return err
		}
	}
	return c.Append("order", map[string]story.Cell{
		"id":          story.Text(id),
		"customer_id": story.Text(who.id),
		"ordered_on":  story.Date(a.Date("on")),
	})
}

// lines stores a pointer. refund adds to the quantity already
// returned, and a copied struct would let a second refund see
// the original quantity twice.
func lines(c *story.Cast, a story.Args) error {
	ord, ok := a.Ref("order").(*order)
	if !ok {
		return story.Fail(a.Name("order"), fmt.Errorf("%w: order is not an order", story.ErrInvariant))
	}
	sku, ok := a.Ref("sku").(*product)
	if !ok {
		return story.Fail(a.Name("sku"), fmt.Errorf("%w: sku is not a product", story.ErrInvariant))
	}
	qty := a.Int("qty")
	if qty < 1 {
		return story.Fail(a.Name("bind"), fmt.Errorf("%w: line qty %d", story.ErrInvariant, qty))
	}
	ln := &line{id: newID(c), order: ord.id, qty: qty}
	if err := c.Bind(a.Name("bind"), ln); err != nil {
		return err
	}
	return c.Append("line", map[string]story.Cell{
		"id":         story.Text(ln.id),
		"order_id":   story.Text(ord.id),
		"product_id": story.Text(sku.id),
		"qty":        story.Text(fmt.Sprintf("%d", qty)),
	})
}

// refunds refuses a quantity above what the line has left. The check
// happens before the row is appended, so a failure leaves the line's
// refunded count unchanged and the cast can be dropped cleanly.
func refunds(c *story.Cast, a story.Args) error {
	ln, ok := a.Ref("line").(*line)
	if !ok {
		return story.Fail(a.Name("line"), fmt.Errorf("%w: line is not a line", story.ErrInvariant))
	}
	qty := a.Int("qty")
	if qty < 1 {
		return story.Fail(a.Name("line"), fmt.Errorf("%w: refund qty %d", story.ErrInvariant, qty))
	}
	if ln.refunded+qty > ln.qty {
		return story.Fail(a.Name("line"), fmt.Errorf("%w: refund %d exceeds the %d still on the line",
			story.ErrInvariant, qty, ln.qty-ln.refunded))
	}
	ln.refunded += qty
	return c.Append("refund", map[string]story.Cell{
		"id":          story.Text(newID(c)),
		"line_id":     story.Text(ln.id),
		"qty":         story.Text(fmt.Sprintf("%d", qty)),
		"refunded_on": story.Date(a.Date("on")),
	})
}

// newID formats one draw from the story seed. It lives in this
// package so the shell does not grow an identity policy.
func newID(c *story.Cast) string {
	return fmt.Sprintf("%016x", c.Uint64())
}
