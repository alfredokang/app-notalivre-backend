package entity

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/alfredokang/app-notalivre-backend/internal/modules/taxrule/domain"
	"github.com/alfredokang/app-notalivre-backend/pkg/decimal"
	"github.com/alfredokang/app-notalivre-backend/pkg/tax"
)

// Phase é uma fase da transição de 2026 a 2033, com vigência (Constituição, Art. 12).
//
// Ela diz o que muda no cálculo naquele período, para todos os emitentes: quanto das
// alíquotas de ICMS ainda vale, se PIS e COFINS existem e se o Imposto Seletivo está em
// vigor. É lei e não tem tenant, como as alíquotas.
type Phase struct {
	ID               string
	ValidFrom        time.Time
	ValidTo          *time.Time
	ICMSReduction    decimal.Fixed // percentual das alíquotas de ICMS que deixa de valer
	PISCOFINSExtinct bool
	SelectiveTax     bool
	Source           string
}

// NewPhase valida a fase.
func NewPhase(from time.Time, to *time.Time, icmsReduction decimal.Fixed, pisCofinsExtinct, selectiveTax bool, source string) (*Phase, error) {
	if icmsReduction.IsNegative() || icmsReduction.Cmp(decimal.MustNew(100, 0)) > 0 || icmsReduction.Scale() > 4 {
		return nil, domain.ErrInvalidRate
	}
	if to != nil && to.Before(from) {
		return nil, domain.ErrInvalidPeriod
	}
	if strings.TrimSpace(source) == "" {
		return nil, domain.ErrRequiredField
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	red, _ := icmsReduction.Rescale(4, decimal.HalfUp)
	return &Phase{ID: id.String(), ValidFrom: day(from), ValidTo: dayPtr(to), ICMSReduction: red,
		PISCOFINSExtinct: pisCofinsExtinct, SelectiveTax: selectiveTax, Source: strings.TrimSpace(source)}, nil
}

// Covers diz se a fase vale na data.
func (p *Phase) Covers(date time.Time) bool {
	d := day(date)
	return !d.Before(p.ValidFrom) && (p.ValidTo == nil || !d.After(*p.ValidTo))
}

// Rules é a fase na forma que o motor de cálculo usa.
func (p *Phase) Rules() tax.Phase {
	return tax.Phase{ICMSReduction: p.ICMSReduction, PISCOFINSExtinct: p.PISCOFINSExtinct, SelectiveTax: p.SelectiveTax}
}
