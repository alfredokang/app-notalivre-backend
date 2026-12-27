package entity_test

import (
	"errors"
	"testing"
	"time"

	"github.com/alfredokang/app-notalivre-backend/internal/modules/taxrule/domain"
	"github.com/alfredokang/app-notalivre-backend/internal/modules/taxrule/domain/entity"
	"github.com/alfredokang/app-notalivre-backend/pkg/decimal"
	"github.com/alfredokang/app-notalivre-backend/pkg/tax"
)

func d(s string) decimal.Fixed {
	v, _ := decimal.ParseAuto(s)
	return v
}

func date(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func TestPerfilValidaNoCadastro(t *testing.T) {
	rules := tax.Profile{CFOPInternal: "5102", CFOPInterstate: "6102",
		ICMS: tax.ICMSRule{Code: "00", Rate: d("18")}, PIS: tax.PISCOFINSRule{CST: "01", Rate: d("1.65")},
		COFINS: tax.PISCOFINSRule{CST: "01", Rate: d("7.6")}}
	if _, err := entity.NewProfile("default", "venda-cafe-sp", "Venda de café em SP", rules, time.Now()); err != nil {
		t.Fatal(err)
	}
	bad := rules
	bad.ICMS.Code = "10" // ST com retenção: o motor ainda não calcula, então o cadastro recusa
	if _, err := entity.NewProfile("default", "x1", "X", bad, time.Now()); !errors.Is(err, domain.ErrInvalidProfile) {
		t.Errorf("CST que o motor não calcula: %v", err)
	}
	bad = rules
	bad.CFOPInternal = "510"
	if _, err := entity.NewProfile("default", "x1", "X", bad, time.Now()); !errors.Is(err, domain.ErrInvalidProfile) {
		t.Errorf("CFOP curto: %v", err)
	}
	if _, err := entity.NewProfile("default", "Venda Café", "X", rules, time.Now()); !errors.Is(err, domain.ErrInvalidCode) {
		t.Errorf("código com espaço: %v", err)
	}
}

func TestResolveAliquotaPorVigencia(t *testing.T) {
	end := date("2026-12-31")
	mk := func(kind entity.RateKind, uf, city, v string, from string, to *time.Time) *entity.Rate {
		r, err := entity.NewRate(kind, uf, city, d(v), date(from), to, "LC 214/2025")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	rates := []*entity.Rate{
		mk(entity.CBS, "", "", "0.9", "2026-01-01", &end),
		mk(entity.IBSUF, "", "", "0.1", "2026-01-01", &end),
		mk(entity.IBSMun, "", "", "0", "2026-01-01", &end),
		// Um município que fixou alíquota própria prevalece sobre a geral.
		mk(entity.IBSMun, "", "3550308", "0.05", "2026-06-01", &end),
	}
	phase, err := entity.NewPhase(date("2026-01-01"), &end, d("0"), false, false, "ADCT, art. 125")
	if err != nil {
		t.Fatal(err)
	}
	phases := []*entity.Phase{phase}
	r, err := entity.Resolve(rates, phases, date("2026-11-08"), "SP", "3550308")
	if err != nil || r.CBS.String() != "0.9000" || r.IBSUF.String() != "0.1000" || r.IBSMun.String() != "0.0500" {
		t.Errorf("SP capital: %+v %v", r, err)
	}
	r, _ = entity.Resolve(rates, phases, date("2026-11-08"), "MG", "3106200")
	if r.IBSMun.String() != "0.0000" {
		t.Errorf("município sem alíquota própria usa a geral: %s", r.IBSMun)
	}
	// 2027 não está cadastrado: a emissão precisa parar, não inventar.
	if _, err := entity.Resolve(rates, phases, date("2027-01-02"), "SP", "3550308"); !errors.Is(err, domain.ErrNoRate) {
		t.Errorf("sem alíquota para 2027: %v", err)
	}
	if _, err := entity.NewRate(entity.CBS, "", "", d("101"), date("2026-01-01"), nil, "x"); !errors.Is(err, domain.ErrInvalidRate) {
		t.Errorf("alíquota acima de 100: %v", err)
	}
}

func TestFaseDaTransicao(t *testing.T) {
	end := date("2027-12-31")
	mk := func(kind entity.RateKind, v string) *entity.Rate {
		r, err := entity.NewRate(kind, "", "", d(v), date("2027-01-01"), &end, "Res. Senado 61/2026")
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	rates := []*entity.Rate{mk(entity.CBS, "10.4"), mk(entity.IBSUF, "0.05"), mk(entity.IBSMun, "0.05")}
	feb1 := date("2027-02-01")
	early, _ := entity.NewPhase(date("2027-01-01"), &feb1, d("0"), true, false, "ADCT, art. 126")
	later, _ := entity.NewPhase(date("2027-02-02"), &end, d("0"), true, true, "MP 1.399/2026")
	phases := []*entity.Phase{early, later}

	r, err := entity.Resolve(rates, phases, date("2027-01-15"), "SP", "")
	if err != nil || !r.Phase.PISCOFINSExtinct || r.Phase.SelectiveTax {
		t.Errorf("janeiro de 2027: %+v %v", r.Phase, err)
	}
	r, _ = entity.Resolve(rates, phases, date("2027-02-02"), "SP", "")
	if !r.Phase.SelectiveTax {
		t.Errorf("IS a partir de 02/02/2027: %+v", r.Phase)
	}
	// Sem fase cadastrada a emissão para, como sem alíquota.
	if _, err := entity.Resolve(rates, nil, date("2027-03-01"), "SP", ""); !errors.Is(err, domain.ErrNoPhase) {
		t.Errorf("sem fase: %v", err)
	}
	if _, err := entity.NewPhase(date("2029-01-01"), nil, d("101"), true, true, "x"); !errors.Is(err, domain.ErrInvalidRate) {
		t.Errorf("redução acima de 100: %v", err)
	}
}

// O perfil com IS errado é recusado no cadastro, mesmo antes de o IS vigorar.
func TestPerfilComImpostoSeletivo(t *testing.T) {
	rules := tax.Profile{CFOPInternal: "5101", CFOPInterstate: "6101",
		ICMS: tax.ICMSRule{Code: "00", Rate: d("12")}, PIS: tax.PISCOFINSRule{CST: "01", Rate: d("1.65")},
		COFINS: tax.PISCOFINSRule{CST: "01", Rate: d("7.6")},
		IS:     &tax.ISRule{CST: "000", ClassTrib: "000001", Rate: d("6.3")}}
	if _, err := entity.NewProfile("default", "venda-veiculo", "Venda de automóvel", rules, time.Now()); err != nil {
		t.Fatal(err)
	}
	rules.IS = &tax.ISRule{CST: "000", ClassTrib: "1", Rate: d("6.3")}
	if _, err := entity.NewProfile("default", "venda-veiculo", "X", rules, time.Now()); !errors.Is(err, domain.ErrInvalidProfile) {
		t.Errorf("cClassTribIS curto: %v", err)
	}
}
