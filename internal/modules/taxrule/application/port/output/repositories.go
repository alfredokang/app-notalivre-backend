// Package output declara o que o módulo taxrule precisa do mundo de fora.
package output

import (
	"context"
	"time"

	"github.com/alfredokang/app-notalivre-backend/internal/modules/taxrule/domain/entity"
	"github.com/alfredokang/app-notalivre-backend/shared/pagination"
)

// ProfileRepository guarda os perfis do tenant.
type ProfileRepository interface {
	Save(ctx context.Context, p *entity.Profile) error
	Find(ctx context.Context, tenantID, code string) (*entity.Profile, error)
	List(ctx context.Context, tenantID string, page pagination.Params) ([]*entity.Profile, int64, error)
}

// RateRepository guarda as alíquotas por vigência.
type RateRepository interface {
	// Add devolve domain.ErrRateOverlap se o período cruza outro do mesmo tributo e local.
	Add(ctx context.Context, r *entity.Rate) error
	// Candidates devolve as alíquotas vigentes na data que podem valer para o local.
	Candidates(ctx context.Context, date time.Time, uf, city string) ([]*entity.Rate, error)
	List(ctx context.Context, page pagination.Params) ([]*entity.Rate, int64, error)
}

// PhaseRepository guarda as fases da transição por vigência.
type PhaseRepository interface {
	// Add devolve domain.ErrPhaseOverlap se o período cruza outra fase.
	Add(ctx context.Context, p *entity.Phase) error
	// At devolve as fases vigentes na data (no máximo uma, pela restrição do banco).
	At(ctx context.Context, date time.Time) ([]*entity.Phase, error)
	List(ctx context.Context, page pagination.Params) ([]*entity.Phase, int64, error)
}
