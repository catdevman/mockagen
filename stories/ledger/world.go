// Package ledger is the bank world. It exists so the shell can be
// checked against a shape the other two worlds do not have. A household
// shares an id. A refund caps a number on one row a handle already
// names. A transfer does neither: it appends two entry rows that carry
// the same transfer id, and it will not do that until it has added up
// the entries already written on the source account.
//
// The balance is that sum. It is not a column, and it is not a field
// the shell keeps. Storing it in both places would let them drift, and
// the shell would then be asked to keep them in step.
package ledger

import (
	"fmt"
	"strconv"

	"github.com/catdevman/mockagen/pkg/story"
)

// world is the value init registers. Tests and LoadPopulation
// must see that same pointer.
var world = newWorld()

// init publishes the world under the name plots write. A test
// that forgets the import gets an unknown world instead of an
// empty verb list.
func init() { story.Register(world) }

// customer is the handle an account's who argument resolves to.
type customer struct {
	id string
}

// account is the handle a transfer names. It has no balance.
// The balance is the sum of the entry rows, and storing it here
// too would let the two drift.
type account struct {
	id       string
	customer string
	kind     string
}

// newWorld is the closed ledger vocabulary. There is no keep
// table: a customer's accounts belong to the cast and die with it.
func newWorld() *story.World {
	w := story.NewWorld(
		"ledger",
		[]string{"customer", "account", "entry"},
		nil,
	)
	w.Verb(story.Verb{
		Name: "customer",
		Params: []story.Param{
			{Name: "bind", Kind: story.KindBind, Required: true},
		},
		Call: customers,
	})
	w.Verb(story.Verb{
		Name: "account",
		Params: []story.Param{
			{Name: "who", Kind: story.KindHandle, Required: true},
			{Name: "kind", Kind: story.KindString, Required: true},
			{Name: "bind", Kind: story.KindBind, Required: true},
			{Name: "opening", Kind: story.KindInt},
		},
		Call: accounts,
	})
	w.Verb(story.Verb{
		Name: "deposit",
		Params: []story.Param{
			{Name: "account", Kind: story.KindHandle, Required: true},
			{Name: "amount", Kind: story.KindInt, Required: true},
			{Name: "on", Kind: story.KindDate, Required: true},
		},
		Call: deposits,
	})
	w.Verb(story.Verb{
		Name: "transfer",
		Params: []story.Param{
			{Name: "from", Kind: story.KindHandle, Required: true},
			{Name: "to", Kind: story.KindHandle, Required: true},
			{Name: "amount", Kind: story.KindInt, Required: true},
			{Name: "on", Kind: story.KindDate, Required: true},
			{Name: "bind", Kind: story.KindBind},
		},
		Call: transfers,
	})
	return w
}

// customers binds one handle and writes the row. Nothing else
// on the row is the plot's to choose.
func customers(c *story.Cast, a story.Args) error {
	id := newID(c)
	if err := c.Bind(a.Name("bind"), &customer{id: id}); err != nil {
		return err
	}
	return c.Append("customer", map[string]story.Cell{
		"id": story.Text(id),
	})
}

// accounts writes the account and, when opening is set, an entry for
// that amount. The account row itself has no balance column. Later
// verbs add the entries up.
func accounts(c *story.Cast, a story.Args) error {
	who, ok := a.Ref("who").(*customer)
	if !ok {
		return story.Fail(a.Name("who"), fmt.Errorf("%w: who is not a customer", story.ErrInvariant))
	}
	kind := a.String("kind")
	if kind == "" {
		return story.Fail(a.Name("bind"), fmt.Errorf("%w: account kind is empty", story.ErrInvariant))
	}
	opening := 0
	if a.Has("opening") {
		opening = a.Int("opening")
	}
	if opening < 0 {
		return story.Fail(a.Name("bind"), fmt.Errorf("%w: opening %d", story.ErrInvariant, opening))
	}
	id := newID(c)
	if err := c.Bind(a.Name("bind"), &account{id: id, customer: who.id, kind: kind}); err != nil {
		return err
	}
	if err := c.Append("account", map[string]story.Cell{
		"id":          story.Text(id),
		"customer_id": story.Text(who.id),
		"kind":        story.Text(kind),
	}); err != nil {
		return err
	}
	if opening == 0 {
		return nil
	}
	// No occurred_on: the plot did not name a day, and a made-up one
	// would look like a transaction the file never asked for.
	return c.Append("entry", map[string]story.Cell{
		"id":          story.Text(newID(c)),
		"account_id":  story.Text(id),
		"transfer_id": story.Null(),
		"amount":      story.Text(strconv.Itoa(opening)),
		"occurred_on": story.Null(),
		"memo":        story.Text("opening"),
	})
}

// deposits writes one positive entry. The account row is not
// updated, because it does not carry a balance.
func deposits(c *story.Cast, a story.Args) error {
	acct, ok := a.Ref("account").(*account)
	if !ok {
		return story.Fail(a.Name("account"), fmt.Errorf("%w: account is not an account", story.ErrInvariant))
	}
	amount := a.Int("amount")
	if amount < 1 {
		return story.Fail(a.Name("account"), fmt.Errorf("%w: deposit %d", story.ErrInvariant, amount))
	}
	return c.Append("entry", map[string]story.Cell{
		"id":          story.Text(newID(c)),
		"account_id":  story.Text(acct.id),
		"transfer_id": story.Null(),
		"amount":      story.Text(strconv.Itoa(amount)),
		"occurred_on": story.Date(a.Date("on")),
		"memo":        story.Text("deposit"),
	})
}

// transfers writes both legs or neither. The balance check reads the
// entries already in the cast. It does not read a column, because the
// account row does not have one.
func transfers(c *story.Cast, a story.Args) error {
	from, ok := a.Ref("from").(*account)
	if !ok {
		return story.Fail(a.Name("from"), fmt.Errorf("%w: from is not an account", story.ErrInvariant))
	}
	to, ok := a.Ref("to").(*account)
	if !ok {
		return story.Fail(a.Name("to"), fmt.Errorf("%w: to is not an account", story.ErrInvariant))
	}
	if from.id == to.id {
		return story.Fail(a.Name("from"), fmt.Errorf("%w: transfer to the same account", story.ErrInvariant))
	}
	amount := a.Int("amount")
	if amount < 1 {
		return story.Fail(a.Name("from"), fmt.Errorf("%w: transfer %d", story.ErrInvariant, amount))
	}
	if bal := balance(c, from.id); bal < amount {
		return story.Fail(a.Name("from"), fmt.Errorf("%w: transfer %d exceeds balance %d", story.ErrInvariant, amount, bal))
	}
	tid := newID(c)
	if a.Has("bind") {
		if err := c.Bind(a.Name("bind"), tid); err != nil {
			return err
		}
	}
	if err := c.Append("entry", transferLeg(c, from.id, tid, -amount, a)); err != nil {
		return err
	}
	return c.Append("entry", transferLeg(c, to.id, tid, amount, a))
}

// transferLeg is one side of a pair. The caller writes both
// only after the balance check, so a refusal leaves no leg.
func transferLeg(c *story.Cast, accountID, tid string, amount int, a story.Args) map[string]story.Cell {
	return map[string]story.Cell{
		"id":          story.Text(newID(c)),
		"account_id":  story.Text(accountID),
		"transfer_id": story.Text(tid),
		"amount":      story.Text(strconv.Itoa(amount)),
		"occurred_on": story.Date(a.Date("on")),
		"memo":        story.Text("transfer"),
	}
}

// balance is the sum of the entry rows for one account. Scanning the
// cast is the point: there is no second store to keep in step with it.
func balance(c *story.Cast, accountID string) int {
	n := 0
	for _, row := range c.Rows("entry") {
		if row.Text("account_id") != accountID {
			continue
		}
		v, err := strconv.Atoi(row.Text("amount"))
		if err != nil {
			continue
		}
		n += v
	}
	return n
}

// newID formats one draw from the story seed. It lives in this
// package so the shell does not grow an identity policy.
func newID(c *story.Cast) string {
	return fmt.Sprintf("%016x", c.Uint64())
}
