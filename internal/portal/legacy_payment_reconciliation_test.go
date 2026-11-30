package portal

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestLegacyPaymentRequiresReconciliation(t *testing.T) {
	f := newPaidFixture(t)
	ctx := context.Background()
	_, otherSecret := f.register(t, "Other legacy family")
	otherCookie := childCookie(t, f, "Other legacy family", otherSecret)
	for _, state := range []string{"pending", "authorized", "failed", "partially_refunded"} {
		t.Run(state, func(t *testing.T) {
			name := "Legacy " + state
			id, secret := f.register(t, name)
			cookie := childCookie(t, f, name, secret)
			orderID := "order_" + token()[:16]
			refunded := 0
			if state == "partially_refunded" {
				refunded = 1000
			}
			if _, err := f.pool.Exec(ctx, `INSERT INTO app_private.consultation_order
				(id,registration_id,amount_paise,currency,status,refunded_paise)
				VALUES($1,$2,23700,'INR',$3,$4)`, orderID, id, state, refunded); err != nil {
				t.Fatal(err)
			}
			appointment := map[string]string{"registration_id": id, "doctor_id": f.doctors[0].ID,
				"starts_at": f.start.Format(time.RFC3339), "ends_at": f.start.Add(30 * time.Minute).Format(time.RFC3339)}
			for _, path := range []string{"/api/public/registrations/" + id + "/appointment", "/api/family/appointments"} {
				w := portalRequest(f.router, "POST", path, appointment, cookie, secret)
				expectCode(t, w, 409)
				if !strings.Contains(w.Body.String(), "reconciliation") {
					t.Fatalf("booking lacks reconciliation guidance: %s", w.Body.String())
				}
			}
			for _, path := range []string{"/api/public/registrations/" + id + "/order/itemized-v1", "/api/family/registrations/" + id + "/order/itemized-v1"} {
				w := portalRequest(f.router, "POST", path, nil, cookie, secret)
				expectCode(t, w, 409)
				if !strings.Contains(w.Body.String(), "reconciliation") {
					t.Fatalf("checkout lacks reconciliation guidance: %s", w.Body.String())
				}
			}
			expectCode(t, portalRequest(f.router, "POST", "/api/public/registrations/"+id+"/order/itemized-v1", nil, nil, token()), 404)
			expectCode(t, portalRequest(f.router, "POST", "/api/family/registrations/"+id+"/order/itemized-v1", nil, otherCookie, ""), 404)
			for _, path := range []string{"/api/public/registrations/" + id, "/api/family/registrations/" + id, "/api/registrations/" + id} {
				requestCookie := cookie
				if strings.HasPrefix(path, "/api/registrations/") {
					requestCookie = f.adminCookie
				}
				w := portalRequest(f.router, "GET", path, nil, requestCookie, secret)
				expectCode(t, w, 200)
				if got := decodeResponse[map[string]any](t, w)["payment_status"]; got != "reconciliation_required" {
					t.Fatalf("%s reports payment status %v", path, got)
				}
				if strings.HasPrefix(path, "/api/family/") {
					value := decodeResponse[FamilyRegistration](t, w)
					if value.AmountPaise != nil || value.Price != nil {
						t.Fatalf("family response shows an unrelated price: %+v", value)
					}
				}
			}
			list := portalRequest(f.router, "GET", "/api/family/registrations", nil, cookie, "")
			expectCode(t, list, 200)
			items := decodeResponse[[]FamilyRegistration](t, list)
			if len(items) != 1 || items[0].ID != id || items[0].PaymentStatus != "reconciliation_required" {
				t.Fatalf("family list hides reconciliation: %+v", items)
			}
			var count, amount int
			var storedState string
			if err := f.pool.QueryRow(ctx, `SELECT count(*),min(amount_paise),min(status) FROM app_private.consultation_order WHERE registration_id=$1`, id).Scan(&count, &amount, &storedState); err != nil {
				t.Fatal(err)
			}
			if count != 1 || amount != 23700 || storedState != state || f.gateway.creates != 0 {
				t.Fatalf("legacy order changed or gateway called: count=%d amount=%d state=%s creates=%d", count, amount, storedState, f.gateway.creates)
			}
		})
	}
}

func TestLegacyPaymentCaptureBeforeBooking(t *testing.T) {
	f := newPaidFixture(t)
	ctx := context.Background()
	id, secret := f.register(t, "Legacy captured child")
	orderID := "order_" + token()[:16]
	if _, err := f.pool.Exec(ctx, `INSERT INTO app_private.consultation_order(id,registration_id,amount_paise,currency) VALUES($1,$2,23700,'INR')`, orderID, id); err != nil {
		t.Fatal(err)
	}
	p := Payment{ID: "pay_" + token()[:16], OrderID: orderID, Amount: 23700, Currency: "INR", Status: "captured", Captured: true}
	wrong := p
	wrong.Amount++
	if err := f.server.applyPayment(ctx, wrong, ""); err == nil {
		t.Fatal("mismatched amount accepted")
	}
	wrong = p
	wrong.Currency = "USD"
	if err := f.server.applyPayment(ctx, wrong, ""); err == nil {
		t.Fatal("mismatched currency accepted")
	}
	if err := f.server.applyPayment(ctx, p, "legacy-capture-"+id); err != nil {
		t.Fatal(err)
	}
	if err := f.server.applyPayment(ctx, p, "legacy-capture-"+id); err != nil {
		t.Fatal(err)
	}
	late := p
	late.Status, late.Captured = "authorized", false
	if err := f.server.applyPayment(ctx, late, "legacy-late-"+id); err != nil {
		t.Fatal(err)
	}
	appointment := f.book(t, id, secret, f.doctors[0].ID, f.start)
	f.status(t, appointment, "paid_pending_admin")
	var linked, status, currency string
	var amount int
	var noEarning bool
	if err := f.pool.QueryRow(ctx, `SELECT o.appointment_id::text,o.status,o.amount_paise,o.currency,
		a.earning_doctor_id IS NULL AND a.earning_paise IS NULL AND a.earning_policy IS NULL
		FROM app_private.consultation_order o JOIN app_private.appointment a ON a.id=o.appointment_id WHERE o.id=$1`, orderID).Scan(&linked, &status, &amount, &currency, &noEarning); err != nil {
		t.Fatal(err)
	}
	if linked != appointment || status != "paid" || amount != 23700 || currency != "INR" || !noEarning || f.gateway.creates != 0 {
		t.Fatalf("legacy payment not preserved: %s %s %d %s noEarning=%v creates=%d", linked, status, amount, currency, noEarning, f.gateway.creates)
	}
	expectCode(t, portalRequest(f.router, "POST", "/api/public/registrations/"+id+"/order/itemized-v1", nil, nil, secret), 409)
}

func TestLegacyPaymentWithExistingAppointmentFailsClosed(t *testing.T) {
	f := newPaidFixture(t)
	ctx := context.Background()
	id, secret := f.register(t, "Legacy existing appointment")
	appointment := f.book(t, id, secret, f.doctors[0].ID, f.start)
	cookie := childCookie(t, f, "Legacy existing appointment", secret)
	orderID := "order_" + token()[:16]
	if _, err := f.pool.Exec(ctx, `INSERT INTO app_private.consultation_order(id,registration_id,amount_paise,currency) VALUES($1,$2,23700,'INR')`, orderID, id); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 3)
	for _, path := range []string{"/api/family/registrations/" + id + "/order/itemized-v1", "/api/public/registrations/" + id + "/order/itemized-v1"} {
		go func() {
			w := portalRequest(f.router, "POST", path, nil, cookie, secret)
			if w.Code != 409 {
				results <- fmt.Errorf("checkout status=%d", w.Code)
				return
			}
			results <- nil
		}()
	}
	go func() {
		p := Payment{ID: "pay_" + token()[:16], OrderID: orderID, Amount: 23700, Currency: "INR", Status: "captured", Captured: true}
		results <- f.server.applyPayment(ctx, p, "")
	}()
	for i := 0; i < 3; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	f.status(t, appointment, "awaiting_payment")
	for _, path := range []string{"/api/public/registrations/" + id, "/api/family/registrations/" + id} {
		w := portalRequest(f.router, "GET", path, nil, cookie, secret)
		expectCode(t, w, 200)
		if got := decodeResponse[map[string]any](t, w)["payment_status"]; got != "reconciliation_required" {
			t.Fatalf("%s hides the ambiguous capture: %v", path, got)
		}
		if strings.HasPrefix(path, "/api/family/") {
			value := decodeResponse[FamilyRegistration](t, w)
			if value.AmountPaise != nil || value.Price != nil {
				t.Fatalf("family response shows an unrelated price: %+v", value)
			}
		}
	}
	var count int
	var unlinked bool
	if err := f.pool.QueryRow(ctx, `SELECT count(*),bool_and(appointment_id IS NULL) FROM app_private.consultation_order WHERE registration_id=$1`, id).Scan(&count, &unlinked); err != nil {
		t.Fatal(err)
	}
	if count != 1 || !unlinked || f.gateway.creates != 0 {
		t.Fatalf("ambiguous legacy capture changed association or created checkout: count=%d unlinked=%v creates=%d", count, unlinked, f.gateway.creates)
	}
	expectCode(t, portalRequest(f.router, "POST", "/api/public/registrations/"+id+"/order/itemized-v1", nil, nil, secret), 409)
	if _, err := f.pool.Exec(ctx, `UPDATE app_private.appointment SET status='expired',hold_expires_at=NULL WHERE id=$1`, appointment); err != nil {
		t.Fatal(err)
	}
	body := map[string]string{"doctor_id": f.doctors[0].ID, "starts_at": f.start.Format(time.RFC3339), "ends_at": f.start.Add(30 * time.Minute).Format(time.RFC3339)}
	expectCode(t, portalRequest(f.router, "POST", "/api/public/registrations/"+id+"/appointment", body, nil, secret), 409)
}

func TestLegacyPaymentDoesNotReplaceAnExistingOrder(t *testing.T) {
	f := newPaidFixture(t)
	ctx := context.Background()
	id, secret := f.register(t, "Legacy duplicate child")
	appointment := f.book(t, id, secret, f.doctors[0].ID, f.start)
	current := f.order(t, id, secret)
	cookie := childCookie(t, f, "Legacy duplicate child", secret)
	legacy := "order_" + token()[:16]
	if _, err := f.pool.Exec(ctx, `INSERT INTO app_private.consultation_order(id,registration_id,amount_paise,currency,status) VALUES($1,$2,23700,'INR','paid')`, legacy, id); err != nil {
		t.Fatal(err)
	}
	before := f.gateway.creates
	w := portalRequest(f.router, "POST", "/api/public/registrations/"+id+"/order/itemized-v1", nil, nil, secret)
	expectCode(t, w, 409)
	if !strings.Contains(w.Body.String(), "reconciliation") || f.gateway.creates != before {
		t.Fatal("existing unlinked payment did not block the current checkout")
	}
	w = portalRequest(f.router, "GET", "/api/family/registrations/"+id, nil, cookie, "")
	expectCode(t, w, 200)
	family := decodeResponse[FamilyRegistration](t, w)
	if family.PaymentStatus != "reconciliation_required" || family.AmountPaise != nil || family.Price != nil {
		t.Fatalf("family response shows an unrelated linked order price: %+v", family)
	}
	w = portalRequest(f.router, "GET", "/api/registrations/"+id, nil, f.adminCookie, "")
	expectCode(t, w, 200)
	staff := decodeResponse[Registration](t, w)
	if staff.PaymentStatus != "reconciliation_required" || staff.OrderID != legacy || staff.AmountPaise == nil || *staff.AmountPaise != 23700 {
		t.Fatalf("staff saw the wrong payment for reconciliation: %+v", staff)
	}
	w = portalRequest(f.router, "GET", "/api/appointments", nil, f.adminCookie, "")
	expectCode(t, w, 200)
	found := false
	for _, a := range decodeResponse[[]Appointment](t, w) {
		if a.ID == appointment {
			found = true
			if !a.PaymentReviewRequired || a.PaymentStatus != "pending" || a.OrderID != current.ID {
				t.Fatalf("appointment hides the review or mislabels its own payment: %+v", a)
			}
		}
	}
	if !found {
		t.Fatal("staff appointment list omitted the appointment")
	}
	w = portalRequest(f.router, "GET", "/api/registrations?payment=reconciliation_required", nil, f.adminCookie, "")
	expectCode(t, w, 200)
	if !strings.Contains(w.Body.String(), id) {
		t.Fatal("reconciliation filter omitted the registration")
	}
	w = portalRequest(f.router, "GET", "/api/registrations?payment=pending", nil, f.adminCookie, "")
	expectCode(t, w, 200)
	if strings.Contains(w.Body.String(), id) {
		t.Fatal("pending filter included a reconciliation case")
	}
	var linked string
	if err := f.pool.QueryRow(ctx, `SELECT appointment_id::text FROM app_private.consultation_order WHERE id=$1`, current.ID).Scan(&linked); err != nil || linked != appointment {
		t.Fatalf("current order association changed: %q %v", linked, err)
	}
}

func TestRefundedLegacyPaymentAllowsNewOrder(t *testing.T) {
	f := newPaidFixture(t)
	ctx := context.Background()
	id, secret := f.register(t, "Legacy refunded child")
	legacy := "order_" + token()[:16]
	if _, err := f.pool.Exec(ctx, `INSERT INTO app_private.consultation_order(id,registration_id,amount_paise,currency,status,refunded_paise) VALUES($1,$2,23700,'INR','refunded',23700)`, legacy, id); err != nil {
		t.Fatal(err)
	}
	f.book(t, id, secret, f.doctors[0].ID, f.start)
	current := f.order(t, id, secret)
	if current.ID == legacy || current.Amount != 25000 || f.gateway.creates != 1 {
		t.Fatalf("refunded legacy order blocked or changed new order: %+v creates=%d", current, f.gateway.creates)
	}
}
