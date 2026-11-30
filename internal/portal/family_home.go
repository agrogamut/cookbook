package portal

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type FamilyRegistration struct {
	Price                    *Price     `json:"price,omitempty"`
	HasOrder                 bool       `json:"-"`
	MeetingURL               string     `json:"meeting_url"`
	ID                       string     `json:"id"`
	ChildName                string     `json:"child_name"`
	DateOfBirth              string     `json:"date_of_birth"`
	RegistrationStatus       string     `json:"registration_status"`
	PaymentStatus            string     `json:"payment_status"`
	AmountPaise              *int       `json:"amount_paise"`
	Currency                 string     `json:"currency"`
	DoctorName               string     `json:"doctor_name"`
	AppointmentID            *string    `json:"appointment_id"`
	AppointmentStatus        *string    `json:"appointment_status"`
	AppointmentStartsAt      *time.Time `json:"appointment_starts_at"`
	AppointmentEndsAt        *time.Time `json:"appointment_ends_at"`
	AppointmentHoldExpiresAt *time.Time `json:"appointment_hold_expires_at"`
	// IDs and statuses describe the same fully approved generation.
	Book1ReleaseID   *string   `json:"book1_release_id"`
	Book1Status      *string   `json:"book1_status"`
	Book2ReleaseID   *string   `json:"book2_release_id"`
	Book2Status      *string   `json:"book2_status"`
	BookPairVerified bool      `json:"book_pair_verified"`
	CreatedAt        time.Time `json:"created_at"`
}

const familyRegistrationQuery = `
	SELECT r.id,r.child_name,to_char(r.date_of_birth,'YYYY-MM-DD'),r.status,
		CASE WHEN ` + paymentReconciliationRequired + ` THEN 'reconciliation_required' ELSE coalesce(o.status,'unpaid') END,coalesce(o.amount_paise,(SELECT amount_paise FROM app_private.consultation_settings WHERE singleton)),coalesce(o.currency,'INR'),
		coalesce(d.name,''),
		a.id,a.status,a.starts_at,a.ends_at,a.hold_expires_at,
		pair.book1_id,CASE WHEN pair.book1_id IS NOT NULL THEN 'approved' END,
		pair.book2_id,CASE WHEN pair.book2_id IS NOT NULL THEN 'approved' END,
		r.created_at,CASE WHEN a.status IN ('awaiting_payment','pending_admin','paid_pending_admin','confirmed') THEN a.meeting_url ELSE '' END,coalesce(o.base_paise,o.amount_paise,0),coalesce(o.tax_paise,0),coalesce(o.tax_bps,0),coalesce(o.tax_policy,'inactive'),o.id IS NOT NULL
	FROM app_private.consultation_registration r
	LEFT JOIN LATERAL (
		SELECT a.id,a.status,a.starts_at,a.ends_at,a.hold_expires_at,a.doctor_id,a.meeting_url
		FROM app_private.appointment a
		WHERE a.registration_id=r.id
		ORDER BY a.created_at DESC,a.id DESC
		LIMIT 1
	) a ON true
    LEFT JOIN app_private.staff_account d ON d.id=coalesce(a.doctor_id,r.assigned_doctor_id)
    LEFT JOIN app_private.consultation_order o ON o.registration_id=r.id AND
        (o.appointment_id=a.id OR (a.id IS NULL AND o.appointment_id IS NULL))
	LEFT JOIN LATERAL (
		SELECT b1.id AS book1_id,b2.id AS book2_id
		FROM app_private.book_generation g
		JOIN app_private.book_release b1 ON b1.generation_id=g.id AND b1.registration_id=g.registration_id
			AND b1.child_id=g.child_id AND b1.book='book1' AND b1.status='approved'
		JOIN app_private.book_release b2 ON b2.generation_id=g.id AND b2.registration_id=g.registration_id
			AND b2.child_id=g.child_id AND b2.book='book2' AND b2.status='approved'
		WHERE g.registration_id=r.id AND g.child_id=r.child_id
		ORDER BY g.created_at DESC,g.id DESC
		LIMIT 1
	) pair ON true
	WHERE r.guardian_id=$1 AND ($2='' OR r.id::text=$2)`

func scanFamilyRegistration(row interface{ Scan(...any) error }) (FamilyRegistration, error) {
	var value FamilyRegistration
	value.Price = &Price{}
	var appointmentID, appointmentStatus, book1ID, book1Status, book2ID, book2Status sql.NullString
	var appointmentHoldExpiresAt sql.NullTime
	if err := row.Scan(
		&value.ID, &value.ChildName, &value.DateOfBirth, &value.RegistrationStatus,
		&value.PaymentStatus, &value.AmountPaise, &value.Currency, &value.DoctorName,
		&appointmentID, &appointmentStatus, &value.AppointmentStartsAt, &value.AppointmentEndsAt, &appointmentHoldExpiresAt,
		&book1ID, &book1Status, &book2ID, &book2Status, &value.CreatedAt, &value.MeetingURL, &value.Price.BasePaise, &value.Price.TaxPaise, &value.Price.TaxBPS, &value.Price.Policy, &value.HasOrder,
	); err != nil {
		return value, err
	}
	if appointmentID.Valid {
		value.AppointmentID = &appointmentID.String
	}
	if appointmentStatus.Valid {
		value.AppointmentStatus = &appointmentStatus.String
	}
	if appointmentHoldExpiresAt.Valid {
		value.AppointmentHoldExpiresAt = &appointmentHoldExpiresAt.Time
	}
	if book1ID.Valid {
		value.Book1ReleaseID = &book1ID.String
	}
	if book1Status.Valid {
		value.Book1Status = &book1Status.String
	}
	if book2ID.Valid {
		value.Book2ReleaseID = &book2ID.String
	}
	if book2Status.Valid {
		value.Book2Status = &book2Status.String
	}
	value.BookPairVerified = book1ID.Valid && book2ID.Valid
	return value, nil
}

func (s *Server) ListFamilyRegistrations(w http.ResponseWriter, r *http.Request) {
	if err := s.expireHolds(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	rows, err := s.pool.Query(r.Context(), familyRegistrationQuery+` ORDER BY r.created_at DESC,r.id DESC`, CurrentGuardian(r.Context()).ID, CurrentGuardian(r.Context()).RegistrationID)
	if err != nil {
		serverError(w, err)
		return
	}
	defer rows.Close()
	items := make([]FamilyRegistration, 0)
	for rows.Next() {
		value, err := scanFamilyRegistration(rows)
		if err != nil {
			serverError(w, err)
			return
		}
		s.familyPrice(&value)
		items = append(items, value)
	}
	if err := rows.Err(); err != nil {
		serverError(w, err)
		return
	}
	respond(w, http.StatusOK, items)
}

func (s *Server) FamilyRegistrationStatus(w http.ResponseWriter, r *http.Request) {
	if err := s.expireHolds(r.Context()); err != nil {
		serverError(w, err)
		return
	}
	id := chi.URLParam(r, "id")
	if !validUUID(id) {
		fail(w, http.StatusNotFound, "Registration not found.")
		return
	}
	var value FamilyRegistration
	row := s.pool.QueryRow(r.Context(), familyRegistrationQuery+` AND r.id=$3`, CurrentGuardian(r.Context()).ID, CurrentGuardian(r.Context()).RegistrationID, id)
	var err error
	value, err = scanFamilyRegistration(row)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusNotFound, "Registration not found.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	s.familyPrice(&value)
	respond(w, http.StatusOK, value)
}

func (s *Server) familyPrice(v *FamilyRegistration) {
	if v.PaymentStatus == "reconciliation_required" {
		v.AmountPaise = nil
		v.Price = nil
		return
	}
	if !v.HasOrder && v.AmountPaise != nil {
		price := s.options.TaxPolicy.price(*v.AmountPaise)
		v.Price = &price
	}
	v.Price.TotalPaise = v.Price.BasePaise + v.Price.TaxPaise
	if v.AmountPaise != nil {
		v.AmountPaise = &v.Price.TotalPaise
	}
}
