## Testing

### Core Principle

Tests verify behavior through public interfaces, not implementation details. Code can change entirely; tests shouldn't break unless behavior changed.

### Good Tests

Use the standard library `testing` package only (`t.Fatalf`, `t.Errorf`, got/want). The module deliberately has no test dependencies: no assertion libraries, no mock frameworks.

Integration-style tests that exercise real code paths through public APIs. They describe *what* the system does, not *how*.

```go
// GOOD: Tests observable behavior through the public interface
func TestCreateUser_MakesUserRetrievable(t *testing.T) {
    user, err := CreateUser(ctx, CreateUserParams{Name: "Alice"})
    if err != nil {
        t.Fatalf("CreateUser: %v", err)
    }

    got, err := GetUser(ctx, user.ID)
    if err != nil {
        t.Fatalf("GetUser: %v", err)
    }

    if want := "Alice"; got.Name != want {
        t.Errorf("Name = %q, want %q", got.Name, want)
    }
}
```

Guidelines:
- Test behavior users/callers care about
- Use the public API only
- Survive internal refactors
- One logical assertion per test

### Bad Tests

```go
// BAD: Hand-rolled spy on an internal collaborator, tests HOW not WHAT
func TestCheckout_CallsPaymentServiceProcess(t *testing.T) {
    spy := &spyPayment{}

    if err := Checkout(ctx, cart, spy); err != nil {
        t.Fatalf("Checkout: %v", err)
    }
    if spy.calls != 1 {
        t.Errorf("Process calls = %d, want 1", spy.calls)
    }
    // Asserts on an internal call, not behavior
}

// BAD: Bypasses the interface to verify via database
func TestCreateUser_SavesToDatabase(t *testing.T) {
    if _, err := CreateUser(ctx, CreateUserParams{Name: "Alice"}); err != nil {
        t.Fatalf("CreateUser: %v", err)
    }

    var name string
    err := db.QueryRow("SELECT name FROM users WHERE name = $1", "Alice").Scan(&name)
    if err != nil {
        t.Fatalf("query: %v", err)
    }
    // Bypasses public API to verify via side channel
}
```

Red flags:
- Mocking internal collaborators (your own packages/structs)
- Testing unexported functions
- Asserting on call counts/order of internal calls
- Test breaks when refactoring without behavior change
- Test name describes HOW not WHAT
- Verifying through external means (e.g. querying a DB) instead of through the interface

### Mocking

Fake at system boundaries only:
- External APIs (payment, email, etc.)
- Time/randomness
- File system or databases when a real instance isn't practical

Never mock your own packages or internal collaborators. If something is hard to test without mocking internals, redesign the interface.

Prefer SDK-style interfaces over generic fetchers at boundaries — each function is independently mockable with a single return shape, no conditional logic in test setup.

### TDD Workflow: Vertical Slices

Do NOT write all tests first, then all implementation. That produces tests that verify imagined behavior and are insensitive to real changes.

Correct approach — one test, one implementation, repeat:

```
RED→GREEN: test1→impl1
RED→GREEN: test2→impl2
RED→GREEN: test3→impl3
```

Each test responds to what you learned from the previous cycle. Never refactor while RED — get to GREEN first.

### Interface Design

**Deep Modules** — Prefer deep modules: small interface, deep implementation. A few methods with simple params hiding complex logic behind them. Avoid shallow modules: large interface with many methods that just pass through to thin implementation. When designing, ask: can I reduce the number of methods? Can I simplify the parameters? Can I hide more complexity inside?

**Design for Testability**:
- Accept dependencies, don't create them — pass external dependencies in rather than constructing them internally.
- Return results, don't produce side effects — a function that returns a value is easier to test than one that mutates state.
- Small surface area — fewer methods = fewer tests needed, fewer params = simpler test setup.

## Architecture

- Keep modules focused on a single responsibility
- Prefer composition over inheritance
- Avoid large mutation chains of objects. 
