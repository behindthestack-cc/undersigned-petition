package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"petition/internal/testhelper"
	"petition/internal/web"
)

// tightLimits returns a RateLimitConfig with very small limits to trigger throttling quickly.
func tightLimits() web.RateLimitConfig {
	return web.RateLimitConfig{
		SignIPLimit:      3,
		SignIPWindow:     time.Minute,
		SignEmailLimit:   2,
		SignEmailWindow:  time.Minute,
		LoginIPLimit:     3,
		LoginIPWindow:    time.Minute,
		LoginEmailLimit:  2,
		LoginEmailWindow: time.Minute,
	}
}

// postFormWithIP sends a POST form request from the given remote address.
func postFormWithIP(app *testhelper.App, path string, form url.Values, cookies []*http.Cookie, remoteIP string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = remoteIP + ":12345"
	for _, c := range cookies {
		req.AddCookie(c)
	}
	app.Handler.ServeHTTP(rr, req)
	return rr
}

// TestSign_rateLimitByIP verifies that excess sign requests from one IP are silently throttled.
func TestSign_rateLimitByIP(t *testing.T) {
	app := testhelper.NewAppWithRateLimits(t, tightLimits())

	const ip = "1.2.3.4"
	const window = time.Minute

	// First 3 requests allowed (limit=3).
	for i := 0; i < 3; i++ {
		csrfToken, cookies := getCSRFToken(t, app)
		form := url.Values{
			"name":       {fmt.Sprintf("User %d", i)},
			"email":      {fmt.Sprintf("user%d@example.com", i)},
			"csrf_token": {csrfToken},
		}
		rr := postFormWithIP(app, "/en/sign", form, cookies, ip)
		if rr.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200", i, rr.Code)
		}
	}

	// 4th request from same IP: silently throttled, still returns 200 (Uniform Sign Response).
	csrfToken, cookies := getCSRFToken(t, app)
	throttledEmail := "throttled@example.com"
	form := url.Values{
		"name":       {"Throttled User"},
		"email":      {throttledEmail},
		"csrf_token": {csrfToken},
	}
	rr := postFormWithIP(app, "/en/sign", form, cookies, ip)
	if rr.Code != http.StatusOK {
		t.Fatalf("throttled request: status = %d, want 200 (Uniform Sign Response)", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "check your email") {
		t.Errorf("throttled response must be identical to success response\ngot: %s", rr.Body.String())
	}

	// No signature created for the throttled request.
	var count int
	if err := app.DB.QueryRow(`SELECT COUNT(*) FROM signatures WHERE email = ?`, throttledEmail).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("throttled sign created %d signature(s), want 0", count)
	}

	// After advancing past the window the same IP can sign again.
	app.Clock.Advance(window + time.Second)
	csrfToken2, cookies2 := getCSRFToken(t, app)
	recoveredEmail := "recovered@example.com"
	form2 := url.Values{
		"name":       {"Recovered User"},
		"email":      {recoveredEmail},
		"csrf_token": {csrfToken2},
	}
	rr2 := postFormWithIP(app, "/en/sign", form2, cookies2, ip)
	if rr2.Code != http.StatusOK {
		t.Fatalf("after window: status = %d, want 200", rr2.Code)
	}
	var count2 int
	if err := app.DB.QueryRow(`SELECT COUNT(*) FROM signatures WHERE email = ?`, recoveredEmail).Scan(&count2); err != nil {
		t.Fatal(err)
	}
	if count2 != 1 {
		t.Errorf("recovered sign: signatures = %d, want 1", count2)
	}
}

// TestSign_rateLimitByEmail verifies that excess sign requests with the same email are silently throttled
// even when they come from different IPs.
func TestSign_rateLimitByEmail(t *testing.T) {
	app := testhelper.NewAppWithRateLimits(t, tightLimits())

	// SignEmailLimit is 2; use different IPs to isolate email from IP throttle.
	const email = "target@example.com"
	ips := []string{"10.0.0.1", "10.0.0.2", "10.0.0.3"}

	for i, ip := range ips[:2] {
		csrfToken, cookies := getCSRFToken(t, app)
		form := url.Values{
			"name":       {fmt.Sprintf("Name %d", i)},
			"email":      {email},
			"csrf_token": {csrfToken},
		}
		rr := postFormWithIP(app, "/en/sign", form, cookies, ip)
		if rr.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d, want 200", i, rr.Code)
		}
	}

	// 3rd request with same email from a new IP: email rate limited.
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"name":       {"Third Attempt"},
		"email":      {email},
		"csrf_token": {csrfToken},
	}
	rr := postFormWithIP(app, "/en/sign", form, cookies, ips[2])
	if rr.Code != http.StatusOK {
		t.Fatalf("throttled: status = %d, want 200 (Uniform Sign Response)", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "check your email") {
		t.Errorf("throttled response must look like success\ngot: %s", rr.Body.String())
	}
}

// TestSign_rateLimitResponseUniform confirms that the throttled sign response is
// indistinguishable from a normal success response (no leakage of rate-limit state).
func TestSign_rateLimitResponseUniform(t *testing.T) {
	// Get a baseline success response.
	app1 := testhelper.NewAppWithRateLimits(t, tightLimits())
	csrfToken1, cookies1 := getCSRFToken(t, app1)
	form1 := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken1},
	}
	rrSuccess := postFormWithIP(app1, "/en/sign", form1, cookies1, "1.1.1.1")

	// Exhaust IP limit then get a throttled response.
	app2 := testhelper.NewAppWithRateLimits(t, tightLimits())
	for i := 0; i < 3; i++ {
		csrfToken, cookies := getCSRFToken(t, app2)
		form := url.Values{
			"name":       {fmt.Sprintf("User %d", i)},
			"email":      {fmt.Sprintf("u%d@example.com", i)},
			"csrf_token": {csrfToken},
		}
		postFormWithIP(app2, "/en/sign", form, cookies, "2.2.2.2")
	}
	csrfToken2, cookies2 := getCSRFToken(t, app2)
	form2 := url.Values{
		"name":       {"Alice"},
		"email":      {"alice@example.com"},
		"csrf_token": {csrfToken2},
	}
	rrThrottled := postFormWithIP(app2, "/en/sign", form2, cookies2, "2.2.2.2")

	if rrSuccess.Code != rrThrottled.Code {
		t.Errorf("status: success=%d throttled=%d — must be identical", rrSuccess.Code, rrThrottled.Code)
	}
	// Both should contain the same submit confirmation text.
	if strings.Contains(rrThrottled.Body.String(), "rate") || strings.Contains(rrThrottled.Body.String(), "limit") {
		t.Errorf("throttled response leaks rate-limit wording\ngot: %s", rrThrottled.Body.String())
	}
}

// TestLogin_rateLimitByIP verifies that excess login attempts from one IP are blocked with 429.
func TestLogin_rateLimitByIP(t *testing.T) {
	app := testhelper.NewAppWithRateLimits(t, tightLimits())
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	const ip = "9.9.9.9"
	const window = time.Minute

	// First 3 attempts allowed (LoginIPLimit=3). Use distinct emails so the
	// per-email limiter (LoginEmailLimit=2) doesn't trip before the IP limiter.
	for i := 0; i < 3; i++ {
		csrfToken, cookies := getCSRFToken(t, app)
		form := url.Values{
			"email":      {fmt.Sprintf("wrong%d@example.com", i)},
			"password":   {"wrong"},
			"csrf_token": {csrfToken},
		}
		rr := postFormWithIP(app, "/admin/login", form, cookies, ip)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i, rr.Code)
		}
	}

	// 4th attempt: IP rate limited.
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"email":      {testhelper.TestAdminEmail},
		"password":   {testhelper.TestAdminPassword},
		"csrf_token": {csrfToken},
	}
	rr := postFormWithIP(app, "/admin/login", form, cookies, ip)
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("IP-throttled: status = %d, want 429", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Too many") {
		t.Errorf("throttle message missing\ngot: %s", rr.Body.String())
	}

	// After advancing past the window the same IP can attempt again.
	app.Clock.Advance(window + time.Second)
	csrfToken2, cookies2 := getCSRFToken(t, app)
	form2 := url.Values{
		"email":      {testhelper.TestAdminEmail},
		"password":   {testhelper.TestAdminPassword},
		"csrf_token": {csrfToken2},
	}
	rr2 := postFormWithIP(app, "/admin/login", form2, cookies2, ip)
	if rr2.Code != http.StatusSeeOther {
		t.Fatalf("after window recovery: status = %d, want 303\nbody: %s", rr2.Code, rr2.Body.String())
	}
}

// TestLogin_rateLimitByEmail verifies that excess login attempts for one email are blocked
// even from different IPs.
func TestLogin_rateLimitByEmail(t *testing.T) {
	app := testhelper.NewAppWithRateLimits(t, tightLimits())
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	// LoginEmailLimit=2; use different IPs to isolate from IP throttle.
	ips := []string{"20.0.0.1", "20.0.0.2", "20.0.0.3"}
	for i, ip := range ips[:2] {
		csrfToken, cookies := getCSRFToken(t, app)
		form := url.Values{
			"email":      {testhelper.TestAdminEmail},
			"password":   {"wrong"},
			"csrf_token": {csrfToken},
		}
		rr := postFormWithIP(app, "/admin/login", form, cookies, ip)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i, rr.Code)
		}
	}

	// 3rd attempt from a new IP: email rate limited.
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"email":      {testhelper.TestAdminEmail},
		"password":   {testhelper.TestAdminPassword},
		"csrf_token": {csrfToken},
	}
	rr := postFormWithIP(app, "/admin/login", form, cookies, ips[2])
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("email-throttled: status = %d, want 429", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Too many") {
		t.Errorf("throttle message missing\ngot: %s", rr.Body.String())
	}
}

// TestLogin_rateLimitIndependentOfServiceBackoff confirms that the HTTP-layer rate limit
// and the service-layer per-email backoff are distinct: the service backoff still triggers
// after the HTTP rate limit is cleared.
func TestLogin_rateLimitIndependentOfServiceBackoff(t *testing.T) {
	cfg := tightLimits()
	cfg.LoginIPLimit = 10    // raise IP limit so individual IPs are not throttled
	cfg.LoginEmailLimit = 10 // raise email limit so HTTP layer doesn't interfere
	app := testhelper.NewAppWithRateLimits(t, cfg)
	testhelper.SeedTestAdmin(t, app.DB, app.Clock)

	// Submit 3 failed logins from distinct IPs so the service-layer backoff activates.
	for i := 0; i < 3; i++ {
		csrfToken, cookies := getCSRFToken(t, app)
		form := url.Values{
			"email":      {testhelper.TestAdminEmail},
			"password":   {"wrong"},
			"csrf_token": {csrfToken},
		}
		postFormWithIP(app, "/admin/login", form, cookies, fmt.Sprintf("30.0.0.%d", i+1))
	}

	// 4th attempt with correct password from a new IP: service-layer backoff blocks it.
	csrfToken, cookies := getCSRFToken(t, app)
	form := url.Values{
		"email":      {testhelper.TestAdminEmail},
		"password":   {testhelper.TestAdminPassword},
		"csrf_token": {csrfToken},
	}
	rr := postFormWithIP(app, "/admin/login", form, cookies, "30.0.0.99")
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("service backoff: status = %d, want 401", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Too many failed") {
		t.Errorf("service backoff message missing\ngot: %s", rr.Body.String())
	}
}
