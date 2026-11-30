package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/signal"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

// This fixture is compiled only by go test and binds only to loopback.
func TestPortalBrowserServer(t *testing.T) {
	if os.Getenv("PORTAL_BROWSER_TEST") != "1" {
		t.Skip("browser fixture disabled")
	}
	f := newPaidFixture(t)
	f.server.options.WalletKey = bytes.Repeat([]byte{42}, 32)

	f.server.options.TaxPolicy = TaxPolicy{}
	if os.Getenv("PORTAL_BROWSER_INACTIVE_POLICY") == "1" {
		f.server.options.TaxPolicy = TaxPolicy{PatientPolicy: "inactive", WithdrawalPolicy: "inactive"}
	}

	expectCode(t, portalRequest(f.router, "PUT", "/api/admin/earnings", map[string]int{"doctor_earning_paise": 500000}, f.adminCookie, ""), 200)

	id, secret := f.register(t, "Browser Child")
	_, _ = f.register(t, "Private Sibling")
	ctx := context.Background()
	pdf := []byte("%PDF-1.4\n% Browser test fixture\n%%EOF")
	if err := f.server.SaveBookReleases(ctx, id, id, f.admin.ID, pdf, pdf); err != nil {
		t.Fatal(err)
	}
	var approvedID, approvedSibling, pendingID string
	if err := f.pool.QueryRow(ctx, `SELECT b1.id,b2.id FROM app_private.book_release b1
		JOIN app_private.book_release b2 ON b2.generation_id=b1.generation_id AND b2.book='book2'
		WHERE b1.registration_id=$1 AND b1.book='book1'`, id).Scan(&approvedID, &approvedSibling); err != nil {
		t.Fatal(err)
	}
	for _, releaseID := range []string{approvedID, approvedSibling} {
		expectCode(t, portalRequest(f.router, "PATCH", "/api/admin/book-releases/"+releaseID, map[string]string{"action": "approve"}, f.adminCookie, ""), 200)
	}
	if err := f.server.SaveBookReleases(ctx, id, id, f.admin.ID, pdf, pdf); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT id FROM app_private.book_release
		WHERE registration_id=$1 AND book='book2' AND status='pending_admin'`, id).Scan(&pendingID); err != nil {
		t.Fatal(err)
	}
	f.server.options.Origin = "http://127.0.0.1:3307"
	router := chi.NewRouter()
	router.Post("/__test/reset", func(w http.ResponseWriter, r *http.Request) {
		tx, err := f.pool.Begin(r.Context())
		if err != nil {
			serverError(w, err)
			return
		}
		defer tx.Rollback(r.Context())
		for _, query := range []string{
			`DELETE FROM app_private.wallet_audit`,
			`DELETE FROM app_private.doctor_ledger`,
			`DELETE FROM app_private.refund_decision`,
			`DELETE FROM app_private.payment_refund`,
			`DELETE FROM app_private.wallet_reconciliation`,
			`DELETE FROM app_private.doctor_withdrawal`,
			`DELETE FROM app_private.doctor_destination`,
			`DELETE FROM app_private.payment_event`,
			`DELETE FROM app_private.consultation_order`,
			`DELETE FROM app_private.appointment`,
			`DELETE FROM app_private.consultation_registration WHERE child_name='New Browser Child'`,
			`DELETE FROM public.child_profile WHERE display_name='New Browser Child'`,
		} {
			if _, err = tx.Exec(r.Context(), query); err != nil {
				serverError(w, err)
				return
			}
		}
		if err = tx.Commit(r.Context()); err != nil {
			serverError(w, err)
			return
		}
		respond(w, 200, map[string]bool{"ok": true})
	})
	router.Get("/__test/fixture", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"registration_id": id, "token": secret, "admin_email": f.admin.Email, "password": "test-password-only-123", "doctor_id": f.doctors[0].ID, "doctor_email": f.doctors[0].Email, "date": f.start.Format("2006-01-02"), "approved_id": approvedID, "pending_id": pendingID})
	})
	router.Post("/__test/payment", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			OrderID       string `json:"order_id"`
			Status        string `json:"status"`
			PaymentID     string `json:"payment_id"`
			RefundedPaise int    `json:"refunded_paise"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			fail(w, 400, "Invalid fixture request")
			return
		}
		var amount int
		if err := f.pool.QueryRow(r.Context(), `SELECT amount_paise FROM app_private.consultation_order WHERE id=$1`, body.OrderID).Scan(&amount); err != nil {
			serverError(w, err)
			return
		}
		if body.RefundedPaise < 0 || body.RefundedPaise > amount {
			fail(w, 400, "Invalid fixture refund")
			return
		}
		if body.PaymentID == "" {
			body.PaymentID = "pay_" + token()[:16]
		}
		p := Payment{ID: body.PaymentID, OrderID: body.OrderID, Amount: amount, Currency: "INR", Status: body.Status, Captured: body.Status == "captured", AmountRefunded: body.RefundedPaise}
		f.gateway.set(p)
		respond(w, 200, map[string]string{"razorpay_order_id": p.OrderID, "razorpay_payment_id": p.ID, "razorpay_signature": sign(f.gateway.Secret, []byte(p.OrderID+"|"+p.ID))})
	})
	router.Mount("/", f.router)
	server := &http.Server{Addr: "127.0.0.1:8807", Handler: router, ReadHeaderTimeout: 5 * time.Second}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	t.Log("browser fixture ready at 127.0.0.1:8807")
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		t.Fatal(err)
	}
}
