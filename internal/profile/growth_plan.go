package profile

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// GrowthPlan preserves recorded wording and units. It never drives recipe selection.
type GrowthPlan struct {
	Target     string `json:"target,omitempty"`
	TargetDate string `json:"target_date,omitempty"`
	Plan       string `json:"plan,omitempty"`
	RecordedBy string `json:"recorded_by,omitempty"`
	Source     string `json:"source,omitempty"`
}

var ErrGrowthPlanConflict = errors.New("growth plan changed or requires a current growth_plan_revision; reload before replacing it")

// The revision describes content, including absence, without entering the book snapshot.
func GrowthPlanRevision(p *GrowthPlan) string {
	value := "growth-plan/v1:absent"
	if p.HasContent() {
		value = "growth-plan/v1:" + strings.Join([]string{p.Target, p.TargetDate, p.Plan, p.RecordedBy, p.Source}, "\x00")
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value)))
}

func (p *GrowthPlan) HasContent() bool {
	return p != nil && (strings.TrimSpace(p.Target) != "" || p.TargetDate != "" || strings.TrimSpace(p.Plan) != "")
}

func (p *GrowthPlan) Validate() error {
	if p == nil {
		return nil
	}
	for _, field := range []struct {
		name, value string
		limit       int
	}{{"target", p.Target, 600}, {"plan", p.Plan, 2000}, {"recorded_by", p.RecordedBy, 200}, {"source", p.Source, 500}} {
		if !utf8.ValidString(field.value) || strings.ContainsFunc(field.value, invalidRecordedRune) || utf8.RuneCountInString(field.value) > field.limit {
			return fmt.Errorf("growth_plan.%s must be valid text of at most %d characters: %w", field.name, field.limit, ErrInvalidProfile)
		}
	}
	if p.TargetDate != "" {
		if date, err := time.Parse("2006-01-02", p.TargetDate); err != nil || date.Year() < 1 {
			return fmt.Errorf("growth_plan.target_date must be a YYYY-MM-DD date: %w", ErrInvalidProfile)
		}
	}
	if p.HasContent() && (strings.TrimSpace(p.RecordedBy) == "" || strings.TrimSpace(p.Source) == "") {
		return fmt.Errorf("growth_plan requires recorded_by and source: %w", ErrInvalidProfile)
	}
	if !p.HasContent() && (strings.TrimSpace(p.RecordedBy) != "" || strings.TrimSpace(p.Source) != "") {
		return fmt.Errorf("growth_plan requires a recorded target, date or plan: %w", ErrInvalidProfile)
	}
	return nil
}

// Reject characters that cannot survive both PostgreSQL and XML document storage.
func invalidRecordedRune(r rune) bool {
	return r < 0x20 && r != '\t' && r != '\n' && r != '\r' || r == 0xfffe || r == 0xffff
}

func saveGrowthPlan(ctx context.Context, tx pgx.Tx, s Stored, checkRevision bool) error {
	// Omission preserves an existing plan; an explicitly empty object clears it.
	if s.GrowthPlan == nil {
		return nil
	}
	p := s.GrowthPlan
	if checkRevision {
		current, err := loadGrowthPlan(ctx, tx, s.ChildID)
		if err != nil {
			return err
		}
		revision := GrowthPlanRevision(current)
		if s.GrowthPlanRevision != "" && s.GrowthPlanRevision != revision ||
			s.GrowthPlanRevision == "" && current != nil && GrowthPlanRevision(p) != revision {
			return ErrGrowthPlanConflict
		}
	}
	if !p.HasContent() {
		_, err := tx.Exec(ctx, `DELETE FROM child_growth_plan WHERE child_id=$1`, s.ChildID)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO child_growth_plan
		(child_id, target, target_date, plan, recorded_by, source, updated_by)
		VALUES ($1,$2,nullif($3,'')::date,$4,$5,$6,$7)
		ON CONFLICT (child_id) DO UPDATE SET target=excluded.target,
		target_date=excluded.target_date, plan=excluded.plan, recorded_by=excluded.recorded_by,
		source=excluded.source, updated_by=excluded.updated_by, updated_at=now()
		WHERE (child_growth_plan.target, child_growth_plan.target_date, child_growth_plan.plan,
		child_growth_plan.recorded_by, child_growth_plan.source) IS DISTINCT FROM
		(excluded.target, excluded.target_date, excluded.plan, excluded.recorded_by, excluded.source)`,
		s.ChildID, p.Target, p.TargetDate, p.Plan, p.RecordedBy, p.Source, s.CreatedBy)
	return err
}

type growthPlanReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func loadGrowthPlan(ctx context.Context, q growthPlanReader, childID string) (*GrowthPlan, error) {
	var p GrowthPlan
	err := q.QueryRow(ctx, `SELECT target, coalesce(to_char(target_date,'YYYY-MM-DD'),''), plan, recorded_by, source
		FROM child_growth_plan WHERE child_id=$1`, childID).
		Scan(&p.Target, &p.TargetDate, &p.Plan, &p.RecordedBy, &p.Source)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}
